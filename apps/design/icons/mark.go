// Package icons draws the logo and writes every icon file of the project from it: the app icon on its
// tile, the state icons of the Windows tray and of the Mac menu bar, and the SVGs.
//
// The logo is a ring with an opening: the network, the hub in its middle, and a computer that joins it.
package icons

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// grid is the edge of the square everything is drawn on; center is its middle.
const grid = 1024

var center = Point{grid / 2, grid / 2}

type Point struct{ X, Y float64 }

// Path is a closed outline: where it starts, then three points for every cubic curve.
type Path []Point

// layout is the size of the parts, on the grid.
type layout struct {
	ring     float64 // radius of the middle of the line
	line     float64 // width of the ring
	computer float64 // radius
	hub      float64 // radius
	gap      float64 // between the computer and the ends of the ring
}

// onTile is the layout for a size in pixels. The smaller the icon, the stronger its parts.
func onTile(pixels int) layout {
	switch {
	case pixels <= 24:
		return layout{ring: 300, line: 124, computer: 124, hub: 110, gap: 42}
	case pixels <= 48:
		return layout{ring: 292, line: 106, computer: 110, hub: 106, gap: 44}
	}
	return layout{ring: 284, line: 92, computer: 96, hub: 104, gap: 46}
}

// alone is the layout without a tile: the ring reaches the edge.
var alone = layout{ring: 430, line: 164, computer: 166, hub: 146, gap: 62}

// move returns the path after f.
func (p Path) move(f func(Point) Point) Path {
	out := make(Path, len(p))
	for i, q := range p {
		out[i] = f(q)
	}
	return out
}

// at moves a path that is drawn around the center to another place.
func (p Path) at(to Point) Path {
	return p.move(func(q Point) Point { return Point{q.X + to.X - center.X, q.Y + to.Y - center.Y} })
}

// rounded is a square around the center with round corners; with radius half its edge it is a circle.
func rounded(edge, radius float64) Path {
	const k = 0.5522847498 // makes a cubic curve a quarter of a circle
	a, r := edge/2, radius
	corner := []Point{{a, r - a}, {a, r - a - k*r}, {a - r + k*r, -a}, {a - r, -a}}
	path := Path{}
	for i := range 4 {
		sin, cos := math.Sincos(-float64(i) * math.Pi / 2)
		at := func(p Point) Point { return Point{center.X + p.X*cos - p.Y*sin, center.Y + p.X*sin + p.Y*cos} }
		if i == 0 {
			path = append(path, at(corner[0]))
		} else {
			from, to := path[len(path)-1], at(corner[0]) // a straight side
			path = append(path, from, to, to)
		}
		path = append(path, at(corner[1]), at(corner[2]), at(corner[3]))
	}
	return append(path, path[len(path)-1], path[0], path[0])
}

func circle(radius float64) Path { return rounded(2*radius, radius) }

// box is a rectangle.
func box(x, y, width, height float64) Path {
	a, b, c, d := Point{x, y}, Point{x + width, y}, Point{x + width, y + height}, Point{x, y + height}
	return Path{a, a, b, b, b, c, c, c, d, d, d, a, a}
}

// Stop is a color, #rrggbb, at a place between 0 and 1 of a gradient.
type Stop struct {
	At      float64
	Color   string
	Opacity float64
}

// Fill is one color, or a gradient from one point to another.
type Fill struct {
	From, To Point
	Stops    []Stop
}

func solid(color string, opacity float64) Fill { return Fill{Stops: []Stop{{0, color, opacity}}} }

// Layer is paths in one fill. Shadow is how far it stands above the layers below it, on the grid; Erase cuts
// the paths out of what is below instead.
type Layer struct {
	Fill   Fill
	Paths  []Path
	Shadow float64
	Erase  bool
}

// Drawing is an icon, painted from the first layer to the last.
type Drawing []Layer

// place is the center of the computer, on the ring at the upper right.
func (l layout) place() Point { return on(l.ring, -math.Pi/4) }

// on is the point on a circle around the center, at an angle clockwise from the right.
func on(radius, angle float64) Point {
	sin, cos := math.Sincos(angle)
	return Point{center.X + radius*cos, center.Y + radius*sin}
}

// arc continues a path around a point, from one angle to another.
func (p Path) arc(around Point, radius, from, to float64) Path {
	const parts = 8
	step := (to - from) / parts
	k := 4.0 / 3 * math.Tan(step/4) * radius
	for i := range parts {
		s0, c0 := math.Sincos(from + float64(i)*step)
		s1, c1 := math.Sincos(from + float64(i+1)*step)
		a := Point{around.X + radius*c0, around.Y + radius*s0}
		b := Point{around.X + radius*c1, around.Y + radius*s1}
		if len(p) == 0 {
			p = Path{a}
		}
		p = append(p, Point{a.X - k*s0, a.Y + k*c0}, Point{b.X + k*s1, b.Y - k*c1}, b)
	}
	return p
}

// open is the ring with round ends on both sides of the computer.
func (l layout) open() Path {
	half := l.line / 2
	away := 2 * math.Asin((l.computer+l.gap+half)/(2*l.ring))
	from, to := -math.Pi/4+away, 2*math.Pi-math.Pi/4-away
	return Path{}.arc(center, l.ring+half, from, to).
		arc(on(l.ring, to), half, to, to+math.Pi).
		arc(center, l.ring-half, to, from).
		arc(on(l.ring, from), half, from+math.Pi, from+2*math.Pi)
}

