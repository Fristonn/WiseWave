package windows

import "github.com/egoist/mygo/ui"

const islandSurfaceWidth = 448

type islandGeometry struct {
	X, W, H, Radius, Shoulder float32
}

func newIslandGeometry(viewport, phase float32) islandGeometry {
	shoulder := min(16*max(0, phase), viewport/8)
	width := min(200+200*phase, max(1, viewport-2*shoulder))
	return islandGeometry{X: (viewport - width) / 2, W: width, H: 42 + 158*phase, Radius: min(21+7*phase, width/2), Shoulder: shoulder}
}

func (geometry islandGeometry) outline() []ui.Point {
	x, right, height, radius, shoulder := geometry.X, geometry.X+geometry.W, geometry.H, geometry.Radius, geometry.Shoulder
	points := make([]ui.Point, 2, 54)
	points[0], points[1] = ui.Point{X: x - shoulder}, ui.Point{X: right + shoulder}
	curve := func(a, b, c, d ui.Point) {
		for index := 1; index <= 12; index++ {
			t := float32(index) / 12
			u := 1 - t
			points = append(points, ui.Point{X: u*u*u*a.X + 3*u*u*t*b.X + 3*u*t*t*c.X + t*t*t*d.X, Y: u*u*u*a.Y + 3*u*u*t*b.Y + 3*u*t*t*c.Y + t*t*t*d.Y})
		}
	}
	curve(ui.Point{X: right + shoulder}, ui.Point{X: right + shoulder*.45}, ui.Point{X: right, Y: shoulder * .45}, ui.Point{X: right, Y: shoulder})
	points = append(points, ui.Point{X: right, Y: height - radius})
	curve(ui.Point{X: right, Y: height - radius}, ui.Point{X: right, Y: height - radius*.448}, ui.Point{X: right - radius*.448, Y: height}, ui.Point{X: right - radius, Y: height})
	points = append(points, ui.Point{X: x + radius, Y: height})
	curve(ui.Point{X: x + radius, Y: height}, ui.Point{X: x + radius*.448, Y: height}, ui.Point{X: x, Y: height - radius*.448}, ui.Point{X: x, Y: height - radius})
	points = append(points, ui.Point{X: x, Y: shoulder})
	curve(ui.Point{X: x, Y: shoulder}, ui.Point{X: x, Y: shoulder * .45}, ui.Point{X: x - shoulder*.45}, ui.Point{X: x - shoulder})
	return points
}

func (geometry islandGeometry) contains(x, y float32) bool {
	points := geometry.outline()
	inside := false
	previous := points[len(points)-1]
	for _, point := range points {
		if (point.Y > y) != (previous.Y > y) && x < (previous.X-point.X)*(y-point.Y)/(previous.Y-point.Y)+point.X {
			inside = !inside
		}
		previous = point
	}
	return inside
}

func (geometry islandGeometry) path() *ui.Path {
	x, right, height, radius, shoulder := geometry.X, geometry.X+geometry.W, geometry.H, geometry.Radius, geometry.Shoulder
	return new(ui.Path).MoveTo(x-shoulder, 0).LineTo(right+shoulder, 0).
		CubeTo(right+shoulder*.45, 0, right, shoulder*.45, right, shoulder).
		LineTo(right, height-radius).
		CubeTo(right, height-radius*.448, right-radius*.448, height, right-radius, height).
		LineTo(x+radius, height).
		CubeTo(x+radius*.448, height, x, height-radius*.448, x, height-radius).
		LineTo(x, shoulder).
		CubeTo(x, shoulder*.45, x-shoulder*.45, 0, x-shoulder, 0).Close()
}

func islandMix(start, end, phase float32) float32 { return start + (end-start)*phase }
