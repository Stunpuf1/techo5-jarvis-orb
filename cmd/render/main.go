// Command render draws the JARVIS galaxy-web orb frames the add-on puts on the Echo.
//
// The sphere's points repeat every eighth of a turn about its spin axis, so eight frames spanning
// 45 degrees loop without a seam. Each activity has its own eight frames:
//
//	idle       dim blue web
//	listening  the web lit up
//	thinking   ember pulses running along the branches
//	speaking   the whole web pulsing blue
//	looking    green, a scan line sweeping down the web (the camera is taking a picture)
//
// Frames are transparent PNGs, Size×Size, so they sit on the device's own background.
// Run from echo-orb: go run ./cmd/render (writes frames/*.png).
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
)

const (
	Size   = 224 // 224*224*4 bytes decoded; 40 frames fit TECHO5's 8 MB image budget
	Frames = 8
	Wedges = 8
)

var States = []string{"idle", "listening", "thinking", "speaking", "looking"}

type point struct{ x, y, z, phase float64 }
type edge struct {
	i, j  int
	phase float64
}

func sphere() ([]point, []edge) {
	rng := rand.New(rand.NewSource(47294))
	const per = 40
	var base []point
	for k := 0; k < per; k++ {
		y := 1 - 2*(float64(k)+.5)/per + rng.Float64()*.05 - .025
		y = math.Max(-1, math.Min(1, y))
		phi := rng.Float64() * 2 * math.Pi / Wedges
		s := .9 + rng.Float64()*.13
		base = append(base, point{phi, y, s, rng.Float64()})
	}
	var pts []point
	for w := 0; w < Wedges; w++ {
		for _, b := range base {
			phi := b.x + float64(w)*2*math.Pi/Wedges
			r := math.Sqrt(1 - b.y*b.y)
			pts = append(pts, point{math.Cos(phi) * r * b.z, b.y * b.z, math.Sin(phi) * r * b.z, b.phase})
		}
	}
	var edges []edge
	for i := range pts {
		for j := i + 1; j < len(pts); j++ {
			d := math.Sqrt(sq(pts[i].x-pts[j].x) + sq(pts[i].y-pts[j].y) + sq(pts[i].z-pts[j].z))
			if d < .27 {
				// Same phase for every copy of an edge keeps the eightfold symmetry.
				edges = append(edges, edge{i, j, frac(pts[i].phase*7.3 + pts[j].phase*3.1)})
			}
		}
	}
	return pts, edges
}

func sq(v float64) float64   { return v * v }
func frac(v float64) float64 { return v - math.Floor(v) }

// canvas accumulates light, premultiplied, then is tone-mapped into a transparent PNG.
type canvas struct{ r, g, b []float64 }

func newCanvas() *canvas {
	n := Size * Size
	return &canvas{make([]float64, n), make([]float64, n), make([]float64, n)}
}

func (c *canvas) add(x, y int, col [3]float64, a float64) {
	if x < 0 || y < 0 || x >= Size || y >= Size || a <= 0 {
		return
	}
	i := y*Size + x
	c.r[i] += col[0] * a
	c.g[i] += col[1] * a
	c.b[i] += col[2] * a
}

// line draws an antialiased line (Xiaolin Wu), additively.
func (c *canvas) line(x0, y0, x1, y1 float64, col [3]float64, a float64) {
	steep := math.Abs(y1-y0) > math.Abs(x1-x0)
	if steep {
		x0, y0, x1, y1 = y0, x0, y1, x1
	}
	if x0 > x1 {
		x0, x1, y0, y1 = x1, x0, y1, y0
	}
	dx := x1 - x0
	grad := 1.0
	if dx > 0 {
		grad = (y1 - y0) / dx
	}
	y := y0
	for x := math.Round(x0); x <= math.Round(x1); x++ {
		f := frac(y)
		yi := int(math.Floor(y))
		if steep {
			c.add(yi, int(x), col, a*(1-f))
			c.add(yi+1, int(x), col, a*f)
		} else {
			c.add(int(x), yi, col, a*(1-f))
			c.add(int(x), yi+1, col, a*f)
		}
		y += grad
	}
}

func (c *canvas) dot(x, y, rad float64, col [3]float64, a float64) {
	for py := int(y - rad - 1); py <= int(y+rad+1); py++ {
		for px := int(x - rad - 1); px <= int(x+rad+1); px++ {
			d := math.Hypot(float64(px)-x, float64(py)-y)
			c.add(px, py, col, a*math.Max(0, math.Min(1, rad+.5-d)))
		}
	}
}

// blurred returns a box-blurred copy (three passes, close to Gaussian).
func (c *canvas) blurred(rad int) *canvas {
	out := &canvas{append([]float64(nil), c.r...), append([]float64(nil), c.g...), append([]float64(nil), c.b...)}
	for pass := 0; pass < 3; pass++ {
		for _, ch := range [][]float64{out.r, out.g, out.b} {
			boxH(ch, rad)
			boxV(ch, rad)
		}
	}
	return out
}

func boxH(ch []float64, rad int) {
	row := make([]float64, Size)
	for y := 0; y < Size; y++ {
		copy(row, ch[y*Size:(y+1)*Size])
		for x := 0; x < Size; x++ {
			s, n := 0.0, 0
			for k := x - rad; k <= x+rad; k++ {
				if k >= 0 && k < Size {
					s += row[k]
					n++
				}
			}
			ch[y*Size+x] = s / float64(2*rad+1)
			_ = n
		}
	}
}

