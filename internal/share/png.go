// Package share draws the cemetery and, if asked, uploads the picture.
package share

import (
	"errors"
	"fmt"
	"hash/fnv"
	"image/png"
	"math"
	"math/rand"
	"os"
	"strings"
)

// Stone is what one tombstone says.
type Stone struct{ Name, Dates, Words, Cause, Stack string }

const (
	width, height = 1920, 1200
	horizon       = 640.0
	maxFront      = 5  // full inscriptions
	maxBack       = 8  // name and dates
	maxFar        = 40 // outlines on the hill
)

var (
	moonAt = pt{1500, 235}
	bone   = rgb{0.84, 0.82, 0.76}
	black  = rgb{0.018, 0.022, 0.030}
)

// look is the light and weather of a picture.
type look struct {
	moon, glow       rgb
	skyTop, skyLow   rgb
	cloud, cloudLit  rgb
	fog              rgb
	grassFar, grassy rgb // the ground far away and close by
	sheen            rgb
	stone            rgb
	thick            float64 // how much fog
	snow             bool
}

var night = look{
	moon: rgb{0.86, 0.89, 0.92}, glow: rgb{0.62, 0.68, 0.74},
	skyTop: rgb{0.022, 0.030, 0.048}, skyLow: rgb{0.185, 0.220, 0.270},
	cloud: rgb{0.10, 0.12, 0.15}, cloudLit: rgb{0.50, 0.55, 0.60},
	fog:      rgb{0.30, 0.345, 0.40},
	grassFar: rgb{0.105, 0.125, 0.130}, grassy: rgb{0.030, 0.037, 0.040},
	sheen: rgb{0.42, 0.47, 0.50}, stone: rgb{0.610, 0.635, 0.650}, thick: 1,
}

// Styles lists the pictures PNG can draw. The first is the usual one.
var Styles = []string{"night", "fog", "snow", "blood-moon"}

func lookOf(style string) (look, error) {
	l := night
	switch style {
	case "", "night":
	case "fog":
		l.thick = 2.6
		l.fog = rgb{0.40, 0.44, 0.47}
		l.skyLow = rgb{0.270, 0.300, 0.335}
	case "snow":
		l.snow = true
		l.skyTop, l.skyLow = rgb{0.035, 0.050, 0.085}, rgb{0.250, 0.300, 0.380}
		l.fog = rgb{0.42, 0.48, 0.56}
		l.grassFar, l.grassy = rgb{0.50, 0.56, 0.64}, rgb{0.30, 0.35, 0.43}
		l.sheen = rgb{0.86, 0.90, 0.95}
	case "blood-moon":
		l.moon, l.glow = rgb{0.80, 0.22, 0.13}, rgb{0.55, 0.13, 0.09}
		l.skyTop, l.skyLow = rgb{0.032, 0.016, 0.022}, rgb{0.230, 0.090, 0.085}
		l.cloud, l.cloudLit = rgb{0.10, 0.050, 0.055}, rgb{0.46, 0.15, 0.11}
		l.fog = rgb{0.33, 0.165, 0.155}
		l.grassFar, l.grassy = rgb{0.125, 0.085, 0.080}, rgb{0.038, 0.027, 0.028}
		l.sheen, l.stone = rgb{0.50, 0.20, 0.16}, rgb{0.600, 0.520, 0.500}
	default:
		return l, fmt.Errorf("there is no %q style; try one of: %s", style, strings.Join(Styles, ", "))
	}
	return l, nil
}

func drawSky(c *canvas) {
	c.each(0, 0, width, height, func(x, y int) {
		fx, fy := float64(x), float64(y)
		base := c.skyTop.mix(c.skyLow, math.Pow(clamp(fy/horizon, 0, 1), 1.7))
		d := math.Hypot(fx-moonAt.x, fy-moonAt.y)
		cloud := smooth(0.46, 0.80, fbm(fx/420, fy/120, 6, 11))
		col := base
		if s := hash(x, y, 5); s > 0.99975 && fy < 460 {
			col = col.mix(c.moon, (s-0.99975)*4000*0.6*(1-cloud))
		}
		glow := 0.55*math.Exp(-d/95) + 0.26*math.Exp(-d/420)
		col = col.mix(c.glow, glow)
		if d < 64 {
			face := 0.80 + 0.30*(fbm(fx/26, fy/26, 5, 40)-0.35)
			limb := 1 - 0.22*math.Pow(d/64, 4)
			col = col.mix(c.moon.mul(face*limb*1.08), clamp(64-d, 0, 1))
		}
		lit := c.cloud.mix(c.cloudLit, 0.85*math.Exp(-d/260))
		c.px[y*c.w+x] = col.mix(lit, cloud*0.62)
	})
}

