package paddleocr

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // register JPEG decoder for image.Decode
	_ "image/png"  // register PNG decoder for image.Decode
	"math"
	"os"
	"runtime"
	"runtime/debug"
)

var (
	detMean = [3]float32{0.485, 0.456, 0.406}
	detStd  = [3]float32{0.229, 0.224, 0.225}
)

// BGR stores packed 8-bit BGR pixels (stride 3*W) matching PaddleOCR models.
type BGR struct {
	W, H int
	Pix  []uint8
}

// LoadImage decodes a PNG or JPEG and streams rows into a downscaled BGR image
// capped at maxSide, releasing the full-size decoded buffer immediately.
func LoadImage(path string, maxSide int) (*BGR, error) {
	out, err := decodeAndDownscale(path, maxSide)
	if err != nil {
		return nil, err
	}

	runtime.GC()
	debug.FreeOSMemory()

	return out, nil
}

func decodeAndDownscale(path string, maxSide int) (*BGR, error) {
	f, err := os.Open(path) //nolint:gosec // local staged path from CLI or importer
	if err != nil {
		return nil, fmt.Errorf("open image: %w", err)
	}
	defer func() { _ = f.Close() }()

	src, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	return downscaleToBGR(src, maxSide), nil
}

func downscaleToBGR(src image.Image, maxSide int) *BGR {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh

	if maxSide > 0 && max(sw, sh) > maxSide {
		scale := float64(maxSide) / float64(max(sw, sh))
		dw = max(1, int(math.Round(float64(sw)*scale)))
		dh = max(1, int(math.Round(float64(sh)*scale)))
	}

	xw := areaWeights(sw, dw)
	yw := areaWeights(sh, dh)
	out := &BGR{W: dw, H: dh, Pix: make([]uint8, dw*dh*3)}
	px := make([]float32, sw*3)
	row := make([]float32, dw*3)
	acc := map[int][]float32{}

	readRow := bgrRowReader(src)
	for y := range sh {
		readRow(b.Min.Y+y, px)
		resampleRowHorizontal(px, row, xw)
		accumulateRowVertical(y, row, yw, acc, dw, out.Pix)
	}

	return out
}

func resampleRowHorizontal(px, row []float32, xw [][]areaTap) {
	clear(row)

	for dx, taps := range xw {
		var r0, r1, r2 float32

		for _, t := range taps {
			off := t.idx * 3
			r0 += px[off] * t.w
			r1 += px[off+1] * t.w
			r2 += px[off+2] * t.w
		}

		row[dx*3], row[dx*3+1], row[dx*3+2] = r0, r1, r2
	}
}

func accumulateRowVertical(y int, row []float32, yw [][]areaTap, acc map[int][]float32, dw int, pix []uint8) {
	for dy, taps := range yw {
		for _, t := range taps {
			if t.idx != y {
				continue
			}

			buf := acc[dy]
			if buf == nil {
				buf = make([]float32, dw*3)
				acc[dy] = buf
			}

			for i, v := range row {
				buf[i] += v * t.w
			}
		}

		if buf, ok := acc[dy]; ok && taps[len(taps)-1].idx == y {
			dst := pix[dy*dw*3 : (dy+1)*dw*3]
			for i, v := range buf {
				dst[i] = clampByte(v)
			}

			delete(acc, dy)
		}
	}
}

// The reusable row keeps conversion storage independent of the source height.
func bgrRowReader(src image.Image) func(int, []float32) {
	bounds := src.Bounds()
	rowBounds := image.Rect(0, 0, bounds.Dx(), 1)

	switch src.ColorModel() {
	case color.NRGBAModel:
		row := image.NewNRGBA(rowBounds)

		return func(y int, dst []float32) {
			draw.Draw(row, rowBounds, src, image.Pt(bounds.Min.X, y), draw.Src)
			bgrFromRGBABytes(dst, row.Pix)
		}
	case color.YCbCrModel:
		row := image.NewRGBA(rowBounds)

		return func(y int, dst []float32) {
			draw.Draw(row, rowBounds, src, image.Pt(bounds.Min.X, y), draw.Src)
			bgrFromRGBABytes(dst, row.Pix)
		}
	default:
		pixel := image.NewNRGBA64(image.Rect(0, 0, 1, 1))

		return func(y int, dst []float32) {
			for x := range bounds.Dx() {
				pixel.Set(0, 0, src.At(bounds.Min.X+x, y))
				c := pixel.NRGBA64At(0, 0)
				dst[x*3], dst[x*3+1], dst[x*3+2] = float32(c.B>>8), float32(c.G>>8), float32(c.R>>8)
			}
		}
	}
}

