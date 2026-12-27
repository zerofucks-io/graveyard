package share

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
)

type rgb struct{ r, g, b float64 }

func (c rgb) mul(k float64) rgb { return rgb{c.r * k, c.g * k, c.b * k} }
func (c rgb) mix(d rgb, t float64) rgb {
	return rgb{c.r + (d.r-c.r)*t, c.g + (d.g-c.g)*t, c.b + (d.b-c.b)*t}
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func smooth(a, b, v float64) float64 {
	t := clamp((v-a)/(b-a), 0, 1)
	return t * t * (3 - 2*t)
}

// canvas holds colours from 0 to 1.
type canvas struct {
	w, h int
	px   []rgb
	look
}

func newCanvas(w, h int) *canvas { return &canvas{w: w, h: h, px: make([]rgb, w*h), look: night} }

func (c *canvas) blend(x, y int, col rgb, a float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h || a <= 0 {
		return
	}
	p := &c.px[y*c.w+x]
	*p = p.mix(col, math.Min(a, 1))
}

// each runs fn over a box, clipped to the canvas. fn may only write its own pixel.
func (c *canvas) each(x0, y0, x1, y1 float64, fn func(x, y int)) {
	top, end := int(math.Max(0, y0)), min(c.h, int(y1)+1)
	left, right := int(math.Max(0, x0)), min(c.w, int(x1)+1)
	rows := func(from, step int) {
		for y := from; y < end; y += step {
			for x := left; x < right; x++ {
				fn(x, y)
			}
		}
	}
	if (end-top)*(right-left) < 20000 {
		rows(top, 1)
		return
	}
	// Every pixel is written once per pass, so rows can be shared out.
	var wg sync.WaitGroup
	n := runtime.NumCPU()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows(top+i, n)
		}()
	}
	wg.Wait()
}

func (c *canvas) image() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	for i, p := range c.px {
		b := func(v float64) uint8 { return uint8(clamp(v, 0, 1)*255 + 0.5) }
		img.SetRGBA(i%c.w, i/c.w, color.RGBA{b(p.r), b(p.g), b(p.b), 255})
	}
	return img
}

// hash gives a repeatable value from 0 to 1 for a grid point.
func hash(x, y, seed int) float64 {
	h := uint32(x)*374761393 + uint32(y)*668265263 + uint32(seed)*2246822519
	h = (h ^ h>>13) * 1274126177
	h ^= h >> 16
	return float64(h) / math.MaxUint32
}

func noise(x, y float64, seed int) float64 {
	fx, fy := math.Floor(x), math.Floor(y)
	ix, iy := int(fx), int(fy)
	u, v := smooth(0, 1, x-fx), smooth(0, 1, y-fy)
	a := hash(ix, iy, seed)*(1-u) + hash(ix+1, iy, seed)*u
	b := hash(ix, iy+1, seed)*(1-u) + hash(ix+1, iy+1, seed)*u
	return a*(1-v) + b*v
}

// fbm layers noise at finer and finer scales.
func fbm(x, y float64, octaves, seed int) float64 {
	sum, amp, norm := 0.0, 0.5, 0.0
	for i := 0; i < octaves; i++ {
		sum += amp * noise(x, y, seed+i)
		norm += amp
		x, y, amp = x*2.03+17.1, y*2.03+9.7, amp/2
	}
	return sum / norm
}

type pt struct{ x, y float64 }

// line draws a tapered stroke.
func (c *canvas) line(a, b pt, wa, wb float64, col rgb, alpha float64) {
	r := math.Max(wa, wb) + 1
	dx, dy := b.x-a.x, b.y-a.y
	l2 := dx*dx + dy*dy
	c.each(math.Min(a.x, b.x)-r, math.Min(a.y, b.y)-r, math.Max(a.x, b.x)+r, math.Max(a.y, b.y)+r, func(x, y int) {
		px, py := float64(x)-a.x, float64(y)-a.y
		t := 0.0
		if l2 > 0 {
			t = clamp((px*dx+py*dy)/l2, 0, 1)
		}
		w := wa + (wb-wa)*t
		// Strokes thinner than a pixel fade instead of breaking up.
		cover := clamp(math.Max(w, 0.5)-math.Hypot(px-dx*t, py-dy*t)+0.5, 0, 1) * math.Min(1, w*2)
		c.blend(x, y, col, cover*alpha)
	})
}

// edge returns the signed distance to a polygon (positive inside) and the
// outward direction of the nearest side.
func edge(poly []pt, p pt) (d float64, n pt) {
	best, inside := math.Inf(1), false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[j], poly[i]
		dx, dy := b.x-a.x, b.y-a.y
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = clamp(((p.x-a.x)*dx+(p.y-a.y)*dy)/l, 0, 1)
		}
		ex, ey := a.x+dx*t-p.x, a.y+dy*t-p.y
		if q := ex*ex + ey*ey; q < best {
			best, n = q, pt{ex, ey}
		}
		if (a.y > p.y) != (b.y > p.y) && p.x < a.x+(p.y-a.y)*dx/dy {
			inside = !inside
		}
	}
	d = math.Sqrt(best)
	if d > 0 {
		n = pt{n.x / d, n.y / d}
	}
	if !inside {
		return -d, pt{-n.x, -n.y}
	}
	return d, n
}
