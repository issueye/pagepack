package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 251), G: uint8(y % 241), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func checkLoaded(t *testing.T, icon loadedIcon, w, h int) {
	t.Helper()
	if icon.Width != w || icon.Height != h {
		t.Fatalf("原图尺寸 = %d×%d, want %d×%d", icon.Width, icon.Height, w, h)
	}
	_, sw, sh, err := decodePNGIcon(icon.PNG)
	if err != nil {
		t.Fatalf("存储 PNG 解码失败: %v", err)
	}
	if max(sw, sh) > maxStoredIcon {
		t.Fatalf("存储 PNG 最长边 %d > %d", max(sw, sh), maxStoredIcon)
	}
	_, tw, th, err := decodePNGIcon(icon.Thumb)
	if err != nil {
		t.Fatalf("缩略图 PNG 解码失败: %v", err)
	}
	if max(tw, th) > iconThumbSize {
		t.Fatalf("缩略图最长边 %d > %d", max(tw, th), iconThumbSize)
	}
}

func TestLoadIconBytesSizes(t *testing.T) {
	for _, size := range []int{32, 256, 1024, 1600} {
		icon, err := loadIconBytes(makeTestPNG(t, size, size))
		if err != nil {
			t.Fatalf("%dpx: %v", size, err)
		}
		checkLoaded(t, icon, size, size)
	}
	// 非正方形等比缩放。
	icon, err := loadIconBytes(makeTestPNG(t, 1200, 300))
	if err != nil {
		t.Fatal(err)
	}
	checkLoaded(t, icon, 1200, 300)
}

func TestLoadIconBytesRejectsBad(t *testing.T) {
	good := makeTestPNG(t, 64, 64)
	cases := map[string][]byte{
		"空":        {},
		"非图片":      []byte("not an icon at all"),
		"截断 PNG":   good[:len(good)/2],
		"只有 PNG 头": append(append([]byte{}, pngMagic...), 1, 2, 3),
		"ICO 条目越界": {0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 1, 0, 32, 0,
			0xff, 0xff, 0xff, 0x7f, 0xff, 0xff, 0xff, 0x7f},
		"ICO 条目数异常": {0, 0, 1, 0, 0xff, 0xff},
	}
	for name, data := range cases {
		if _, err := loadIconBytes(data); err == nil {
			t.Errorf("%s: 应报错", name)
		}
	}
}

func TestLoadIconICO(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("assets", "logo.ico"))
	if err != nil {
		t.Fatal(err)
	}
	icon, err := loadIconBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	checkLoaded(t, icon, 256, 256)
}

func TestLoadIconFileMissing(t *testing.T) {
	if _, err := loadIconFile(filepath.Join(t.TempDir(), "nope.png")); err == nil {
		t.Fatal("不存在的文件应报错")
	}
	if _, err := loadIconFile(t.TempDir()); err == nil {
		t.Fatal("目录应报错")
	}
}

// 用户生成的 Muse Logo 实测输入（本地有才跑，CI 自动跳过）。
func TestLoadMuseLogoFiles(t *testing.T) {
	for name, size := range map[string]int{
		"muse-logo.png":     1024,
		"muse-logo-256.png": 256,
	} {
		path := filepath.Join("..", "your_files", name)
		if _, err := os.Stat(path); err != nil {
			t.Skipf("%s 不存在，跳过", path)
		}
		icon, err := loadIconFile(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkLoaded(t, icon, size, size)
	}
}
