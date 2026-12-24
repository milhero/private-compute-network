package icons

import (
	"image"
	"math"
	"slices"
	"strconv"
)

// lines is how many scan lines a pixel is split into; along a line the coverage is exact.
const lines = 16

// steps is how many straight lines stand for a curve, fine enough for the largest icon.
const steps = 32

// The shadow of a layer that stands above the others.
const (
	shade        = "#030b22"
	shadeOpacity = 0.5
)

// Render draws a drawing into a square of pixels. inset leaves that share of the edge free on each side.
func (d Drawing) Render(pixels int, inset float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, pixels, pixels))
	edge := float64(pixels)
	scale, move := edge*(1-2*inset)/grid, edge*inset
	for _, l := range d {
		cover := make([]float64, pixels*pixels)
		for _, p := range l.Paths {
			p.move(func(q Point) Point { return Point{q.X*scale + move, q.Y*scale + move} }).cover(cover, pixels)
		}
		for i := range cover {
			cover[i] = min(1, cover[i])
		}
		if l.Erase {
			for i, a := range cover {
				img.Pix[i*4+3] = uint8(math.Round(float64(img.Pix[i*4+3]) * (1 - a)))
			}
			continue
		}
		if l.Shadow > 0 {
			paint(img, cast(cover, pixels, l.Shadow*scale), solid(shade, shadeOpacity).colors(nil))
		}
		paint(img, cover, l.Fill.colors(func(x, y float64) Point { return Point{(x - move) / scale, (y - move) / scale} }))
	}
	return img
}

// cast is the soft shadow of what is covered, drop pixels below it. Too small to blur, it is left out.
func cast(cover []float64, n int, drop float64) []float64 {
	down, spread := int(math.Round(drop)), int(math.Round((math.Sqrt(4*drop*drop+1)-1)/2))
	out := make([]float64, len(cover))
	if spread < 1 {
		return out
	}
	copy(out[down*n:], cover)
	return soften(out, n, spread)
}

// soften blurs in both directions; three box blurs are close to a Gaussian one.
func soften(alpha []float64, n, radius int) []float64 {
	for range 3 {
		alpha = blur(blur(alpha, n, radius, 1, n), n, radius, n, 1)
	}
	return alpha
}

// colors returns the color and opacity at a pixel; grid turns a place in the picture into one on the grid.
func (f Fill) colors(onGrid func(x, y float64) Point) func(x, y int) ([3]float64, float64) {
	type stop struct {
		at, opacity float64
		color       [3]float64
	}
	stops := make([]stop, len(f.Stops))
	for i, s := range f.Stops {
		stops[i] = stop{s.At, s.Opacity, parse(s.Color)}
	}
	first, last := stops[0], stops[len(stops)-1]
	if len(stops) == 1 {
		return func(int, int) ([3]float64, float64) { return first.color, first.opacity }
	}
	dx, dy := f.To.X-f.From.X, f.To.Y-f.From.Y
	return func(x, y int) ([3]float64, float64) {
		p := onGrid(float64(x)+0.5, float64(y)+0.5)
		t := ((p.X-f.From.X)*dx + (p.Y-f.From.Y)*dy) / (dx*dx + dy*dy)
		switch {
		case t <= first.at:
			return first.color, first.opacity
		case t >= last.at:
			return last.color, last.opacity
		}
		i := 1
		for stops[i].at < t {
			i++
		}
		a, b := stops[i-1], stops[i]
		share := (t - a.at) / (b.at - a.at)
		var c [3]float64
		for j := range c {
			c[j] = a.color[j] + share*(b.color[j]-a.color[j])
		}
		return c, a.opacity + share*(b.opacity-a.opacity)
	}
}