func bgrFromRGBABytes(dst []float32, row []byte) {
	for x := range len(dst) / 3 {
		dst[x*3], dst[x*3+1], dst[x*3+2] = float32(row[x*4+2]), float32(row[x*4+1]), float32(row[x*4])
	}
}

type areaTap struct {
	idx int
	w   float32
}

func areaWeights(srcLen, dstLen int) [][]areaTap {
	out := make([][]areaTap, dstLen)
	scale := float64(srcLen) / float64(dstLen)

	for d := range dstLen {
		start := float64(d) * scale
		end := float64(d+1) * scale
		lo := max(0, int(math.Floor(start)))
		hi := min(srcLen-1, int(math.Ceil(end))-1)
		taps := make([]areaTap, 0, hi-lo+1)

		var total float64

		for s := lo; s <= hi; s++ {
			ov := math.Min(end, float64(s+1)) - math.Max(start, float64(s))
			if ov > 0 {
				taps = append(taps, areaTap{idx: s, w: float32(ov)})
				total += ov
			}
		}

		for i := range taps {
			taps[i].w /= float32(total)
		}

		out[d] = taps
	}

	return out
}

func clampByte(v float32) uint8 {
	if v <= 0 {
		return 0
	}

	if v >= 255 {
		return 255
	}

	return uint8(v + 0.5)
}

// applyVerticalPadding pads thin horizontal strips vertically so the DB
// detector sees context above and below single-line images.
func applyVerticalPadding(img *BGR) (*BGR, int) {
	if img.H <= 0 || float64(img.W)/float64(img.H) < 5 {
		return img, 0
	}

	pad := max(img.H/2, 16)
	padded := &BGR{W: img.W, H: img.H + 2*pad, Pix: make([]uint8, img.W*(img.H+2*pad)*3)}
	copy(padded.Pix[pad*img.W*3:], img.Pix)

	return padded, pad
}

func (m *BGR) at(x, y, c int) float64 {
	return float64(m.Pix[(clampIndex(y, m.H-1)*m.W+clampIndex(x, m.W-1))*3+c])
}

func (m *BGR) bilinear(x, y float64, c int) float64 {
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(x0), y-float64(y0)
	top := m.at(x0, y0, c)*(1-fx) + m.at(x0+1, y0, c)*fx
	bot := m.at(x0, y0+1, c)*(1-fx) + m.at(x0+1, y0+1, c)*fx

	return top*(1-fy) + bot*fy
}

func cubicWeight(d float64) float64 {
	d = math.Abs(d)
	if d <= 1 {
		return 1.25*d*d*d - 2.25*d*d + 1
	}

	if d < 2 {
		return -0.75*d*d*d + 3.75*d*d - 6*d + 3
	}

	return 0
}

func (m *BGR) bicubicPixel(x, y float64) (uint8, uint8, uint8) {
	ix, iy := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(ix), y-float64(iy)

	var wx, wy [4]float64
	for k := range 4 {
		wx[k] = cubicWeight(float64(k-1) - fx)
		wy[k] = cubicWeight(float64(k-1) - fy)
	}

	var rgb [3]float64

	for j := range 4 {
		sy := clampIndex(iy+j-1, m.H-1)
		for i := range 4 {
			w := wx[i] * wy[j]
			off := (sy*m.W + clampIndex(ix+i-1, m.W-1)) * 3
			rgb[0] += float64(m.Pix[off]) * w
			rgb[1] += float64(m.Pix[off+1]) * w
			rgb[2] += float64(m.Pix[off+2]) * w
		}
	}

	return clampByte(float32(rgb[0])), clampByte(float32(rgb[1])), clampByte(float32(rgb[2]))
}