func drawHills(c *canvas) {
	for i, h := range []struct{ y, amp, scale, shade float64 }{{560, 90, 420, 0.62}, {610, 60, 260, 0.36}} {
		col := black.mix(c.fog, h.shade)
		for x := 0; x < c.w; x++ {
			fx := float64(x)
			top := h.y - h.amp*(fbm(fx/h.scale, 3, 4, 70+i)-0.4)
			top -= 16 * fbm(fx/9, 8, 3, 80+i) // a ragged tree line
			for y := int(top); y < c.h; y++ {
				c.blend(x, y, col.mix(c.fog, 0.5*smooth(top, horizon+60, float64(y))), clamp(float64(y)-top+1, 0, 1))
			}
		}
	}
}

// ridge is the top of the near hill.
func ridge(x float64) float64 {
	return horizon - 34*math.Sin(x/width*math.Pi) + 14*fbm(x/160, 1, 3, 90)
}

func drawGround(c *canvas) {
	for x := 0; x < c.w; x++ {
		fx := float64(x)
		top := ridge(fx)
		for y := int(top); y < c.h; y++ {
			fy := float64(y)
			depth := math.Max(0, (fy-top)/(float64(c.h)-top))
			rough := 0.45
			if c.snow {
				rough = 1.05
			}
			n := fbm(fx/(6+50*depth), fy/(2+9*depth), 5, 100)
			col := c.grassFar.mix(c.grassy, math.Sqrt(depth)).mul(rough + (1.55-rough)*n)
			sheen := math.Exp(-math.Abs(fx-moonAt.x)/520) * math.Exp(-depth*3.2)
			c.blend(x, y, col.mix(c.sheen, 0.34*sheen*n), clamp(fy-top+1, 0, 1))
		}
	}
}

func drawFog(c *canvas, y, spread, strength float64, seed int) {
	c.each(0, y-3*spread, float64(c.w), y+3*spread, func(px, py int) {
		fx, fy := float64(px), float64(py)
		band := math.Exp(-(fy - y) * (fy - y) / (2 * spread * spread))
		c.blend(px, py, c.fog, c.thick*strength*band*smooth(0.28, 0.78, fbm(fx/330, fy/85, 5, seed)))
	})
}

// branch grows a bare tree, splitting until the twigs run out.
func branch(c *canvas, r *rand.Rand, a pt, angle, length, w float64, col rgb) {
	if w < 0.35 || length < 5 {
		return
	}
	for i := 0; i < 4; i++ { // a few kinks make it look grown, not drawn
		angle += (r.Float64() - 0.5) * 0.30
		b := pt{a.x + math.Cos(angle)*length/4, a.y + math.Sin(angle)*length/4}
		c.line(a, b, w, w*0.93, col, 1)
		a, w = b, w*0.93
		if w < 9 && r.Float64() < 0.34 {
			side := 0.5 + r.Float64()*0.6
			if r.Intn(2) == 0 {
				side = -side
			}
			branch(c, r, a, angle+side, length*0.55, w*0.45, col)
		}
	}
	spread := 0.24 + r.Float64()*0.30
	branch(c, r, a, angle-spread, length*(0.70+r.Float64()*0.16), w*0.70, col)
	branch(c, r, a, angle+spread*0.9, length*(0.66+r.Float64()*0.18), w*0.64, col)
}

func arc(cx, cy, rx, ry, from, to float64) []pt {
	var out []pt
	for i := 0; i <= 28; i++ {
		a := (from + (to-from)*float64(i)/28) * math.Pi / 180
		out = append(out, pt{cx + rx*math.Cos(a), cy - ry*math.Sin(a)})
	}
	return out
}

