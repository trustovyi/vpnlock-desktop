package main

import (
	_ "embed"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"image/color"
)

//go:embed assets/gear.svg
var gearSVG []byte

type windowStyle struct {
	fyne.Theme
	header, account, urgent bool
}

func (s *windowStyle) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameInputRadius {
		return 10
	}
	if s.header {
		switch n {
		case theme.SizeNameInnerPadding:
			return 2
		case theme.SizeNameText:
			return 13
		case theme.SizeNameSubHeadingText:
			return 19
		}
	}
	return s.Theme.Size(n)
}

func (s *windowStyle) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	light := v == theme.VariantLight
	if n == theme.ColorNameWarning || (s.account && s.urgent && (n == theme.ColorNameHyperlink || n == theme.ColorNameForeground)) {
		if light {
			return color.NRGBA{158, 72, 12, 255}
		}
		return color.NRGBA{255, 181, 109, 255}
	}
	switch n {
	case theme.ColorNameHyperlink, theme.ColorNameForeground:
		if light {
			return color.NRGBA{48, 56, 66, 255}
		}
		return color.NRGBA{228, 231, 235, 255}
	case theme.ColorNameSuccess:
		if light {
			return color.NRGBA{30, 117, 82, 255}
		}
		return color.NRGBA{124, 206, 166, 255}
	case theme.ColorNameError:
		return color.NRGBA{193, 68, 64, 255}
	case theme.ColorNamePrimary:
		return color.NRGBA{37, 119, 88, 255}
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnError:
		return color.White
	}
	return s.Theme.Color(n, v)
}
