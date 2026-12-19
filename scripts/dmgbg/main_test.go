package main

import "testing"

// Стрелка лежит между значками (Finder рисует значок 112 pt вокруг центра) и не задевает их.
func TestArrowBetweenIcons(t *testing.T) {
	const half = 56
	if arrowFrom-shaft <= AppX+half || arrowTo >= LinkX-half {
		t.Fatalf("arrow %v..%v overlaps icons", arrowFrom, arrowTo)
	}
	if !inArrow((arrowFrom+arrowTo)/2, IconY) || !inArrow(arrowTo-1, IconY) {
		t.Fatal("arrow body missing")
	}
	if inArrow(AppX, IconY) || inArrow(LinkX, IconY) || inArrow(arrowFrom+20, IconY+shaft+2) {
		t.Fatal("arrow drawn outside its shape")
	}
	img := render(1)
	if c := img.RGBAAt((arrowFrom+arrowTo)/2, IconY); c.R > 0xb0 {
		t.Fatalf("arrow pixel too light: %v", c)
	}
	if c := img.RGBAAt(10, 10); c.R < 0xf0 {
		t.Fatalf("background too dark: %v", c)
	}
}