// outline returns one of five headstone shapes, w wide and h tall, from (0,0).
func outline(kind int, w, h float64) []pt {
	var top []pt
	switch kind {
	case 0: // round
		top = arc(w/2, w*0.40, w/2, w*0.40, 180, 0)
	case 1: // gothic point
		top = append(arc(w, w*0.62, w, w*0.72, 180, 120), arc(0, w*0.62, w, w*0.72, 60, 0)...)
	case 2: // shouldered
		top = append([]pt{{0, w * 0.27}, {w * 0.13, w * 0.27}}, arc(w/2, w*0.27, w*0.37, w*0.27, 180, 0)...)
		top = append(top, pt{w * 0.87, w * 0.27}, pt{w, w * 0.27})
	case 3: // flat, with cut corners
		top = []pt{{0, w * 0.20}, {w * 0.13, w * 0.09}, {w * 0.87, w * 0.09}, {w, w * 0.20}}
	default: // shallow curve
		top = arc(w/2, w*0.24, w/2, w*0.17, 180, 0)
	}
	return append(top, pt{w, h}, pt{0, h})
}

func seedOf(s string) int {
	h := fnv.New32a()
	h.Write([]byte(s))
	return int(h.Sum32() % 100000)
}

// drawStone stands a textured stone with its base centred on (cx, base).
// haze fades it into the distance.
func drawStone(c *canvas, cx, base, w, h float64, kind, seed int, haze float64) {
	lean := (hash(seed, 1, 3) - 0.5) * 0.030
	poly := outline(kind, w, h)
	for i, p := range poly {
		dy := p.y - h
		poly[i] = pt{cx - w/2 + p.x - dy*lean, base + dy}
	}
	thick := w * 0.075
	scale := w / 300

	// Shadow on the grass, away from the moon.
	c.each(cx-w*1.15, base-h*0.07, cx+w*0.75, base+h*0.13, func(x, y int) {
		dx, dy := (float64(x)-cx+w*0.17)/(w*0.80), (float64(y)-base-h*0.02)/(h*0.085)
		c.blend(x, y, black, 0.80*(1-haze)*smooth(1, 0.25, math.Hypot(dx, dy)))
	})
	// The side of the slab.
	for k := thick; k > 0; k -= 2 {
		c.each(cx-w/2-thick-8, base-h-10, cx+w/2+8, base, func(x, y int) {
			p := pt{float64(x) + k, float64(y) + k*0.10}
			if p.x > cx-w/2+w*0.6 { // only the left side can show
				return
			}
			d, _ := edge(poly, p)
			c.blend(x, y, rgb{0.085, 0.098, 0.115}.mul(0.55+0.8*fbm(float64(x)/14, float64(y)/30, 4, seed)).mix(c.fog, haze), clamp(d+0.5, 0, 1))
		})
	}
	bevel := math.Max(2.2, w*0.030)
	c.each(cx-w/2-10, base-h-10, cx+w/2+10, base, func(x, y int) {
		fx, fy := float64(x), float64(y)
		d, n := edge(poly, pt{fx, fy})
		if d <= -0.5 {
			return
		}
		u, v := (fx-cx)/scale, (fy-base)/scale
		grain := fbm(u/38, v/38, 6, seed)
		fine := fbm(u/3.2, v/3.2, 2, seed+50)
		streak := fbm(u/11, v/150, 4, seed+90) // rain marks
		light := 0.90 + 0.46*(grain-0.5) + 0.18*(fine-0.5) + 0.26*(streak-0.5)
		light += 0.13 * (fx - cx) / (w / 2)                               // the moon is to the right
		light *= 1 - 0.42*smooth(-h*0.20, 0, fy-base)                     // damp near the soil
		light *= 1 - 0.16*smooth(0.55, 1, (base-fy)/h)                    // the top curves away
		light += 0.62 * (n.x*0.62 - n.y*0.78) * (1 - smooth(0, bevel, d)) // bevelled edge
		if pit := noise(u/2.1, v/2.1, seed+7); pit > 0.93 {
			light *= 0.80
		}
		col := c.stone.mul(clamp(light, 0.06, 1.35))
		lichen := smooth(0.60, 0.74, fbm(u/30, v/30, 5, seed+200)) * (0.25 + 0.75*smooth(-h*0.6, 0, fy-base))
		col = col.mix(rgb{0.235, 0.265, 0.205}.mul(0.6+0.8*fine), 0.55*lichen)
		if c.snow { // it settles on whatever faces up
			rim := (5 + 9*fbm(u/14, 2, 3, seed+300)) * scale
			col = col.mix(rgb{0.84, 0.88, 0.94}, smooth(0.25, 0.75, -n.y)*smooth(rim+1.5, rim-1.5, d))
		}
		c.blend(x, y, col.mix(c.fog, haze), clamp(d+0.5, 0, 1))
	})
}

