package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"image/color"
)

type settingsTheme struct {
	windowStyle
	danger bool
}

func (s *settingsTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if n == theme.ColorNameDisabled {
		if v == theme.VariantLight {
			return color.NRGBA{84, 99, 110, 255}
		}
		return color.NRGBA{169, 181, 192, 255}
	}
	if s.danger && n == theme.ColorNameForeground {
		if v == theme.VariantLight {
			return color.NRGBA{161, 59, 54, 255}
		}
		return color.NRGBA{239, 151, 144, 255}
	}
	if n == theme.ColorNameFocus {
		return color.NRGBA{57, 157, 121, 130}
	}
	return s.windowStyle.Color(n, v)
}
func settingText(title, detail string) fyne.CanvasObject {
	hint := widget.NewLabel(detail)
	hint.SizeName = theme.SizeNameCaptionText
	hint.Importance = widget.LowImportance
	return container.New(layout.NewCustomPaddedVBoxLayout(-8), bold(title), hint)
}

type settingSwitch struct {
	widget.Check
	focused bool
}

func newSwitch() *settingSwitch       { s := &settingSwitch{}; s.ExtendBaseWidget(s); return s }
func (s *settingSwitch) FocusGained() { s.focused = true; s.Refresh() }
func (s *settingSwitch) FocusLost()   { s.focused = false; s.Refresh() }
func (s *settingSwitch) CreateRenderer() fyne.WidgetRenderer {
	r := &switchRenderer{s, canvas.NewRectangle(nil), canvas.NewCircle(color.White)}
	r.rail.CornerRadius = 12
	r.Refresh()
	return r
}

type switchRenderer struct {
	s    *settingSwitch
	rail *canvas.Rectangle
	knob *canvas.Circle
}

func (r *switchRenderer) Destroy()                     {}
func (r *switchRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.rail, r.knob} }
func (r *switchRenderer) MinSize() fyne.Size           { return fyne.NewSize(48, 44) }
func (r *switchRenderer) Layout(sz fyne.Size) {
	x, y := (sz.Width-44)/2, (sz.Height-24)/2
	r.rail.Resize(fyne.NewSize(44, 24))
	r.rail.Move(fyne.NewPos(x, y))
	if r.s.Checked {
		x += 20
	}
	r.knob.Resize(fyne.NewSize(18, 18))
	r.knob.Move(fyne.NewPos(x+3, y+3))
}
func (r *switchRenderer) Refresh() {
	r.rail.FillColor = color.NRGBA{111, 122, 133, 255}
	if r.s.Checked {
		r.rail.FillColor = color.NRGBA{35, 132, 96, 255}
	}
	if r.s.Disabled() {
		r.rail.FillColor = theme.DisabledColor()
	}
	r.rail.StrokeWidth = 0
	if r.s.focused {
		r.rail.StrokeWidth = 2
		r.rail.StrokeColor = theme.ForegroundColor()
	}
	r.Layout(r.s.Size())
	r.rail.Refresh()
	r.knob.Refresh()
}
