package share

import (
	_ "embed"
	"image"
	"strings"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/Cinzel.ttf
var cinzelTTF []byte

//go:embed fonts/EBGaramond.ttf
var garamondTTF []byte

//go:embed fonts/EBGaramond-Italic.ttf
var italicTTF []byte

type typeface struct {
	font  *opentype.Font
	sizes map[float64]font.Face
}

type fonts struct{ caps, text, italic *typeface }

func loadFonts() (*fonts, error) {
	var out [3]*typeface
	for i, ttf := range [][]byte{cinzelTTF, garamondTTF, italicTTF} {
		f, err := opentype.Parse(ttf)
		if err != nil {
			return nil, err
		}
		out[i] = &typeface{f, map[float64]font.Face{}}
	}
	return &fonts{out[0], out[1], out[2]}, nil
}

func (t *typeface) at(size float64) font.Face {
	if f := t.sizes[size]; f != nil {
		return f
	}
	f, err := opentype.NewFace(t.font, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err) // only for a nonsensical size
	}
	t.sizes[size] = f
	return f
}

// style is a face with letter spacing.
type style struct {
	face  *typeface
	size  float64
	track float64
}

func (s style) width(text string) float64 {
	w := float64(font.MeasureString(s.face.at(s.size), text)) / 64
	return w + s.track*float64(len([]rune(text))-1)
}

// cut shortens text to fit max.
func (s style) cut(text string, max float64) string {
	if s.width(text) <= max {
		return text
	}
	r := []rune(text)
	for len(r) > 1 && s.width(string(r)+"…") > max {
		r = r[:len(r)-1]
	}
	return strings.TrimRight(string(r), " -_.,") + "…"
}

// lines wraps text at spaces, hyphens and underscores into at most n lines.
func (s style) lines(text string, max float64, n int) []string {
	var parts []string
	start := 0
	r := []rune(text)
	for i, c := range r {
		if unicode.IsSpace(c) || c == '-' || c == '_' || c == '/' {
			parts = append(parts, string(r[start:i+1]))
			start = i + 1
		}
	}
	parts = append(parts, string(r[start:]))
	var out []string
	line := ""
	for i, p := range parts {
		if line != "" && s.width(strings.TrimSpace(line+p)) > max {
			if len(out) == n-1 {
				return append(out, s.cut(line+strings.Join(parts[i:], ""), max))
			}
			out, line = append(out, strings.TrimSpace(line)), ""
		}
		line += p
	}
	return append(out, s.cut(strings.TrimSpace(line), max))
}

// mask renders text centred on x with its baseline on y.
func (s style) mask(text string, x, y float64) (*image.Alpha, image.Point) {
	const pad = 4
	face := s.face.at(s.size)
	w, asc := s.width(text), s.size*1.1
	left := x - w/2
	org := image.Pt(int(left)-pad, int(y-asc)-pad)
	m := image.NewAlpha(image.Rect(0, 0, int(w)+3*pad+int(s.size/2), int(s.size*1.6)+2*pad))
	d := font.Drawer{Dst: m, Src: image.Opaque, Face: face}
	fx := func(v float64) fixed.Int26_6 { return fixed.Int26_6(v * 64) }
	d.Dot = fixed.Point26_6{X: fx(left - float64(org.X)), Y: fx(y - float64(org.Y))}
	prev := rune(-1)
	for _, c := range text {
		if prev >= 0 {
			d.Dot.X += face.Kern(prev, c)
		}
		d.DrawString(string(c))
		d.Dot.X += fx(s.track)
		prev = c
	}
	return m, org
}

// write paints text on the scene.
func (c *canvas) write(s style, text string, x, y float64, col rgb, alpha float64) {
	m, o := s.mask(text, x, y)
	c.each(float64(o.X), float64(o.Y), float64(o.X+m.Rect.Dx()-1), float64(o.Y+m.Rect.Dy()-1), func(px, py int) {
		c.blend(px, py, col, alpha*float64(m.AlphaAt(px-o.X, py-o.Y).A)/255)
	})
}

// carve cuts text into stone: dark inside, with light caught on the lower lip.
func (c *canvas) carve(s style, text string, x, y, depth float64) {
	if text == "" {
		return
	}
	m, o := s.mask(text, x, y)
	at := func(px, py int) float64 { return float64(m.AlphaAt(px-o.X, py-o.Y).A) / 255 }
	c.each(float64(o.X), float64(o.Y), float64(o.X+m.Rect.Dx()), float64(o.Y+m.Rect.Dy()), func(px, py int) {
		in := at(px, py)
		if lip := at(px+1, py-1) * (1 - in); lip > 0 {
			c.blend(px, py, rgb{0.88, 0.91, 0.94}, lip*0.50)
		}
		c.blend(px, py, rgb{0.035, 0.042, 0.055}, in*depth)
	})
}
