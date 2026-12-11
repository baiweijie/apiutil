package main

import "github.com/egoist/mygo/ui"

// The light palette of the workspace, as the reference draws it.
var (
	bgPage      = ui.Hex("#F5F6F8")
	bgCard      = ui.Hex("#FFFFFF")
	bgInput     = ui.Hex("#F7F8FA")
	bgHeader    = ui.Hex("#FAFBFC")
	bgHover     = ui.Hex("#F2F3F5")
	borderColor = ui.Hex("#E3E5E9")
	borderSoft  = ui.Hex("#EEF0F3")

	textPrimary   = ui.Hex("#1D2129")
	textSecondary = ui.Hex("#4E5969")
	textMuted     = ui.Hex("#86909C")
	textFaint     = ui.Hex("#C0C4CC")

	accent      = ui.Hex("#FF6A00")
	accentHover = ui.Hex("#FF8324")
	accentSoft  = ui.Hex("#FFF3E9")

	green      = ui.Hex("#00B42A")
	greenSoft  = ui.Hex("#E8F8EC")
	blue       = ui.Hex("#165DFF")
	blueSoft   = ui.Hex("#EAF1FF")
	red        = ui.Hex("#F53F3F")
	redSoft    = ui.Hex("#FFECE8")
	purple     = ui.Hex("#722ED1")
	purpleSoft = ui.Hex("#F5E8FF")
	orange     = ui.Hex("#FF7D00")
	orangeSoft = ui.Hex("#FFF7E8")
)

var white = ui.RGB(255, 255, 255)

// appTheme is the theme the whole window builds with: the light look, the
// accent of the reference and its roomier defaults.
func appTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = bgPage
	t.Surface = bgCard
	t.SurfaceHover = bgHover
	t.SurfacePressed = ui.Hex("#E8EAEE")
	t.Border = borderColor
	t.Text = textPrimary
	t.TextMuted = textMuted
	t.Accent = accent
	t.AccentHover = accentHover
	t.AccentPressed = ui.Hex("#E85F00")
	t.AccentText = white
	t.Danger = red
	t.Success = green
	t.Warning = orange
	t.Selection = accent.Alpha(0.18)
	t.Focus = accent
	t.Radius = 6
	t.Spacing = 3
	t.FontSize = 13
	return t
}

// methodColor is the color of an HTTP method's label.
func methodColor(m string) ui.Color {
	switch m {
	case "GET":
		return green
	case "POST":
		return orange
	case "PUT":
		return blue
	case "DELETE":
		return red
	case "PATCH":
		return purple
	}
	return textSecondary
}

// methodTint is the soft background behind a method's label.
func methodTint(m string) ui.Color {
	switch m {
	case "GET":
		return greenSoft
	case "POST":
		return orangeSoft
	case "PUT":
		return blueSoft
	case "DELETE":
		return redSoft
	case "PATCH":
		return purpleSoft
	}
	return bgInput
}