// corners are the points of the outline once its curves are straight lines.
func (p Path) corners() []Point {
	var out []Point
	for i := 0; i+3 < len(p); i += 3 {
		a, b, c, d := p[i], p[i+1], p[i+2], p[i+3]
		if a == b && c == d {
			out = append(out, a)
			continue
		}
		for j := range steps {
			t := float64(j) / steps
			u := 1 - t
			w := [4]float64{u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t}
			out = append(out, Point{w[0]*a.X + w[1]*b.X + w[2]*c.X + w[3]*d.X, w[0]*a.Y + w[1]*b.Y + w[2]*c.Y + w[3]*d.Y})
		}
	}
	return out
}

// cover adds the share of each pixel that the path covers.
func (p Path) cover(out []float64, pixels int) {
	corners := p.corners()
	for row := range pixels * lines {
		y := (float64(row) + 0.5) / lines
		var xs []float64
		for i, a := range corners {
			b := corners[(i+1)%len(corners)]
			if (a.Y <= y) != (b.Y <= y) {
				xs = append(xs, a.X+(y-a.Y)/(b.Y-a.Y)*(b.X-a.X))
			}
		}
		slices.Sort(xs)
		for i := 0; i+1 < len(xs); i += 2 {
			from, to := max(0, xs[i]), min(float64(pixels), xs[i+1])
			for x := int(from); x < pixels && float64(x) < to; x++ {
				share := min(to, float64(x+1)) - max(from, float64(x))
				out[row/lines*pixels+x] += share / lines
			}
		}
	}
}

func paint(img *image.NRGBA, cover []float64, color func(x, y int) ([3]float64, float64)) {
	n := img.Rect.Dx()
	for i, a := range cover {
		if a < 1.0/512 {
			continue
		}
		c, opacity := color(i%n, i/n)
		a *= opacity
		p := img.Pix[i*4 : i*4+4]
		under := float64(p[3]) / 255
		sum := a + under*(1-a)
		if sum == 0 {
			continue
		}
		for j, v := range c {
			p[j] = uint8(math.Round((v*a + float64(p[j])*under*(1-a)) / sum))
		}
		p[3] = uint8(math.Round(sum * 255))
	}
}

func parse(hex string) [3]float64 {
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		panic("icons: " + hex + " is not #rrggbb") // tokens checks every color
	}
	return [3]float64{float64(v >> 16), float64(v >> 8 & 255), float64(v & 255)}
}

// shadow returns the image on a soft shadow below it, as icons in the Dock have it.
func shadow(img *image.NRGBA) *image.NRGBA {
	n := img.Rect.Dx()
	radius, drop := max(1, int(float64(n)*0.01)), int(math.Round(float64(n)*0.01))
	alpha := make([]float64, n*n)
	for y := range n - drop {
		for x := range n {
			alpha[(y+drop)*n+x] = float64(img.Pix[(y*n+x)*4+3]) / 255 * 0.3
		}
	}
	out := image.NewNRGBA(img.Rect)
	paint(out, soften(alpha, n, radius), solid("#000000", 1).colors(nil))
	for i := 0; i < len(img.Pix); i += 4 {
		a, under := float64(img.Pix[i+3])/255, float64(out.Pix[i+3])/255
		if sum := a + under*(1-a); sum > 0 {
			for j := range 3 {
				out.Pix[i+j] = uint8(math.Round(float64(img.Pix[i+j]) * a / sum))
			}
			out.Pix[i+3] = uint8(math.Round(sum * 255))
		}
	}
	return out
}

// blur averages each value with its neighbors along one direction: step apart, in lines that start next apart.
func blur(in []float64, n, radius, step, next int) []float64 {
	out := make([]float64, len(in))
	for line := range n {
		at := func(i int) float64 {
			if i < 0 || i >= n {
				return 0
			}
			return in[line*next+i*step]
		}
		var sum float64
		for i := range radius {
			sum += at(i)
		}
		for i := range n {
			sum += at(i+radius) - at(i-radius-1)
			out[line*next+i*step] = max(0, sum/float64(2*radius+1))
		}
	}
	return out
}
