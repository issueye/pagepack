package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
)

const (
	maxIconFileBytes = 4 << 20
	maxIconDimension = 4096
	maxIconPixels    = 16 << 20
	maxStoredIcon    = 512
	iconThumbSize    = 64
)

// loadedIcon 是校验并规范化后的图标：PNG 供打包写入尾部配置
// （最长边压到 512，避免大图撑大产物/托盘解码），Thumb 是
// 构建器预览缩略图（最长边 64）。Width/Height 是原图尺寸。
type loadedIcon struct {
	PNG    []byte
	Thumb  []byte
	Width  int
	Height int
}

// loadIconFile 安全读取并校验图标文件：先查大小再读、解码前
// 查尺寸上限，损坏/超限都返回可读错误，绝不 panic。
func loadIconFile(path string) (loadedIcon, error) {
	info, err := os.Stat(path)
	if err != nil {
		return loadedIcon{}, fmt.Errorf(tr("读取图标失败：%w"), err)
	}
	if !info.Mode().IsRegular() {
		return loadedIcon{}, fmt.Errorf(tr("图标路径不是文件：%s"), path)
	}
	if info.Size() > maxIconFileBytes {
		return loadedIcon{}, fmt.Errorf(tr("图标文件过大（%d 字节，上限 4 MiB）"), info.Size())
	}
	f, err := os.Open(path)
	if err != nil {
		return loadedIcon{}, fmt.Errorf(tr("读取图标失败：%w"), err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxIconFileBytes+1))
	if err != nil {
		return loadedIcon{}, fmt.Errorf(tr("读取图标失败：%w"), err)
	}
	if len(data) > maxIconFileBytes {
		return loadedIcon{}, errors.New(tr("图标文件过大（上限 4 MiB）"))
	}
	return loadIconBytes(data)
}

func loadIconBytes(data []byte) (loadedIcon, error) {
	pngData, err := iconToPNG(data)
	if err != nil {
		return loadedIcon{}, err
	}
	img, w, h, err := decodePNGIcon(pngData)
	if err != nil {
		return loadedIcon{}, err
	}
	stored := pngData
	if max(w, h) > maxStoredIcon {
		stored, err = encodeScaledPNG(img, maxStoredIcon)
		if err != nil {
			return loadedIcon{}, fmt.Errorf(tr("缩放图标失败：%w"), err)
		}
	}
	thumb, err := encodeScaledPNG(img, iconThumbSize)
	if err != nil {
		return loadedIcon{}, fmt.Errorf(tr("生成图标预览失败：%w"), err)
	}
	return loadedIcon{PNG: stored, Thumb: thumb, Width: w, Height: h}, nil
}

// decodePNGIcon 先读头部配置查尺寸上限，再完整解码，避免
// 恶意/损坏大图在解码时吃爆内存。
func decodePNGIcon(data []byte) (image.Image, int, int, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf(tr("图标 PNG 解析失败：%w"), err)
	}
	if format != "png" {
		return nil, 0, 0, errors.New(tr("图标只支持 PNG 或 ICO 文件"))
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxIconDimension || cfg.Height > maxIconDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxIconPixels {
		return nil, 0, 0, fmt.Errorf(tr("图标尺寸过大（%d×%d，上限 %d×%d）"),
			cfg.Width, cfg.Height, maxIconDimension, maxIconDimension)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf(tr("图标 PNG 解析失败：%w"), err)
	}
	return img, cfg.Width, cfg.Height, nil
}

// encodeScaledPNG 把图片等比缩到最长边 maxSide 并编码 PNG。
// 盒式平均采样（每输出像素最多取 4×4 样本），不放大。
func encodeScaledPNG(src image.Image, maxSide int) ([]byte, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, errors.New(tr("图标尺寸无效"))
	}
	dw, dh := sw, sh
	if m := max(sw, sh); m > maxSide {
		dw = max(1, sw*maxSide/m)
		dh = max(1, sh*maxSide/m)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := b.Min.Y + y*sh/dh
		y1 := b.Min.Y + max((y+1)*sh/dh, y*sh/dh+1)
		for x := 0; x < dw; x++ {
			x0 := b.Min.X + x*sw/dw
			x1 := b.Min.X + max((x+1)*sw/dw, x*sw/dw+1)
			var r, g, bl, a, n uint64
			sx := max(1, (x1-x0)/4)
			sy := max(1, (y1-y0)/4)
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					c := color.NRGBAModel.Convert(src.At(xx, yy)).(color.NRGBA)
					r += uint64(c.R)
					g += uint64(c.G)
					bl += uint64(c.B)
					a += uint64(c.A)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / n), G: uint8(g / n),
				B: uint8(bl / n), A: uint8(a / n),
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// iconToPNG 接受 PNG（校验后原样返回）；ICO 取其中面积最大的
// PNG 条目（现代 ICO 内嵌 PNG）。BMP 条目的 ICO 不支持，明示
// 报错。所有偏移/长度都做溢出安全校验，损坏文件只报错。
func iconToPNG(data []byte) ([]byte, error) {
	if len(data) >= 8 && bytes.Equal(data[:8], pngMagic) {
		if _, _, _, err := decodePNGIcon(data); err != nil {
			return nil, err
		}
		return data, nil
	}
	if len(data) >= 6 && binary.LittleEndian.Uint16(data[0:2]) == 0 &&
		binary.LittleEndian.Uint16(data[2:4]) == 1 {
		count := int(binary.LittleEndian.Uint16(data[4:6]))
		if count > 256 {
			return nil, fmt.Errorf(tr("图标 ICO 条目数异常（%d）"), count)
		}
		var best []byte
		bestArea := int64(-1)
		sawPNG := false
		for i := 0; i < count; i++ {
			off := 6 + i*16
			if off+16 > len(data) {
				break
			}
			size := int64(binary.LittleEndian.Uint32(data[off+8 : off+12]))
			pos := int64(binary.LittleEndian.Uint32(data[off+12 : off+16]))
			if pos < 0 || size <= 0 || pos > int64(len(data)) || size > int64(len(data))-pos {
				continue
			}
			entry := data[pos : pos+size]
			if len(entry) < 8 || !bytes.Equal(entry[:8], pngMagic) {
				continue
			}
			sawPNG = true
			_, w, h, err := decodePNGIcon(entry)
			if err != nil {
				continue // 单个条目损坏不拖垮整体，试其它条目
			}
			if area := int64(w) * int64(h); area > bestArea {
				best, bestArea = entry, area
			}
		}
		if best != nil {
			return best, nil
		}
		if sawPNG {
			return nil, errors.New(tr("图标 ICO 内的 PNG 条目已损坏，请换 PNG 图标"))
		}
		return nil, errors.New(tr("该 ICO 不含 PNG 条目（仅 BMP），请换 PNG 图标"))
	}
	return nil, errors.New(tr("图标只支持 PNG 或 ICO 文件"))
}
