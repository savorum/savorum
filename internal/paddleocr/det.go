// Package paddleocr runs PaddleOCR ONNX text detection and CTC recognition.
package paddleocr

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

const (
	detThresh    = 0.3
	detBoxThresh = 0.5
	detUnclip    = 1.6
	detMinSize   = 3.0
	detMaxBoxes  = 1000
)

// Quad is four clockwise corner points [x, y] around a detected text box.
type Quad [4][2]float64

// Detect runs a DB text detection session on img and returns clockwise quads
// in img coordinates.
func Detect(s Session, img *BGR, limit int) ([]Quad, error) {
	ratio := 1.0
	if longest := max(img.W, img.H); longest > limit {
		ratio = float64(limit) / float64(longest)
	}

	rw := max(int(math.Round(float64(img.W)*ratio/32))*32, 32)
	rh := max(int(math.Round(float64(img.H)*ratio/32))*32, 32)
	in := img.ResizeLinearNormalized(rw, rh)

	pred, shape, err := s.Run(in, []int64{1, 3, int64(rh), int64(rw)})
	if err != nil {
		return nil, fmt.Errorf("run text detector: %w", err)
	}

	if len(shape) != 4 || shape[2] <= 0 || shape[3] <= 0 {
		return nil, fmt.Errorf("unexpected detector output shape %v", shape)
	}

	return boxesFromMap(pred, int(shape[3]), int(shape[2]), img.W, img.H), nil
}

func boxesFromMap(pred []float32, w, h, dw, dh int) []Quad {
	mask := dilateMask(pred, w, h)

	comps := connectedComponents(mask, w, h)
	if len(comps) > detMaxBoxes {
		comps = comps[:detMaxBoxes]
	}

	var out []Quad

	for _, comp := range comps {
		if q, ok := quadFromComponent(comp, pred, w, h, dw, dh); ok {
			out = append(out, q)
		}
	}

	return out
}

func dilateMask(pred []float32, w, h int) []bool {
	mask := make([]bool, w*h)

	for y := range h {
		for x := range w {
			if pred[y*w+x] > detThresh {
				mask[y*w+x] = true
				if x+1 < w {
					mask[y*w+x+1] = true
				}

				if y+1 < h {
					mask[(y+1)*w+x] = true
					if x+1 < w {
						mask[(y+1)*w+x+1] = true
					}
				}
			}
		}
	}

	return mask
}

func quadFromComponent(comp [][2]float64, pred []float32, w, h, dw, dh int) (Quad, bool) {
	if len(comp) < 4 {
		return Quad{}, false
	}

	rect := minAreaRect(comp)
	if math.Min(rect.w, rect.h) < detMinSize {
		return Quad{}, false
	}

	box := rect.points()
	if boxScore(pred, w, h, box) < detBoxThresh {
		return Quad{}, false
	}

	area := rect.w * rect.h
	perim := 2 * (rect.w + rect.h)

	if perim > 0 {
		dist := area * detUnclip / perim
		rect.w += 2 * dist
		rect.h += 2 * dist
	}

	if math.Min(rect.w, rect.h) < detMinSize+2 {
		return Quad{}, false
	}

	pts := orderClockwise(rect.points())
	sx, sy := float64(dw)/float64(w), float64(dh)/float64(h)

	for i := range 4 {
		pts[i][0] = math.Min(math.Max(math.Round(pts[i][0]*sx), 0), float64(dw))
		pts[i][1] = math.Min(math.Max(math.Round(pts[i][1]*sy), 0), float64(dh))
	}

	if quadArea(pts) < 1 {
		return Quad{}, false
	}

	return pts, true
}

func connectedComponents(mask []bool, w, h int) [][][2]float64 {
	label := make([]int32, w*h)

	var (
		comps [][][2]float64
		stack []int
		next  int32
	)

	for y := range h {
		for x := range w {
			idx := y*w + x
			if !mask[idx] || label[idx] != 0 {
				continue
			}

			next++
			label[idx] = next
			stack = append(stack[:0], idx)

			var boundary [][2]float64

			for len(stack) > 0 {
				p := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				px, py := p%w, p/w

				if px == 0 || px == w-1 || py == 0 || py == h-1 ||
					!mask[p-1] || !mask[p+1] || !mask[p-w] || !mask[p+w] {
					boundary = append(boundary, [2]float64{float64(px), float64(py)})
				}

				stack = pushNeighbors(mask, label, stack, px, py, w, h, next)
			}

			comps = append(comps, boundary)
		}
	}

	return comps
}

func pushNeighbors(mask []bool, label []int32, stack []int, px, py, w, h int, next int32) []int {
	for dy := -1; dy <= 1; dy++ {
		ny := py + dy
		if ny < 0 || ny >= h {
			continue
		}

		for dx := -1; dx <= 1; dx++ {
			nx := px + dx
			if nx < 0 || nx >= w || (dx == 0 && dy == 0) {
				continue
			}

			ni := ny*w + nx
			if mask[ni] && label[ni] == 0 {
				label[ni] = next
				stack = append(stack, ni)
			}
		}
	}

	return stack
}

