package viewer

import (
	"testing"

	"github.com/qawatake/pitboard/internal/page"
)

// Every color of the palette has a color on the terminal.
func TestPaletteMapped(t *testing.T) {
	for _, c := range page.Palette {
		if palette[c.Name] == "" {
			t.Errorf("no terminal color for %q", c.Name)
		}
	}
	if len(palette) != len(page.Palette) {
		t.Errorf("the terminal maps %d colors, the palette has %d", len(palette), len(page.Palette))
	}
}

// Every code color has a color on the terminal, and no other is mapped.
func TestCodePaletteMapped(t *testing.T) {
	for _, c := range page.CodeColors {
		if codePalette[c] == "" {
			t.Errorf("no terminal color for the code color %q", c)
		}
	}
	if len(codePalette) != len(page.CodeColors) {
		t.Errorf("the terminal maps %d code colors, there are %d", len(codePalette), len(page.CodeColors))
	}
}
