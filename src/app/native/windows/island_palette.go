package windows

import (
	"image"
	"image/color"
	"math"

	"github.com/egoist/mygo/ui"
)

type islandPaletteColor struct {
	red, green, blue, weight float64
	lightness, a, b          float64
}

func islandPaletteLab(red, green, blue float64) (float64, float64, float64) {
	linear := func(value float64) float64 {
		value /= 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	r, g, b := linear(red), linear(green), linear(blue)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}

func islandPaletteDistance(first, second islandPaletteColor, lightnessWeight float64) float64 {
	l, a, b := first.lightness-second.lightness, first.a-second.a, first.b-second.b
	return lightnessWeight*l*l + a*a + b*b
}

func islandArtworkAccent(source image.Image) ui.Color {
	var histogram [512]islandPaletteColor
	bounds := source.Bounds()
	if bounds.Empty() {
		return defaultIslandAccent
	}
	stepX, stepY := max(1, (bounds.Dx()+39)/40), max(1, (bounds.Dy()+39)/40)
	total := float64(0)
	for y := bounds.Min.Y + stepY/2; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X + stepX/2; x < bounds.Max.X; x += stepX {
			pixel := color.NRGBAModel.Convert(source.At(x, y)).(color.NRGBA)
			if pixel.A < 128 {
				continue
			}
			weight := float64(pixel.A) / 255
			bucket := &histogram[int(pixel.R>>5)*64+int(pixel.G>>5)*8+int(pixel.B>>5)]
			bucket.weight += weight
			bucket.red += float64(pixel.R) * weight
			bucket.green += float64(pixel.G) * weight
			bucket.blue += float64(pixel.B) * weight
			total += weight
		}
	}
	if total == 0 {
		return defaultIslandAccent
	}
	colors := make([]islandPaletteColor, 0, 512)
	for _, bucket := range histogram {
		if bucket.weight == 0 {
			continue
		}
		bucket.red /= bucket.weight
		bucket.green /= bucket.weight
		bucket.blue /= bucket.weight
		bucket.lightness, bucket.a, bucket.b = islandPaletteLab(bucket.red, bucket.green, bucket.blue)
		colors = append(colors, bucket)
	}
	clusters := islandPaletteClusters(colors)
	var colorful, neutral islandPaletteColor
	colorfulScore := float64(0)
	for _, cluster := range clusters {
		if cluster.weight == 0 || !cluster.isAccentCandidate() {
			continue
		}
		var family islandPaletteColor
		for _, neighbor := range clusters {
			if neighbor.weight == 0 || !neighbor.isAccentCandidate() || !islandPaletteSameFamily(cluster, neighbor) {
				continue
			}
			weight := neighbor.weight
			family.weight += weight
			family.red += neighbor.red * weight
			family.green += neighbor.green * weight
			family.blue += neighbor.blue * weight
		}
		family.red /= family.weight
		family.green /= family.weight
		family.blue /= family.weight
		if cluster.hasHue() {
			score := family.weight * (1 + min(.6, cluster.chroma()*4))
			if family.weight >= total*.06 && score > colorfulScore {
				colorful, colorfulScore = family, score
			}
		} else if family.weight > neutral.weight {
			neutral = family
		}
	}
	if colorful.weight > 0 {
		return polishIslandAccent(colorful.red, colorful.green, colorful.blue, true)
	}
	if neutral.weight >= total*.02 {
		return polishIslandAccent(neutral.red, neutral.green, neutral.blue, false)
	}
	return islandBrandAccent
}

func (entry islandPaletteColor) color() ui.Color {
	return ui.RGB(uint8(math.Round(clampColor(entry.red))), uint8(math.Round(clampColor(entry.green))), uint8(math.Round(clampColor(entry.blue))))
}

func (entry islandPaletteColor) chroma() float64 {
	return math.Hypot(entry.a, entry.b)
}

func (entry islandPaletteColor) hasHue() bool {
	_, saturation, _ := rgbToHSL(entry.red, entry.green, entry.blue)
	return entry.lightness >= .18 && entry.chroma() >= .033 && saturation >= .24
}

func (entry islandPaletteColor) isAccentCandidate() bool {
	return entry.hasHue() || islandAccentLuminance(entry.color()) >= .05
}

func islandPaletteSameFamily(first, second islandPaletteColor) bool {
	firstHue, secondHue := first.hasHue(), second.hasHue()
	if firstHue != secondHue {
		return false
	}
	if !firstHue {
		return math.Abs(first.lightness-second.lightness) < .12
	}
	return first.a*second.a+first.b*second.b >= .87*first.chroma()*second.chroma()
}

func islandPaletteClusters(colors []islandPaletteColor) []islandPaletteColor {
	first := 0
	for index := range colors {
		if colors[index].weight > colors[first].weight {
			first = index
		}
	}
	clusters := make([]islandPaletteColor, 1, 8)
	clusters[0] = colors[first]
	for len(clusters) < min(8, len(colors)) {
		best, bestScore := -1, float64(0)
		for index, entry := range colors {
			distance := math.Inf(1)
			for _, cluster := range clusters {
				distance = min(distance, islandPaletteDistance(entry, cluster, 1))
			}
			score := distance * math.Sqrt(entry.weight)
			if distance > .000001 && score > bestScore {
				best, bestScore = index, score
			}
		}
		if best < 0 {
			break
		}
		clusters = append(clusters, colors[best])
	}
	for iteration := 0; iteration < 6; iteration++ {
		var totals [8]islandPaletteColor
		for _, entry := range colors {
			nearest, distance := 0, math.Inf(1)
			for index, cluster := range clusters {
				if candidate := islandPaletteDistance(entry, cluster, 1); candidate < distance {
					nearest, distance = index, candidate
				}
			}
			total := &totals[nearest]
			total.weight += entry.weight
			total.red += entry.red * entry.weight
			total.green += entry.green * entry.weight
			total.blue += entry.blue * entry.weight
			total.lightness += entry.lightness * entry.weight
			total.a += entry.a * entry.weight
			total.b += entry.b * entry.weight
		}
		movement := float64(0)
		for index := range clusters {
			next := totals[index]
			if next.weight == 0 {
				clusters[index].weight = 0
				continue
			}
			next.red /= next.weight
			next.green /= next.weight
			next.blue /= next.weight
			next.lightness /= next.weight
			next.a /= next.weight
			next.b /= next.weight
			movement += islandPaletteDistance(clusters[index], next, 1)
			clusters[index] = next
		}
		if movement < .0000001 {
			break
		}
	}
	return clusters
}
