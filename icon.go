package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/png"
)

// iconToPNG 接受 PNG 原样返回；ICO 取其中最大的 PNG 条目
// （现代 ICO 内嵌 PNG）。BMP 条目的 ICO 不支持，明示报错。
func iconToPNG(data []byte) ([]byte, error) {
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("图标 PNG 解析失败：%w", err)
		}
		return data, nil
	}
	if len(data) >= 6 && binary.LittleEndian.Uint16(data[0:2]) == 0 &&
		binary.LittleEndian.Uint16(data[2:4]) == 1 {
		count := int(binary.LittleEndian.Uint16(data[4:6]))
		var best []byte
		for i := 0; i < count; i++ {
			off := 6 + i*16
			if off+16 > len(data) {
				break
			}
			size := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
			pos := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
			if pos < 0 || size <= 0 || pos+size > len(data) {
				continue
			}
			entry := data[pos : pos+size]
			if len(entry) >= 8 && bytes.Equal(entry[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
				if len(entry) > len(best) {
					best = entry
				}
			}
		}
		if best != nil {
			return best, nil
		}
		return nil, fmt.Errorf("该 ICO 不含 PNG 条目（仅 BMP），请换 PNG 图标")
	}
	return nil, fmt.Errorf("图标只支持 PNG 或 ICO 文件")
}
