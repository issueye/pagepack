// Command genicon renders the PagePack logo ("字母 P": bold black P,
// rounded window corner with three dots, fold lines top-left, on a
// white rounded square) from one geometry source into assets/logo.svg,
// multi-size PNGs and assets/logo.ico, and can emit a Windows .syso
// resource object embedding the icon so plain `go build` produces an
// exe with the app icon (no external tools).
//
// Usage:
//
//	go run ./tools/genicon                 # regenerate assets/
//	go run ./tools/genicon -syso amd64 -o pagepack_windows_amd64.syso
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
)

type point struct{ x, y float64 }

// Geometry in a 512x512 viewBox, simplified from the chosen design.
// The white rounded-square background keeps the black P visible in
// dark mode (sidebar, tray, Dock) as well as on light surfaces.
var (
	ink    = color.RGBA{0x17, 0x17, 0x17, 0xff}
	paper  = color.RGBA{0xff, 0xff, 0xff, 0xff}
	border = color.RGBA{0xe2, 0xe2, 0xe2, 0xff}
)

// P outline: stem x116-236 full height, bowl x116-404 y96-320 with a
// rounded top-right (r64) and bottom-right (r96) corner; the counter
// (bowl interior) is a white rounded slot. Fold stripes cut the
// top-left corner; three white dots sit in the top band.
const (
	stemL, stemR = 116.0, 236.0
	top, bottom  = 96.0, 416.0
	bowlR, bowlB = 404.0, 320.0
	counterR     = 336.0
	counterT     = 176.0
	counterB     = 264.0
	dotY, dotR   = 136.0, 13.0
	bgRadius     = 112.0
	borderWidth  = 5.0
)

var (
	dotX    = []float64{292, 332, 372}
	stripes = [][]point{
		// main fold diagonal, top edge to left edge
		{{266, 96}, {116, 246}, {116, 226}, {246, 96}},
		// inner fold line, forming the small corner triangle
		{{116, 104}, {194, 182}, {180, 196}, {116, 132}},
	}
)

// inRoundedRect reports whether p is inside the rect (x0,y0)-(x1,y1)
// with per-corner radii tl, tr, br, bl.
func inRoundedRect(p point, x0, y0, x1, y1, tl, tr, br, bl float64) bool {
	if p.x < x0 || p.x > x1 || p.y < y0 || p.y > y1 {
		return false
	}
	corners := []struct {
		cx, cy, r float64
		in        bool
	}{
		{x0 + tl, y0 + tl, tl, p.x < x0+tl && p.y < y0+tl},
		{x1 - tr, y0 + tr, tr, p.x > x1-tr && p.y < y0+tr},
		{x1 - br, y1 - br, br, p.x > x1-br && p.y > y1-br},
		{x0 + bl, y1 - bl, bl, p.x < x0+bl && p.y > y1-bl},
	}
	for _, c := range corners {
		if c.in && c.r > 0 && math.Hypot(p.x-c.cx, p.y-c.cy) > c.r {
			return false
		}
	}
	return true
}

func inPolygon(p point, poly []point) bool {
	inside := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.y > p.y) != (b.y > p.y) &&
			p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
			inside = !inside
		}
	}
	return inside
}

func sample(p point) color.RGBA {
	if !inRoundedRect(p, 0, 0, 512, 512, bgRadius, bgRadius, bgRadius, bgRadius) {
		return color.RGBA{}
	}
	c := paper
	if !inRoundedRect(p, borderWidth, borderWidth, 512-borderWidth, 512-borderWidth,
		bgRadius-borderWidth, bgRadius-borderWidth, bgRadius-borderWidth, bgRadius-borderWidth) {
		c = border
	}
	stem := p.x >= stemL && p.x <= stemR && p.y >= top && p.y <= bottom
	bowl := inRoundedRect(p, stemL, top, bowlR, bowlB, 0, 64, 96, 0)
	counter := inRoundedRect(p, stemR, counterT, counterR, counterB, 0, 44, 44, 0)
	if (stem || bowl) && !counter {
		c = ink
		for _, s := range stripes {
			if inPolygon(p, s) {
				c = paper
			}
		}
		for _, x := range dotX {
			if math.Hypot(p.x-x, p.y-dotY) <= dotR {
				c = paper
			}
		}
	}
	return c
}

// render rasterizes the logo at size px with 4x4 supersampling.
func render(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	scale := 512.0 / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := point{
						(float64(x) + (float64(sx)+0.5)/ss) * scale,
						(float64(y) + (float64(sy)+0.5)/ss) * scale,
					}
					c := sample(p)
					r += float64(c.R) * float64(c.A) / 255
					g += float64(c.G) * float64(c.A) / 255
					b += float64(c.B) * float64(c.A) / 255
					a += float64(c.A)
				}
			}
			n := float64(ss * ss)
			alpha := a / n
			if alpha == 0 {
				continue
			}
			img.SetRGBA(x, y, color.RGBA{
				uint8(r / n * 255 / alpha), uint8(g / n * 255 / alpha),
				uint8(b / n * 255 / alpha), uint8(alpha),
			})
		}
	}
	return img
}

func pngBytes(size int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, render(size))
	return buf.Bytes()
}

