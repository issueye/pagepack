package assets

import (
	"bytes"
	"image"
	_ "image/png"
	"os"
	"strings"
	"testing"
)

func TestLogoAssets(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		size int
	}{
		"logo.png":     {LogoPNG, 1024},
		"logo-256.png": {Logo256PNG, 256},
		"logo-128.png": {Logo128PNG, 128},
		"logo-64.png":  {Logo64PNG, 64},
		"logo-32.png":  {Logo32PNG, 32},
	} {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(tc.data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.Width != tc.size || cfg.Height != tc.size {
			t.Errorf("%s: %dx%d, want %dx%d", name, cfg.Width, cfg.Height, tc.size, tc.size)
		}
	}
	if !strings.Contains(string(LogoSVG), `viewBox="0 0 512 512"`) {
		t.Error("logo.svg missing 512 viewBox")
	}
	ico, err := os.ReadFile("logo.ico")
	if err != nil {
		t.Fatal(err)
	}
	if len(ico) < 6 || ico[0] != 0 || ico[2] != 1 || ico[4] != 7 {
		t.Errorf("logo.ico header = %v, want reserved=0 type=1 count=7", ico[:6])
	}
}
