// dmgbg рисует фон окна образа vpnlock: светлый градиент и стрелку от значка
// приложения к ярлыку «Программы». Координаты совпадают с раскладкой в build-macos.sh.
//
//	go run ./scripts/dmgbg OUT.png SCALE
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strconv"
)

const (
	Width, Height = 540, 380 // окно Finder без заголовка, в точках
	IconY         = 170      // центр значков по вертикали
	AppX, LinkX   = 140, 400 // центры значков vpnlock.app и «Программы»
	arrowFrom     = 214      // хвост стрелки
	arrowTo       = 326      // острие
	shaft         = 5.0      // полутолщина древка
	headLen       = 30.0
	headHalf      = 22.0
)

// inArrow — точка (в точках окна) внутри стрелки: древко со скруглённым хвостом и наконечник.
func inArrow(x, y float64) bool {
	dy := math.Abs(y - IconY)
	headBase := arrowTo - headLen
	if x >= arrowFrom && x <= headBase+1 && dy <= shaft {
		return true
	}
	if math.Hypot(x-arrowFrom, y-IconY) <= shaft {
		return true
	}
	return x >= headBase && x <= arrowTo && dy <= headHalf*(arrowTo-x)/headLen
}

func mix(a, b uint8, t float64) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5) }

func render(scale int) *image.RGBA {
	w, h := Width*scale, Height*scale
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	top := color.RGBA{0xf7, 0xf8, 0xfa, 0xff}
	bottom := color.RGBA{0xe6, 0xe9, 0xee, 0xff}
	arrow := color.RGBA{0x9a, 0xa3, 0xae, 0xff}
	const ss = 4 // сглаживание: 4×4 выборки на пиксель
	for py := 0; py < h; py++ {
		t := float64(py) / float64(h-1)
		bg := color.RGBA{mix(top.R, bottom.R, t), mix(top.G, bottom.G, t), mix(top.B, bottom.B, t), 0xff}
		for px := 0; px < w; px++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(scale)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(scale)
					if inArrow(x, y) {
						hits++
					}
				}
			}
			c := float64(hits) / (ss * ss)
			img.SetRGBA(px, py, color.RGBA{mix(bg.R, arrow.R, c), mix(bg.G, arrow.G, c), mix(bg.B, arrow.B, c), 0xff})
		}
	}
	return img
}

func main() {
	if len(os.Args) != 3 {
		os.Stderr.WriteString("usage: dmgbg OUT.png SCALE\n")
		os.Exit(2)
	}
	scale, err := strconv.Atoi(os.Args[2])
	if err != nil || scale < 1 || scale > 4 {
		os.Stderr.WriteString("SCALE: 1..4\n")
		os.Exit(2)
	}
	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	if err := png.Encode(f, render(scale)); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
}