// App is the app icon for a size in pixels: the ring on its tile, lit from above.
func App(pixels int) Drawing {
	const radius = 232
	l := onTile(pixels)
	white := Fill{Point{300, 200}, Point{724, 824}, []Stop{{0, "#ffffff", 1}, {1, "#d3e2ff", 1}}}
	d := Drawing{
		{Paths: []Path{rounded(grid, radius)}, Fill: Fill{Point{330, 0}, Point{694, grid},
			[]Stop{{0, "#0a0f26", 1}, {0.45, "#15265c", 1}, {0.85, "#2a5cc6", 1}, {1, "#418fe2", 1}}}},
		{Paths: []Path{l.open(), circle(l.computer).at(l.place()), circle(l.hub)}, Fill: white, Shadow: 14},
	}
	if pixels < 64 {
		return d
	}
	// Light along the edge, strongest at the top.
	const line = 8
	edge := append(rounded(grid, radius), rounded(grid-2*line, radius-line)...)
	return append(d, Layer{Paths: []Path{edge}, Fill: Fill{Point{0, 0}, Point{0, grid},
		[]Stop{{0, "#ffffff", 0.26}, {1, "#ffffff", 0.04}}}})
}

// State is what a tray or menu bar icon tells.
type State int

const (
	Idle State = iota
	Computing
	Paused
	Problem
)

// Status is the ring alone, without a tile. For paused and problem a sign takes the place of the hub. lit is the
// color of the hub and the computer. hollow draws the computer as an outline, for a menu bar that knows no colors.
func Status(pixels int, ink, lit, sign string, state State, hollow bool) Drawing {
	px := grid / float64(pixels)
	l := alone
	computer := lit
	if state == Problem {
		computer = sign
	}
	d := Drawing{
		{Paths: []Path{l.open()}, Fill: solid(ink, 1)},
		{Paths: []Path{circle(l.computer).at(l.place())}, Fill: solid(computer, 1)},
	}
	if hollow {
		d = append(d, Layer{Paths: []Path{circle(l.computer - 1.1*px).at(l.place())}, Erase: true})
	}
	return append(d, l.middle(px, lit, sign, state))
}

// middle is the hub, or the sign in its place. A sign begins and ends between two pixels, so that it is sharp.
func (l layout) middle(px float64, lit, sign string, state State) Layer {
	half := func(size float64) float64 { return max(1, math.Round(size/2/px)) * px }
	switch state {
	case Paused:
		bar, gap, high := max(1, math.Round(0.26*l.ring/px))*px, half(0.24*l.ring), half(0.78*l.ring)
		return Layer{Fill: solid(sign, 1), Paths: []Path{
			box(center.X-gap-bar, center.Y-high, bar, 2*high),
			box(center.X+gap, center.Y-high, bar, 2*high),
		}}
	case Problem:
		wide, high := half(0.26*l.ring), half(0.9*l.ring)
		return Layer{Fill: solid(sign, 1), Paths: []Path{
			box(center.X-wide, center.Y-high, 2*wide, 2*high-3*wide),
			box(center.X-wide, center.Y+high-2*wide, 2*wide, 2*wide),
		}}
	}
	return Layer{Fill: solid(lit, 1), Paths: []Path{circle(l.hub)}}
}

// SVG writes a drawing without erasing layers.
func (d Drawing) SVG() []byte {
	var defs, body strings.Builder
	n := func(f float64) string { return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64) }
	share := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	for i, l := range d {
		fmt.Fprintf(&defs, "<linearGradient id=\"f%d\" gradientUnits=\"userSpaceOnUse\" x1=\"%s\" y1=\"%s\" x2=\"%s\" y2=\"%s\">",
			i, n(l.Fill.From.X), n(l.Fill.From.Y), n(l.Fill.To.X), n(l.Fill.To.Y))
		for _, s := range l.Fill.Stops {
			fmt.Fprintf(&defs, "<stop offset=\"%s\" stop-color=\"%s\"", share(s.At), s.Color)
			if s.Opacity < 1 {
				fmt.Fprintf(&defs, " stop-opacity=\"%s\"", share(s.Opacity))
			}
			defs.WriteString("/>")
		}
		defs.WriteString("</linearGradient>\n")
		fmt.Fprintf(&body, "<path fill=\"url(#f%d)\" fill-rule=\"evenodd\"", i)
		if l.Shadow > 0 {
			body.WriteString(" filter=\"url(#shadow)\"")
		}
		body.WriteString(" d=\"")
		for _, p := range l.Paths {
			body.WriteString("M" + n(p[0].X) + " " + n(p[0].Y))
			for j := 1; j+2 < len(p); j += 3 {
				body.WriteString("C")
				for k, q := range p[j : j+3] {
					body.WriteString(map[bool]string{true: "", false: " "}[k == 0] + n(q.X) + " " + n(q.Y))
				}
			}
			body.WriteString("Z")
		}
		body.WriteString("\"/>\n")
	}
	return fmt.Appendf(nil, "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 %[1]d %[1]d\">\n<defs>\n%[2]s"+
		"<filter id=\"shadow\" x=\"-20%%\" y=\"-20%%\" width=\"140%%\" height=\"150%%\"><feDropShadow dx=\"0\" dy=\"14\" stdDeviation=\"16\" flood-color=\"%[3]s\" flood-opacity=\"%[4]v\"/></filter>\n"+
		"</defs>\n%[5]s</svg>\n", grid, defs.String(), shade, shadeOpacity, body.String())
}