// snowfall scatters flakes, larger and softer the nearer they are.
func snowfall(c *canvas, r *rand.Rand) {
	for i := 0; i < 1500; i++ {
		x, y := r.Float64()*width, r.Float64()*height
		size := 0.8 + 3.4*math.Pow(r.Float64(), 5)
		alpha := (0.25 + 0.55*r.Float64()) / math.Sqrt(size)
		c.each(x-size-1, y-size-1, x+size+1, y+size+1, func(px, py int) {
			c.blend(px, py, rgb{0.90, 0.93, 0.97}, alpha*smooth(size+0.8, size*0.3, math.Hypot(float64(px)-x, float64(py)-y)))
		})
	}
}

func grass(c *canvas, r *rand.Rand, cx, base, spread, size float64, count int, haze float64) {
	for i := 0; i < count; i++ {
		x := cx + (r.Float64()*2-1)*spread
		y := base + r.Float64()*size*0.45
		l := size * (0.35 + 0.75*r.Float64())
		tip := pt{x + (r.Float64()-0.42)*l*0.9, y - l}
		mid := pt{x + (tip.x-x)*0.35, y - l*0.6}
		col := rgb{0.040, 0.050, 0.050}.mix(rgb{0.25, 0.29, 0.29}, math.Pow(r.Float64(), 3)).mix(c.fog, haze)
		if c.snow {
			col = col.mix(rgb{0.62, 0.67, 0.74}, 0.45*r.Float64())
		}
		w := size / 26
		c.line(pt{x, y}, mid, w, w*0.7, col, 0.95)
		c.line(mid, tip, w*0.7, 0.25, col, 0.95)
	}
}

// inscribe carves the full text into a front-row stone.
func inscribe(c *canvas, f *fonts, s Stone, cx, base, w, h float64) {
	k := w / 300
	room := w * 0.80
	type row struct {
		st    style
		text  string
		after float64
		depth float64
	}
	var rows []row
	name := style{f.caps, 36 * k, 0.4 * k}
	var lines []string
fit: // one line if it can be, then two, shrinking before cutting a name short
	for n, sizes := range [][]float64{{36, 32, 28}, {34, 28, 24, 20}} {
		for _, size := range sizes {
			name.size = size * k
			lines = name.lines(s.Name, room, n+1)
			if !strings.HasSuffix(lines[len(lines)-1], "…") {
				break fit
			}
		}
	}
	for _, l := range lines {
		rows = append(rows, row{name, l, name.size * 1.12, 0.93})
	}
	dates := style{f.text, 26 * k, 1.0 * k}
	rows = append(rows, row{dates, strings.ReplaceAll(s.Dates, " - ", " – "), 48 * k, 0.95})
	if s.Words != "" {
		words := style{f.italic, 28 * k, 0}
		quote := words.lines("“"+s.Words+"”", room, 3)
		for i, l := range quote {
			after := 30 * k
			if i == len(quote)-1 {
				after = 42 * k
			}
			rows = append(rows, row{words, l, after, 0.95})
		}
	}
	cause := style{f.text, 24 * k, 0.2 * k}
	for _, l := range cause.lines(s.Cause, room, 2) {
		rows = append(rows, row{cause, l, 28 * k, 0.93})
	}
	stack := style{f.caps, 18 * k, 1.2 * k}
	total := 0.0
	for _, r := range rows {
		total += r.after
	}
	y := base - h*0.54 - total/2 + name.size
	for i, r := range rows {
		c.carve(r.st, r.st.cut(r.text, room), cx, y, r.depth)
		if i == len(lines) { // a carved rule under the dates
			for x := cx - 34*k; x < cx+34*k; x++ {
				a := smooth(34*k, 8*k, math.Abs(x-cx))
				c.blend(int(x), int(y+17*k), black, 0.85*a)
				c.blend(int(x), int(y+17*k)+1, c.moon, 0.30*a)
			}
		}
		y += r.after
	}
	if s.Stack != "" {
		c.carve(stack, stack.cut(s.Stack, room), cx, base-h*0.145, 0.93)
	}
}

