package windows

import "github.com/egoist/mygo/ui"

func islandIcon(p *ui.Painter, name string, rect ui.Rect, color ui.Color) {
	x := func(value float32) float32 { return rect.X + value*rect.W/24 }
	y := func(value float32) float32 { return rect.Y + value*rect.H/24 }
	stroke := func(points ...float32) {
		path := new(ui.Path).MoveTo(x(points[0]), y(points[1]))
		for index := 2; index < len(points); index += 2 {
			path.LineTo(x(points[index]), y(points[index+1]))
		}
		p.StrokePath(path, rect.W/12, color)
	}
	triangle := func(left, top, right, bottom float32, reverse bool) {
		path := new(ui.Path)
		if reverse {
			path.MoveTo(x(right), y(top)).LineTo(x(left), y((top+bottom)/2)).LineTo(x(right), y(bottom))
		} else {
			path.MoveTo(x(left), y(top)).LineTo(x(right), y((top+bottom)/2)).LineTo(x(left), y(bottom))
		}
		path.Close()
		p.FillPath(path, color)
		p.StrokePath(path, rect.W/24, color)
	}
	switch name {
	case "play":
		triangle(7, 3, 22, 21, false)
	case "pause":
		p.Fill(ui.Rect{X: x(5), Y: y(3), W: rect.W * 5 / 24, H: rect.H * 18 / 24}, color, rect.W/24)
		p.Fill(ui.Rect{X: x(14), Y: y(3), W: rect.W * 5 / 24, H: rect.H * 18 / 24}, color, rect.W/24)
	case "previous":
		triangle(2, 5, 12, 19, true)
		triangle(12, 5, 22, 19, true)
	case "next":
		triangle(2, 5, 12, 19, false)
		triangle(12, 5, 22, 19, false)
	case "repeat", "repeat-one":
		path := new(ui.Path).MoveTo(x(3), y(11)).LineTo(x(3), y(8)).CubeTo(x(3), y(6), x(4), y(5), x(6), y(5)).LineTo(x(21), y(5))
		p.StrokePath(path, rect.W/12, color)
		stroke(17, 1, 21, 5, 17, 9)
		path = new(ui.Path).MoveTo(x(21), y(13)).LineTo(x(21), y(16)).CubeTo(x(21), y(18), x(20), y(19), x(18), y(19)).LineTo(x(3), y(19))
		p.StrokePath(path, rect.W/12, color)
		stroke(7, 15, 3, 19, 7, 23)
		if name == "repeat-one" {
			stroke(10, 11, 12, 9, 12, 15)
		}
	case "like", "liked":
		path := new(ui.Path).MoveTo(x(12), y(21)).CubeTo(x(8), y(18), x(2), y(13), x(2), y(8)).CubeTo(x(2), y(2), x(9), y(1), x(12), y(6)).CubeTo(x(15), y(1), x(22), y(2), x(22), y(8)).CubeTo(x(22), y(13), x(16), y(18), x(12), y(21)).Close()
		if name == "liked" {
			p.FillPath(path, color)
		} else {
			p.StrokePath(path, rect.W/12, color)
		}
	case "music":
		stroke(9, 17, 9, 5, 20, 3, 20, 15)
		p.Fill(ui.Rect{X: x(3), Y: y(15), W: rect.W / 4, H: rect.H / 5}, color, rect.W/10)
		p.Fill(ui.Rect{X: x(14), Y: y(13), W: rect.W / 4, H: rect.H / 5}, color, rect.W/10)
	}
}
