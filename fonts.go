package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// defaultFontSize is the size the app is drawn at, and the size a region's
// 字号 is the scale of.
const defaultFontSize = 13

// regionFont is the font of one part of the window.
type regionFont struct {
	Family string `json:"family,omitempty"` // "" is the system's
	Size   string `json:"size,omitempty"`   // "" is defaultFontSize
}

// fontsConfig holds the fonts of the window's regions.
type fontsConfig struct {
	Tree     regionFont `json:"tree"`
	Request  regionFont `json:"request"`
	Response regionFont `json:"response"`
	UI       regionFont `json:"ui"`
}

// The region being built: the family its texts take, the family its code
// takes, and the scale of its sizes.
var (
	fontFamily string
	codeFont   string
	fontScale  float32 = 1
)

// fs scales a text size by the region's font size.
func fs(n float32) float32 {
	if fontScale == 1 {
		return n
	}
	return float32(math.Round(float64(n*fontScale)*2)) / 2
}

// mono is the family of code: the region's when it names one, else the
// system's monospace.
func mono() string {
	if codeFont != "" {
		return codeFont
	}
	return "monospace"
}

// useFont makes a region's settings the ones fonts are built with until the
// next region starts. An empty family follows the window's.
func (a *app) useFont(f regionFont) {
	codeFont = f.Family
	fontFamily = f.Family
	if fontFamily == "" {
		fontFamily = a.fonts.UI.Family
	}
	size := float32(defaultFontSize)
	if v, err := strconv.ParseFloat(f.Size, 32); err == nil && v >= 8 && v <= 24 {
		size = float32(v)
	}
	fontScale = size / defaultFontSize
}

// fontSizeOf is the size a region's texts are built at.
func fontSizeOf(f regionFont) float32 {
	if v, err := strconv.ParseFloat(f.Size, 32); err == nil && v >= 8 && v <= 24 {
		return float32(v)
	}
	return defaultFontSize
}

// fontSizes are the choices of 字号; "" is the default size.
var fontSizes = []string{"", "11", "12", "14", "15", "16", "18"}

// sizeLabel names a size choice.
func sizeLabel(size string) string {
	if size == "" {
		return "默认（13）"
	}
	return size
}

// familyLabel names a family choice; "" is the system's font.
func familyLabel(family string) string {
	if family == "" {
		return "系统默认"
	}
	return family
}

// fontFamilies lists the choices of 字体: the system's first, then every
// family the system has. The list is read once, when the settings first
// ask for it.
func (a *app) fontFamilies() []string {
	if a.familyNames == nil {
		a.familyNames = []string{""}
		for _, f := range ui.FontFamilies() {
			a.familyNames = append(a.familyNames, f.Name)
		}
	}
	return a.familyNames
}

// fontField is the text of one region's font field in the settings page,
// which filters the families while its popup shows.
type fontField struct {
	text string
	open bool
}

// fontMatches filters families by what is typed, ignoring case: those
// whose name starts with it first, then those containing it, then those
// spelling it with some letters skipped, as "consl" spells Consolas.
func fontMatches(families []string, query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return families
	}
	var starts, contains, spread []string
	for _, name := range families {
		label := strings.ToLower(familyLabel(name))
		switch {
		case strings.HasPrefix(label, q):
			starts = append(starts, name)
		case strings.Contains(label, q):
			contains = append(contains, name)
		case spells(label, q):
			spread = append(spread, name)
		}
	}
	return append(append(starts, contains...), spread...)
}

// spells reports whether q's runes appear in s in order, gaps aside.
func spells(s, q string) bool {
	rest := []rune(q)
	for _, r := range s {
		if len(rest) == 0 {
			return true
		}
		if r == rest[0] {
			rest = rest[1:]
		}
	}
	return len(rest) == 0
}