func (m *BGR) sampleLinear(w, h int, emit func(x, y, c int, v float32)) {
	sx, sy := float64(m.W)/float64(w), float64(m.H)/float64(h)

	for y := range h {
		fy := (float64(y)+0.5)*sy - 0.5

		for x := range w {
			fx := (float64(x)+0.5)*sx - 0.5
			for c := range 3 {
				emit(x, y, c, float32(m.bilinear(fx, fy, c)))
			}
		}
	}
}

// ResizeLinearNormalized bilinearly resizes m to w x h directly into an
// ImageNet-normalized NCHW float32 tensor.
func (m *BGR) ResizeLinearNormalized(w, h int) []float32 {
	plane := w * h
	out := make([]float32, 3*plane)

	m.sampleLinear(w, h, func(x, y, c int, v float32) {
		out[c*plane+y*w+x] = (v/255.0 - detMean[c]) / detStd[c]
	})

	return out
}

// CropQuad perspective-rectifies a clockwise quad with bicubic sampling and
// rotates vertical crops (h/w >= 1.5) counter-clockwise for the recognizer.
func (m *BGR) CropQuad(pts Quad) *BGR {
	w := max(int(math.Max(math.Hypot(pts[1][0]-pts[0][0], pts[1][1]-pts[0][1]), math.Hypot(pts[2][0]-pts[3][0], pts[2][1]-pts[3][1]))), 1)
	h := max(int(math.Max(math.Hypot(pts[3][0]-pts[0][0], pts[3][1]-pts[0][1]), math.Hypot(pts[2][0]-pts[1][0], pts[2][1]-pts[1][1]))), 1)
	dst := Quad{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
	H := homography(dst, pts)
	out := &BGR{W: w, H: h, Pix: make([]uint8, w*h*3)}

	for y := range h {
		for x := range w {
			fx, fy := float64(x), float64(y)
			d := H[6]*fx + H[7]*fy + H[8]
			b, g, r := m.bicubicPixel((H[0]*fx+H[1]*fy+H[2])/d, (H[3]*fx+H[4]*fy+H[5])/d)
			off := (y*w + x) * 3
			out.Pix[off], out.Pix[off+1], out.Pix[off+2] = b, g, r
		}
	}

	if float64(h)/float64(w) >= 1.5 {
		return out.Rotate(3)
	}

	return out
}

// Rotate returns m rotated clockwise by turns*90 degrees (turns in 1..3).
func (m *BGR) Rotate(turns int) *BGR {
	turns &= 3
	if turns == 0 {
		return m
	}

	outW, outH := m.W, m.H
	if turns%2 == 1 {
		outW, outH = m.H, m.W
	}

	out := &BGR{W: outW, H: outH, Pix: make([]uint8, len(m.Pix))}

	for y := range m.H {
		for x := range m.W {
			var dx, dy int

			switch turns {
			case 1:
				dx, dy = m.H-1-y, x
			case 2:
				dx, dy = m.W-1-x, m.H-1-y
			case 3:
				dx, dy = y, m.W-1-x
			}

			copy(out.Pix[(dy*outW+dx)*3:], m.Pix[(y*m.W+x)*3:(y*m.W+x)*3+3])
		}
	}

	return out
}

func homography(src, dst Quad) [9]float64 {
	var a [8][9]float64

	for i := range 4 {
		x, y, u, v := src[i][0], src[i][1], dst[i][0], dst[i][1]
		a[2*i] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		a[2*i+1] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}

	for col := range 8 {
		pivot := col
		for r := col + 1; r < 8; r++ {
			if math.Abs(a[r][col]) > math.Abs(a[pivot][col]) {
				pivot = r
			}
		}

		a[col], a[pivot] = a[pivot], a[col]
		div := a[col][col]

		for k := col; k < 9; k++ {
			a[col][k] /= div
		}

		for r := range 8 {
			if r == col {
				continue
			}

			f := a[r][col]
			for k := col; k < 9; k++ {
				a[r][k] -= f * a[col][k]
			}
		}
	}

	var h [9]float64
	for i := range 8 {
		h[i] = a[i][8]
	}

	h[8] = 1

	return h
}