// PNG writes a picture of the graves to path, which must not exist yet. styleName is
// one of Styles, or empty.
func PNG(path string, stones []Stone, summary, styleName string) error {
	l, err := lookOf(styleName)
	if err != nil {
		return err
	}
	f, err := loadFonts()
	if err != nil {
		return err
	}
	c := newCanvas(width, height)
	c.look = l
	r := rand.New(rand.NewSource(7))
	drawSky(c)
	drawHills(c)
	branch(c, r, pt{1800, horizon + 30}, -math.Pi/2-0.05, 105, 8, black.mix(c.fog, 0.42))
	drawFog(c, 590, 40, 0.75, 21)
	drawGround(c)

	front := stones[:min(len(stones), maxFront)]
	rest := stones[len(front):]
	back := rest[:min(len(rest), maxBack)]
	far := rest[len(back):]
	drawn := far[:min(len(far), maxFar)]

	for i, s := range drawn {
		seed := seedOf(s.Name)
		x := 330 + (float64(i)+0.3+0.4*hash(seed, 2, 2))*1260/float64(len(drawn))
		drawStone(c, x, ridge(x)+7+5*hash(seed, 3, 3), 30, 42+9*hash(seed, 4, 4), seed%5, seed, 0.34)
	}
	drawFog(c, 640, 22, 0.45, 31)
	branch(c, r, pt{120, 860}, -math.Pi/2+0.10, 215, 24, black)
	grass(c, r, 120, 868, 74, 40, 110, 0)
	for i, s := range back {
		seed := seedOf(s.Name)
		pitch := 1500 / float64(len(back))
		x := 960 + (float64(i)-float64(len(back)-1)/2)*math.Min(pitch, 230)
		base := 738 + 8*hash(seed, 5, 5)
		h := 118 + 8*hash(seed, 6, 6)
		drawStone(c, x, base, 134, h, seed%5, seed, 0.20)
		name := style{f.caps, 16, 0.3}
		lines := name.lines(s.Name, 116, 2)
		for j, l := range lines {
			c.carve(name, l, x, base-h*0.60+float64(j)*18, 0.90)
		}
		years := style{f.text, 15, 0.4}
		c.carve(years, years.cut(strings.ReplaceAll(s.Dates, " - ", " – "), 122), x, base-h*0.60+float64(len(lines))*18+4, 0.88)
		grass(c, r, x, base, 84, 17, 70, 0.15)
	}
	drawFog(c, 742, 26, 0.42, 41)
	n := float64(max(1, len(front)))
	w := math.Min(330, (1700-(n-1)*46)/n)
	if len(back) > 0 {
		w = 276 // leave the row behind in view
	}
	for i, s := range front {
		seed := seedOf(s.Name)
		x := 960 + (float64(i)-(n-1)/2)*math.Min(w+46+60*(5-n)/4, 440)
		base := 1078 + 14*hash(seed, 7, 7)
		h := w*1.30 + 18*hash(seed, 8, 8)
		if len(back) == 0 {
			h += 26
		}
		drawStone(c, x, base, w, h, (seedOf(front[0].Name)+i)%5, seed, 0)
		inscribe(c, f, s, x, base, w, h)
		grass(c, r, x, base, w*0.60, 40, 260, 0)
	}
	drawFog(c, 1085, 34, 0.30, 51)
	grass(c, r, 960, height+6, 980, 60, 900, 0)

	if c.snow {
		snowfall(c, r)
	}
	c.write(style{f.caps, 92, 26}, "GRAVEYARD", 960, 178, bone, 0.96)
	c.write(style{f.italic, 36, 1.2}, "Built with ZeroFucks", 960, 236, bone, 0.80)
	if hidden := len(far) - len(drawn); hidden > 0 {
		summary = fmt.Sprintf("%s  ·  %d more beyond the hill", summary, hidden)
	}
	foot := style{f.text, 27, 2.2}
	ink, shade := bone, black
	if c.snow {
		ink, shade = black, rgb{0.62, 0.68, 0.76}
	}
	for _, o := range []float64{-2, 0, 2} {
		c.write(foot, foot.cut(summary, 1700), 960+o, 1168, shade, 0.7)
	}
	c.write(foot, foot.cut(summary, 1700), 960, 1167, ink, 0.92)

	for y := 0; y < c.h; y++ { // vignette and film grain
		for x := 0; x < c.w; x++ {
			dx, dy := float64(x)/width*2-1, float64(y)/height*2-1
			p := &c.px[y*c.w+x]
			g := (hash(x, y, 999) - 0.5) * 0.020
			v := 1 - 0.42*smooth(0.75, 1.75, dx*dx+dy*dy)
			*p = rgb{p.r*v + g, p.g*v + g, p.b*v + g}
		}
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(out, c.image()), out.Close())
}
