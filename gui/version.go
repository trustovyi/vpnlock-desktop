package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type supportLabel struct {
	widget.Label
	copyInfo func()
}

func (l *supportLabel) Tapped(*fyne.PointEvent) { l.copyInfo() }

func (u *ui) versionLabel() fyne.CanvasObject {
	dev := u.session.Device()
	caption := "System Kill Switch " + dev.AppVersion
	l := &supportLabel{}
	l.Text = caption
	l.Alignment = fyne.TextAlignCenter
	l.SizeName = theme.SizeNameCaptionText
	l.Importance = widget.MediumImportance
	l.copyInfo = func() {
		if dev.ID == "" || dev.AppVersion == "" {
			return
		}
		u.app.Clipboard().SetContent(caption + "\nID компьютера: " + dev.ID)
	}
	l.ExtendBaseWidget(l)
	return l
}