type rotRect struct{ cx, cy, w, h, angle float64 }

func (r rotRect) points() Quad {
	c, s := math.Cos(r.angle), math.Sin(r.angle)
	hw, hh := r.w/2, r.h/2
	offs := [4][2]float64{{-hw, -hh}, {hw, -hh}, {hw, hh}, {-hw, hh}}

	var q Quad
	for i, o := range offs {
		q[i] = [2]float64{r.cx + o[0]*c - o[1]*s, r.cy + o[0]*s + o[1]*c}
	}

	return q
}

func minAreaRect(pts [][2]float64) rotRect {
	hull := convexHull(pts)
	best := rotRect{w: math.Inf(1), h: math.Inf(1)}
	bestArea := math.Inf(1)

	for i := range hull {
		p0, p1 := hull[i], hull[(i+1)%len(hull)]
		ang := math.Atan2(p1[1]-p0[1], p1[0]-p0[0])
		c, s := math.Cos(-ang), math.Sin(-ang)
		minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)

		for _, p := range hull {
			rx, ry := p[0]*c-p[1]*s, p[0]*s+p[1]*c
			minX, maxX = math.Min(minX, rx), math.Max(maxX, rx)
			minY, maxY = math.Min(minY, ry), math.Max(maxY, ry)
		}

		w, h := maxX-minX, maxY-minY
		if w*h < bestArea {
			bestArea = w * h
			mx, my := (minX+maxX)/2, (minY+maxY)/2
			best = rotRect{cx: mx*c + my*s, cy: -mx*s + my*c, w: w, h: h, angle: ang}
		}
	}

	return best
}

func convexHull(pts [][2]float64) [][2]float64 {
	s := append([][2]float64(nil), pts...)
	sort.Slice(s, func(i, j int) bool {
		if s[i][0] != s[j][0] {
			return s[i][0] < s[j][0]
		}

		return s[i][1] < s[j][1]
	})

	cross := func(o, a, b [2]float64) float64 {
		return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0])
	}

	var lo, hi [][2]float64
	for _, p := range s {
		for len(lo) >= 2 && cross(lo[len(lo)-2], lo[len(lo)-1], p) <= 0 {
			lo = lo[:len(lo)-1]
		}

		lo = append(lo, p)
	}

	for _, p := range slices.Backward(s) {
		for len(hi) >= 2 && cross(hi[len(hi)-2], hi[len(hi)-1], p) <= 0 {
			hi = hi[:len(hi)-1]
		}

		hi = append(hi, p)
	}

	if len(lo) > 1 {
		lo = lo[:len(lo)-1]
	}

	if len(hi) > 1 {
		hi = hi[:len(hi)-1]
	}

	return append(lo, hi...)
}

func quadArea(q Quad) float64 {
	var a float64

	for i := range 4 {
		j := (i + 1) % 4
		a += q[i][0]*q[j][1] - q[j][0]*q[i][1]
	}

	return math.Abs(a) / 2
}

func boxScore(pred []float32, w, h int, q Quad) float64 {
	x0, y0, x1, y1 := q[0][0], q[0][1], q[0][0], q[0][1]
	for _, p := range q[1:] {
		x0, y0 = math.Min(x0, p[0]), math.Min(y0, p[1])
		x1, y1 = math.Max(x1, p[0]), math.Max(y1, p[1])
	}

	ix0, ix1 := clampIndex(int(math.Floor(x0)), w-1), clampIndex(int(math.Ceil(x1)), w-1)
	iy0, iy1 := clampIndex(int(math.Floor(y0)), h-1), clampIndex(int(math.Ceil(y1)), h-1)
	q = orderClockwise(q)

	var (
		sum   float64
		count int
	)

	for y := iy0; y <= iy1; y++ {
		for x := ix0; x <= ix1; x++ {
			if insideConvex(q, float64(x)+0.5, float64(y)+0.5) {
				sum += float64(pred[y*w+x])
				count++
			}
		}
	}

	if count == 0 {
		return 0
	}

	return sum / float64(count)
}

func insideConvex(q Quad, x, y float64) bool {
	var pos, neg bool

	for i := range 4 {
		a, b := q[i], q[(i+1)%4]
		c := (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])

		if c > 0 {
			pos = true
		} else if c < 0 {
			neg = true
		}
	}

	return !pos || !neg
}

func orderClockwise(q Quad) Quad {
	var cx, cy float64
	for _, p := range q {
		cx += p[0] / 4
		cy += p[1] / 4
	}

	s := q[:]
	sort.Slice(s, func(i, j int) bool {
		return math.Atan2(s[i][1]-cy, s[i][0]-cx) < math.Atan2(s[j][1]-cy, s[j][0]-cx)
	})

	best := 0
	for i := 1; i < 4; i++ {
		if s[i][0]+s[i][1] < s[best][0]+s[best][1] {
			best = i
		}
	}

	var out Quad
	for i := range 4 {
		out[i] = s[(best+i)%4]
	}

	return out
}

func clampIndex(v, hi int) int { return min(max(v, 0), hi) }