func svg() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">
  <rect x="2.5" y="2.5" width="507" height="507" rx="110" fill="#ffffff" stroke="#e2e2e2" stroke-width="5"/>
  <path fill="#171717" fill-rule="evenodd" d="M116 96 H340 A64 64 0 0 1 404 160 V224 A96 96 0 0 1 308 320 H236 V416 H116 Z M236 176 H292 A44 44 0 0 1 336 220 A44 44 0 0 1 292 264 H236 Z"/>
  <polygon points="266,96 116,246 116,226 246,96" fill="#ffffff"/>
  <polygon points="116,104 194,182 180,196 116,132" fill="#ffffff"/>
  <circle cx="292" cy="136" r="13" fill="#ffffff"/>
  <circle cx="332" cy="136" r="13" fill="#ffffff"/>
  <circle cx="372" cy="136" r="13" fill="#ffffff"/>
</svg>
`
}

var iconSizes = []int{16, 24, 32, 48, 64, 128, 256}

// ico packs PNG payloads at iconSizes into an .ico file.
func ico() []byte {
	images := make([][]byte, len(iconSizes))
	for i, s := range iconSizes {
		images[i] = pngBytes(s)
	}
	var buf bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&buf, le, [3]uint16{0, 1, uint16(len(images))})
	offset := 6 + 16*len(images)
	for i, img := range images {
		dim := byte(iconSizes[i])
		if iconSizes[i] >= 256 {
			dim = 0
		}
		buf.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&buf, le, [2]uint16{1, 32})
		_ = binary.Write(&buf, le, uint32(len(img)))
		_ = binary.Write(&buf, le, uint32(offset))
		offset += len(img)
	}
	for _, img := range images {
		buf.Write(img)
	}
	return buf.Bytes()
}

// syso builds a COFF object with RT_ICON/RT_GROUP_ICON resources so
// the Go linker embeds the icon into the Windows executable.
func syso(arch string) ([]byte, error) {
	machineReloc := map[string][2]uint16{
		"amd64": {0x8664, 0x0003},
		"arm64": {0xaa64, 0x0002},
	}
	mr, ok := machineReloc[arch]
	if !ok {
		return nil, fmt.Errorf("unsupported arch %q", arch)
	}
	images := make([][]byte, len(iconSizes))
	for i, s := range iconSizes {
		images[i] = pngBytes(s)
	}
	var group bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&group, le, [3]uint16{0, 1, uint16(len(images))})
	for i, img := range images {
		dim := byte(iconSizes[i])
		if iconSizes[i] >= 256 {
			dim = 0
		}
		group.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&group, le, [2]uint16{1, 32})
		_ = binary.Write(&group, le, uint32(len(img)))
		_ = binary.Write(&group, le, uint16(i+1))
	}
	res := map[uint16]map[uint16][]byte{3: {}, 14: {1: group.Bytes()}}
	for i, img := range images {
		res[3][uint16(i+1)] = img
	}
	types := []uint16{3, 14}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	dirSize := func(n int) int { return 16 + 8*n }
	size := dirSize(len(types))
	count := 0
	for _, t := range types {
		size += dirSize(len(res[t])) + len(res[t])*dirSize(1)
		count += len(res[t])
	}
	entriesAt := size
	dataAt := entriesAt + 16*count
	raw := make([]byte, dataAt)
	dir := func(at, n int) { le.PutUint16(raw[at+14:], uint16(n)) }
	var relocs []uint32
	var data bytes.Buffer
	dir(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt
	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := make([]int, 0, len(res[t]))
		for id := range res[t] {
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		idDir := next
		dir(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			dir(next, 1)
			le.PutUint32(raw[next+16:], 0x0409) // en-US
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)
			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len()))
			le.PutUint32(raw[entry+4:], uint32(len(res[t][uint16(id)])))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(res[t][uint16(id)])
		}
	}
	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}
	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)
	_ = binary.Write(&out, le, struct {
		Machine, Sections          uint16
		Time, Symbols, SymbolCount uint32
		OptionalHeaderSize, Chars  uint16
	}{mr[0], 1, 0, uint32(symbolsAt), 1, 0, 0})
	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt),
		uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)
		_ = binary.Write(&out, le, uint32(0))
		_ = binary.Write(&out, le, mr[1])
	}
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0))
	_ = binary.Write(&out, le, uint16(1))
	_ = binary.Write(&out, le, uint16(0))
	out.Write([]byte{3, 0})
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes(), nil
}

func main() {
	sysoArch := flag.String("syso", "", "emit a Windows .syso for this arch (amd64/arm64)")
	out := flag.String("o", "", "output path for -syso")
	flag.Parse()
	if *sysoArch != "" {
		data, err := syso(*sysoArch)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *out == "" {
			fmt.Fprintln(os.Stderr, "-o is required with -syso")
			os.Exit(1)
		}
		if err := os.WriteFile(*out, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	files := map[string][]byte{
		"logo.svg":     []byte(svg()),
		"logo.png":     pngBytes(1024),
		"logo-256.png": pngBytes(256),
		"logo-128.png": pngBytes(128),
		"logo-64.png":  pngBytes(64),
		"logo-32.png":  pngBytes(32),
		"logo.ico":     ico(),
	}
	for name, data := range files {
		path := filepath.Join("assets", name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", path, len(data))
	}
}
