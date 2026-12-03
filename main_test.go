package main

import (
	"bytes"
	"image/png"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Every frame is there, is a PNG within TECHO5's image limits, and all of them fit the 8 MB budget.
func TestFrames(t *testing.T) {
	total := 0
	for _, st := range states {
		for k := 0; k < frames; k++ {
			name := frameName(st, k)
			b, err := frameFiles.ReadFile("frames/" + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			if len(b) > 256<<10 {
				t.Errorf("%s is %d bytes, over 256 KB", name, len(b))
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(b))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			total += api.ImageCost(cfg.Width, cfg.Height, len(b))
		}
	}
	if total > 8<<20 {
		t.Errorf("frames take %d bytes decoded, over the 8 MB budget", total)
	}
}

// The page, both views, and every card pass the device's own scene checks.
func TestScenes(t *testing.T) {
	f := &face{state: "idle"}
	if err := api.ValidScene(api.OnPage, f.page(), nil); err != nil {
		t.Errorf("page: %v", err)
	}
	for _, p := range []string{"agenda", "groceries", "help"} {
		f.panel = p
		if err := api.ValidScene(api.OnPage, f.page(), nil); err != nil {
			t.Errorf("%s panel: %v", p, err)
		}
	}
}
