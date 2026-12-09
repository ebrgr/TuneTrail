package card

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/vector"
)

// path is a thin float wrapper over the anti-aliased rasterizer, in canvas pixels
// relative to the origin given to fill.
type path struct{ r *vector.Rasterizer }

func (p path) move(x, y float64) { p.r.MoveTo(float32(x), float32(y)) }
func (p path) line(x, y float64) { p.r.LineTo(float32(x), float32(y)) }
func (p path) cube(ax, ay, bx, by, x, y float64) {
	p.r.CubeTo(float32(ax), float32(ay), float32(bx), float32(by), float32(x), float32(y))
}

// kappa places Bezier control points for a quarter circle.
const kappa = 0.5522847498307936

// roundRect adds a rounded rectangle.
func (p path) roundRect(x, y, w, h, r float64) {
	k := r * (1 - kappa)
	p.move(x+r, y)
	p.line(x+w-r, y)
	p.cube(x+w-k, y, x+w, y+k, x+w, y+r)
	p.line(x+w, y+h-r)
	p.cube(x+w, y+h-k, x+w-k, y+h, x+w-r, y+h)
	p.line(x+r, y+h)
	p.cube(x+k, y+h, x, y+h-k, x, y+h-r)
	p.line(x, y+r)
	p.cube(x, y+k, x+k, y, x+r, y)
	p.r.ClosePath()
}

// arc continues the current path along a circle, in radians clockwise from 12 o'clock.
func (p path) arc(cx, cy, radius, from, to float64) {
	steps := int(math.Ceil(math.Abs(to-from) / (math.Pi / 32)))
	for i := 1; i <= steps; i++ {
		a := from + (to-from)*float64(i)/float64(steps)
		p.line(cx+radius*math.Sin(a), cy-radius*math.Cos(a))
	}
}

// fill rasterizes the shapes built by build inside a w x h box at (x, y).
func fill(dst *image.RGBA, x, y, w, h int, c color.Color, build func(path)) {
	r := vector.NewRasterizer(w, h)
	build(path{r})
	r.Draw(dst, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{})
}

// note draws the two-note glyph of the brand badge and of missing covers, in a size x size box.
func note(dst *image.RGBA, x, y, size int, c color.Color) {
	u := float64(size) / 24
	fill(dst, x, y, size, size, c, func(p path) {
		// Stems and beam of the beamed pair.
		p.move(8*u, 5*u)
		p.line(22*u, 2.6*u)
		p.line(22*u, 16*u)
		p.line(20*u, 16*u)
		p.line(20*u, 6.4*u)
		p.line(10*u, 8.1*u)
		p.line(10*u, 18*u)
		p.line(8*u, 18*u)
		p.r.ClosePath()
		for _, head := range [][2]float64{{6.4, 18.2}, {18.4, 16.2}} {
			cx, cy, radius := head[0]*u, head[1]*u, 3.6*u
			p.move(cx, cy-radius)
			p.arc(cx, cy, radius, 0, 2*math.Pi)
			p.r.ClosePath()
		}
	})
}

// clock draws the partial clock of a period that has not ended (ISSUE-284): a ring with
// one quarter filled, as a shape so that no font needs the glyph.
func clock(dst *image.RGBA, x, y, size int, c color.Color) {
	center := float64(size) / 2
	outer, inner := center*0.96, center*0.76
	fill(dst, x, y, size, size, c, func(p path) {
		p.move(center, center-outer)
		p.arc(center, center, outer, 0, 2*math.Pi)
		p.r.ClosePath()
		// The inner circle runs backwards, which cuts the hole out of the ring.
		p.move(center, center-inner)
		p.arc(center, center, inner, 2*math.Pi, 0)
		p.r.ClosePath()
	})
	fill(dst, x, y, size, size, c, func(p path) {
		p.move(center, center)
		p.line(center, center-outer)
		p.arc(center, center, outer, 0, math.Pi/2)
		p.r.ClosePath()
	})
}
