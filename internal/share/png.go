// Package share draws the cemetery and, if asked, uploads the picture.
package share

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Stone is what one tombstone says.
type Stone struct{ Name, Dates, Words, Cause, Stack string }

const (
	maxCols, maxStones = 4, 24
	stoneW, stoneH     = 300, 320
	gap, top, bottom   = 30, 190, 110
)

var (
	sky   = color.RGBA{13, 15, 24, 255}
	rock  = color.RGBA{112, 118, 132, 255}
	face  = color.RGBA{86, 92, 106, 255}
	grass = color.RGBA{38, 66, 45, 255}
	white = color.RGBA{238, 240, 245, 255}
	dim   = color.RGBA{178, 184, 198, 255}
	acid  = color.RGBA{166, 255, 77, 255}
)

func newFace(ttf []byte, size float64) (font.Face, error) {
	f, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72})
}

// center writes s centred on x, shortening it to fit max pixels.
func center(img *image.RGBA, f font.Face, c color.Color, x, y, max int, s string) {
	r := []rune(s)
	for len(r) > 1 && font.MeasureString(f, s).Ceil() > max {
		r = r[:len(r)-1]
		s = strings.TrimSpace(string(r)) + "…"
	}
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: f}
	d.Dot = fixed.P(x-d.MeasureString(s).Ceil()/2, y)
	d.DrawString(s)
}

func stone(img *image.RGBA, x, y, inset int, c color.RGBA) {
	w, h := stoneW-2*inset, stoneH-2*inset
	r := w / 2
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			if dy < r && (dx-r)*(dx-r)+(dy-r)*(dy-r) > r*r {
				continue
			}
			img.Set(x+inset+dx, y+inset+dy, c)
		}
	}
}

// PNG writes a picture of the graves to path.
func PNG(path string, stones []Stone, total int, summary string) error {
	shown := min(len(stones), maxStones)
	cols := min(maxCols, max(2, shown))
	rows := max(1, (shown+cols-1)/cols)
	width := cols*stoneW + (cols+1)*gap
	height := top + rows*(stoneH+gap) + bottom
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(sky), image.Point{}, draw.Src)

	var faces []font.Face
	for _, spec := range []struct {
		ttf  []byte
		size float64
	}{{gomonobold.TTF, 72}, {gomono.TTF, 24}, {gomonobold.TTF, 26}, {gomono.TTF, 17}} {
		f, err := newFace(spec.ttf, spec.size)
		if err != nil {
			return err
		}
		faces = append(faces, f)
	}
	title, sub, name, small := faces[0], faces[1], faces[2], faces[3]
	center(img, title, white, width/2, 95, width, "GRAVEYARD")
	center(img, sub, acid, width/2, 140, width, "Built with ZeroFucks")
	for i := 0; i < shown; i++ {
		s := stones[i]
		x, y := gap+(i%cols)*(stoneW+gap), top+(i/cols)*(stoneH+gap)
		stone(img, x, y, 0, rock)
		stone(img, x, y, 8, face)
		mid, fit := x+stoneW/2, stoneW-36
		center(img, name, white, mid, y+100, fit, "R.I.P.")
		center(img, name, white, mid, y+145, fit, s.Name)
		center(img, small, dim, mid, y+180, fit, s.Dates)
		center(img, small, acid, mid, y+210, fit, s.Stack)
		if s.Words != "" {
			center(img, small, white, mid, y+248, fit, `"`+s.Words+`"`)
		}
		center(img, small, dim, mid, y+285, fit, s.Cause)
		draw.Draw(img, image.Rect(x-10, y+stoneH, x+stoneW+10, y+stoneH+10), image.NewUniform(grass), image.Point{}, draw.Src)
	}
	if total > shown {
		summary = fmt.Sprintf("+ %d more · %s", total-shown, summary)
	}
	center(img, sub, white, width/2, height-45, width-40, summary)

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