func boxV(ch []float64, rad int) {
	col := make([]float64, Size)
	for x := 0; x < Size; x++ {
		for y := 0; y < Size; y++ {
			col[y] = ch[y*Size+x]
		}
		for y := 0; y < Size; y++ {
			s := 0.0
			for k := y - rad; k <= y+rad; k++ {
				if k >= 0 && k < Size {
					s += col[k]
				}
			}
			ch[y*Size+x] = s / float64(2*rad+1)
		}
	}
}

var (
	blue   = [3]float64{.41, .76, .98}
	pale   = [3]float64{.67, .9, 1}
	ember  = [3]float64{1, .54, .32}
	emberH = [3]float64{1, .65, .43}
	deep   = [3]float64{.07, .35, .59}
	seen   = [3]float64{.36, .95, .62}
)

type look struct {
	glow, line, node float64 // brightness
	ember            float64 // 0..1 ember pulses along branches
	scan             float64 // 0..1 of the way down for the looking sweep; <0 for none
}

func lookFor(state string, k int) look {
	t := 2 * math.Pi * float64(k) / Frames
	switch state {
	case "listening":
		return look{glow: 1, line: 1.35, node: 1.3, scan: -1}
	case "thinking":
		return look{glow: .7, line: .85, node: .9, ember: 1, scan: -1}
	case "looking":
		return look{glow: .45, line: .45, node: .6, scan: float64(k) / Frames}
	case "speaking":
		p := .5 + .5*math.Cos(2*t) // two pulses per loop
		return look{glow: .7 + .7*p, line: .8 + .6*p, node: .85 + .5*p, scan: -1}
	}
	return look{glow: .3, line: .38, node: .45, scan: -1}
}

func render(pts []point, edges []edge, state string, k int) *image.NRGBA {
	l := lookFor(state, k)
	angle := float64(k) / Frames * 2 * math.Pi / Wedges
	cs, sn := math.Cos(angle), math.Sin(angle)
	cx, cy, rad := Size/2.0, Size/2.0, Size*.42
	type proj struct{ x, y, depth float64 }
	pr := make([]proj, len(pts))
	for i, p := range pts {
		u, d := p.x*cs-p.z*sn, p.x*sn+p.z*cs
		v, d2 := .94*p.y-.342*d, .342*p.y+.94*d
		s := rad / (1 - d2*.13)
		pr[i] = proj{cx + u*s, cy + v*s, d2}
	}
	lines := newCanvas()
	phase := 2 * math.Pi * float64(k) / Frames
	for _, e := range edges {
		a, b := pr[e.i], pr[e.j]
		mx, my := (a.x+b.x)/2-cx, (a.y+b.y)/2-cy
		rim := math.Hypot(mx, my) / rad
		alpha := (.07 + (a.depth+b.depth+2)*.075 + rim*.16) * l.line
		col := blue
		if e.phase < .07 {
			col = ember
		}
		if l.ember > 0 {
			// Pulses travel outward along the branches: phase by distance from the centre.
			pulse := math.Pow(math.Max(0, math.Cos(rim*9-phase+e.phase*2*math.Pi)), 10)
			if e.phase < .38 && pulse > .05 {
				col = ember
				alpha += pulse * .8 * l.ember
			}
		}
		if l.scan >= 0 {
			col = seen
			// A bright band sweeping top to bottom over the sphere.
			band := (a.y+b.y)/2 - (cy - rad + 2*rad*l.scan)
			alpha += 1.1 * math.Exp(-band*band/(2*7*7))
		}
		lines.line(a.x, a.y, b.x, b.y, col, math.Min(alpha, 1))
	}
	for i, p := range pr {
		col := pale
		if l.scan >= 0 {
			col = seen
		} else if pts[i].phase < .12 || (l.ember > 0 && pts[i].phase < .3) {
			col = emberH
		}
		lines.dot(p.x, p.y, .9, col, (.3+(p.depth+1)*.3)*l.node)
	}
	glow := lines.blurred(3)
	// Core halo, as on the wallpaper.
	halo := newCanvas()
	for y := 0; y < Size; y++ {
		for x := 0; x < Size; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy) / rad
			halo.add(x, y, deep, .38*l.glow*math.Exp(-d*d*1.6)*math.Max(0, math.Min(1, (1.18-d)/.25)))
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	for i := range lines.r {
		r := lines.r[i] + glow.r[i]*1.6*l.glow + halo.r[i]
		g := lines.g[i] + glow.g[i]*1.6*l.glow + halo.g[i]
		b := lines.b[i] + glow.b[i]*1.6*l.glow + halo.b[i]
		// Light → straight colour plus alpha: the brightest channel sets coverage.
		m := math.Max(r, math.Max(g, b))
		if m <= .002 {
			continue
		}
		a := 1 - math.Exp(-m*2.2)
		s := a / m
		img.Pix[i*4] = byte(255 * math.Min(1, r*s/a))
		img.Pix[i*4+1] = byte(255 * math.Min(1, g*s/a))
		img.Pix[i*4+2] = byte(255 * math.Min(1, b*s/a))
		img.Pix[i*4+3] = byte(255 * a)
	}
	return img
}

func main() {
	out := "frames"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	pts, edges := sphere()
	for _, st := range States {
		for k := 0; k < Frames; k++ {
			img := render(pts, edges, st, k)
			path := filepath.Join(out, fmt.Sprintf("%s_%d.png", st, k))
			f, err := os.Create(path)
			if err != nil {
				panic(err)
			}
			enc := png.Encoder{CompressionLevel: png.BestCompression}
			if err := enc.Encode(f, img); err != nil {
				panic(err)
			}
			f.Close()
		}
	}
	fmt.Printf("%d points, %d edges, %d frames in %s\n", len(pts), len(edges), len(States)*Frames, out)
	_ = color.NRGBA{}
}
