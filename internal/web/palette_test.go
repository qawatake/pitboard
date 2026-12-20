package web

import (
	"bytes"
	"math"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/qawatake/pitboard/internal/page"
)

// The browser's colors are the palette's: app.css defines a token for each
// name (light and dark), and for each code color, and no other color
// token but the neutral ones.
func TestPaletteCSS(t *testing.T) {
	b, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	neutral := []string{"bg", "fg", "line", "surface", "shadow", "scrim", "on-scrim"}
	var names []string
	for _, c := range page.Palette {
		names = append(names, c.Name)
	}
	// The code colors (page.CodeColors), for a Code block only (inline:
	// for an inline code span).
	for _, c := range page.CodeColors {
		names = append(names, "code-"+c)
		if c == page.CodeInline {
			if !bytes.Contains(b, []byte("code.icode { cursor: copy; color: var(--code-inline); }")) {
				t.Errorf("app.css does not color an inline code span with --code-inline")
			}
			continue
		}
		if !regexp.MustCompile(`pre\.code \.c-` + c + ` \{ color: var\(--code-` + c + `\); \}`).Match(b) {
			t.Errorf("app.css has no rule for the code color %q", c)
		}
	}
	re := regexp.MustCompile(`--([a-z-]+): (#[0-9a-f]{3,8}|rgb\([^)]*\))`)
	count := map[string]int{}
	for _, m := range re.FindAllSubmatch(b, -1) {
		n := string(m[1])
		if !slices.Contains(names, n) && !slices.Contains(neutral, n) {
			t.Errorf("app.css defines the color %q, which is no palette name", n)
		}
		count[n]++
	}
	for _, n := range names {
		if count[n] < 3 { // light, dark by the system, dark by choice
			t.Errorf("app.css defines %q %d times, want light and both darks", n, count[n])
		}
	}
	// Colors are used through the tokens only.
	if m := regexp.MustCompile(`(?m)^[^-\n]*color: #`).Find(b); m != nil {
		t.Errorf("a color outside the tokens: %s", m)
	}
}

// The code colors read on their page: a contrast of 4.5:1 at least on
// the page's background, light and dark (WEB2: faint text too).
func TestCodeColorsContrast(t *testing.T) {
	b, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	lum := func(hex string) float64 {
		var l float64
		for i, w := range []float64{0.2126, 0.7152, 0.0722} {
			v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
			c := float64(v) / 255
			if c <= 0.03928 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			l += w * c
		}
		return l
	}
	contrast := func(a, b string) float64 {
		x, y := lum(a), lum(b)
		if x < y {
			x, y = y, x
		}
		return (x + 0.05) / (y + 0.05)
	}
	bgs := regexp.MustCompile(`--bg: (#[0-9a-f]{6})`).FindAllSubmatch(b, -1)
	if len(bgs) < 2 {
		t.Fatalf("want the light and dark backgrounds, got %d", len(bgs))
	}
	for _, c := range page.CodeColors {
		got := regexp.MustCompile(`--code-`+c+`: (#[0-9a-f]{6})`).FindAllSubmatch(b, -1)
		if len(got) < 2 {
			t.Fatalf("code color %q: want light and dark, got %d", c, len(got))
		}
		for i, bg := range []string{string(bgs[0][1]), string(bgs[1][1])} {
			if r := contrast(string(got[i][1]), bg); r < 4.5 {
				t.Errorf("code color %q %s on %s: contrast %.2f, want 4.5 at least", c, got[i][1], bg, r)
			}
		}
	}
}
