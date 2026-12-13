package imaging

import (
	"image"
	"math"
	"runtime"
)

// weightSpan holds an output's filter weights for consecutive source indices from start.
type weightSpan struct {
	start   int
	weights []float64
}

// passOrder picks which pass of a two-pass resize runs first.
type passOrder int

const (
	autoPassOrder passOrder = iota
	horizontalFirst
	verticalFirst
)

// resizePassOrder is autoPassOrder outside tests.
var resizePassOrder = autoPassOrder

// resizeVerticalFirst reports whether to filter columns before rows. Rows go first, as they always have, unless that
// intermediate would dwarf both the source and the output and filtering columns first makes a smaller one. It decides
// for the whole resize, so a window filters as its crop of the whole resize does. A resize that keeps the aspect
// ratio never qualifies.
func resizeVerticalFirst(srcW, srcH, dstW, dstH int, filter ResampleFilter) bool {
	switch resizePassOrder {
	case horizontalFirst:
		return false
	case verticalFirst:
		return true
	}
	r0, r1 := sourceSpan(dstH, srcH, 0, dstH, filter)
	c0, c1 := sourceSpan(dstW, srcW, 0, dstW, filter)
	rowsFirst := float64(dstW) * float64(r1-r0)
	colsFirst := float64(c1-c0) * float64(dstH)
	limit := 4 * (float64(srcW)*float64(srcH) + float64(dstW)*float64(dstH))
	return rowsFirst > limit && colsFirst < rowsFirst
}

// sourceSpan returns the source range outputs [from, to) can read, before precomputeWeights trims zero weights.
func sourceSpan(dstSize, srcSize, from, to int, filter ResampleFilter) (int, int) {
	du := float64(srcSize) / float64(dstSize)
	ru := reach(dstSize, srcSize, filter)
	begin := max(int(math.Ceil((float64(from)+0.5)*du-0.5-ru)), 0)
	end := min(int(math.Floor((float64(to-1)+0.5)*du-0.5+ru)), srcSize-1) + 1
	if end <= begin {
		return 0, 0
	}
	return begin, end
}

// weightBudget caps the filter weights a resize pass holds at once; tests lower it.
var weightBudget = 1 << 20

// reach is how far each side of an output's centre its filter reads, in source samples.
func reach(dstSize, srcSize int, filter ResampleFilter) float64 {
	scale := max(float64(srcSize)/float64(dstSize), 1)
	// Taps past the source are dropped, so a reach beyond it would only size the buffer.
	return min(math.Ceil(scale*filter.Support), float64(srcSize))
}

// weightChunk returns how many consecutive outputs' weights fit weightBudget.
func weightChunk(dstSize, srcSize int, filter ResampleFilter) int {
	if n := float64(weightBudget) / (2*reach(dstSize, srcSize, filter) + 2); n >= 1 {
		return int(n)
	}
	return 1
}

// precomputeWeights computes the weights of outputs [from, to) of a dstSize-long resize of srcSize samples.
func precomputeWeights(dstSize, srcSize, from, to int, filter ResampleFilter) []weightSpan {
	du := float64(srcSize) / float64(dstSize)
	scale := max(du, 1)
	ru := reach(dstSize, srcSize, filter)

	out := make([]weightSpan, to-from)
	tmp := make([]float64, 0, (to-from)*int(ru+2)*2)

	for v := from; v < to; v++ {
		fu, begin, end := tapSpan(v, du, ru, srcSize)

		// Zero weights inside the span add exactly nothing; leading and trailing ones are trimmed.
		var sum float64
		start, n := 0, 0
		for u := begin; u <= end; u++ {
			w := filter.Kernel((float64(u) - fu) / scale)
			if w == 0 {
				if len(tmp) > 0 {
					tmp = append(tmp, 0)
				}
				continue
			}
			if len(tmp) == 0 {
				start = u
			}
			sum += w
			tmp = append(tmp, w)
			n = len(tmp)
		}
		tmp = tmp[:n]
		if sum != 0 {
			for i := range tmp {
				tmp[i] /= sum
			}
		}

		out[v-from] = weightSpan{start: start, weights: tmp}
		tmp = tmp[n:]
	}

	return out
}

// Resize resizes the image to the specified width and height using the specified resampling
// filter and returns the transformed image. If one of width or height is 0, the image aspect
// ratio is preserved.
//
// Example:
//
//	dstImage := imaging.Resize(srcImage, 800, 600, imaging.Lanczos)
func Resize(img image.Image, width, height int, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height
	if dstW < 0 || dstH < 0 {
		return &image.NRGBA{}
	}
	if dstW == 0 && dstH == 0 {
		return &image.NRGBA{}
	}

	srcW := img.Bounds().Dx()
	srcH := img.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}

	// If new width or height is 0 then preserve aspect ratio, minimum 1px.
	if dstW == 0 {
		tmpW := float64(dstH) * float64(srcW) / float64(srcH)
		dstW = int(max(1, math.Floor(tmpW+0.5)))
	}
	if dstH == 0 {
		tmpH := float64(dstW) * float64(srcH) / float64(srcW)
		dstH = int(max(1, math.Floor(tmpH+0.5)))
	}

	return resizeWindow(img, dstW, dstH, image.Rect(0, 0, dstW, dstH), filter)
}

// resizeWindow returns the part win of img resized to dstW x dstH, computing only the pixels inside win.
func resizeWindow(img image.Image, dstW, dstH int, win image.Rectangle, filter ResampleFilter) *image.NRGBA {
	srcB := img.Bounds()
	srcW, srcH := srcB.Dx(), srcB.Dy()
	win = win.Intersect(image.Rect(0, 0, dstW, dstH))
	if win.Empty() {
		return &image.NRGBA{}
	}

	if srcW == dstW && srcH == dstH {
		return Crop(img, win.Add(srcB.Min))
	}

	if filter.Support <= 0 {
		// Nearest-neighbor special case.
		return resizeNearest(img, dstW, dstH, win)
	}

	if srcW != dstW && srcH != dstH {
		if resizeVerticalFirst(srcW, srcH, dstW, dstH, filter) {
			// Only the source columns the window's horizontal weights can read go through the vertical pass.
			c0, c1 := sourceSpan(dstW, srcW, win.Min.X, win.Max.X, filter)
			tmp := resizeVertical(img, dstH, win.Min.Y, win.Max.Y, c0, c1, filter)
			return resizeRows(newScanner(tmp), srcW, c0, dstW, win.Min.X, win.Max.X, 0, win.Dy(), filter)
		}
		// Only the source rows the window's vertical weights read go through the horizontal pass, once. A window in
		// one chunk takes them from its weights; a longer one finds them without building every chunk's weights.
		chunk := weightChunk(dstH, srcH, filter)
		var whole []weightSpan
		var r0, r1 int
		if win.Dy() <= chunk {
			whole = precomputeWeights(dstH, srcH, win.Min.Y, win.Max.Y, filter)
			r0, r1 = weightRows(whole)
		} else {
			r0, r1 = weightRowSpan(dstH, srcH, win.Min.Y, win.Max.Y, filter)
		}
		tmp := resizeHorizontal(img, dstW, win.Min.X, win.Max.X, r0, r1, filter)
		dst := image.NewNRGBA(image.Rect(0, 0, win.Dx(), win.Dy()))
		for c0 := win.Min.Y; c0 < win.Max.Y; c0 += chunk {
			weights := whole
			if weights == nil {
				weights = precomputeWeights(dstH, srcH, c0, min(c0+chunk, win.Max.Y), filter)
			}
			d := dst.Pix[(c0-win.Min.Y)*dst.Stride:]
			resampleColumns(d, dst.Stride, tmp.Pix, tmp.Stride, false, weights, r0, 0, win.Dx())
		}
		return dst
	}
	if srcW != dstW {
		return resizeHorizontal(img, dstW, win.Min.X, win.Max.X, win.Min.Y, win.Max.Y, filter)
	}
	return resizeVertical(img, dstH, win.Min.Y, win.Max.Y, win.Min.X, win.Max.X, filter)
}

// resizeHorizontal resizes img to width and returns output columns [x0, x1) of source rows [y0, y1).
func resizeHorizontal(img image.Image, width, x0, x1, y0, y1 int, filter ResampleFilter) *image.NRGBA {
	src := newScanner(img)
	return resizeRows(src, src.w, 0, width, x0, x1, y0, y1, filter)
}

// resizeRows filters rows [y0, y1) of src into output columns [x0, x1) of a width-wide resize of a srcW-wide source,
// of which src holds the columns from col0 on.
func resizeRows(src *scanner, srcW, col0, width, x0, x1, y0, y1 int, filter ResampleFilter) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	if y1 <= y0 {
		// Empty weights read no rows, so there is nothing to filter.
		return dst
	}
	chunk := weightChunk(width, srcW, filter)
	first := precomputeWeights(width, srcW, x0, min(x0+chunk, x1), filter)
	floats := floatRows(width, srcW, x0, x0+len(first), tapCount(first), filter)
	for c0 := x0; c0 < x1; c0 += chunk {
		weights := first
		if c0 > x0 {
			weights = precomputeWeights(width, srcW, c0, min(c0+chunk, x1), filter)
		}
		resampleRowsHorizontal(dst.Pix[(c0-x0)*4:], dst.Stride, src, col0, weights, y0, y1, floats)
	}
	return dst
}

// sampledOutputs is how many middle outputs floatRows counts to estimate a wider pass.
const sampledOutputs = 512

// floatRows reports whether a horizontal pass converts its rows to float, which pays when each source pixel feeds
// three or more outputs. Fused multiply-add can round the two paths differently, so a window or chunk makes the whole
// pass's choice: known is the taps of outputs [k0, k1), and the rest are counted. A window into a pass wider than
// sampledOutputs first estimates it from its middle, and counts only when that lands within a quarter of the limit.
// Counting stops after weightBudget kernel calls, and then the estimate decides.
func floatRows(width, srcW, k0, k1, known int, filter ResampleFilter) bool {
	limit := 3 * srcW
	if k0 == 0 && k1 == width {
		return known >= limit
	}
	calls := weightBudget
	est := 0.0
	if k1 > k0 {
		est = float64(known) / float64(k1-k0) * float64(width)
	}
	if width > sampledOutputs {
		m := (width - sampledOutputs) / 2
		sampled, ok := countTaps(width, srcW, m, m+sampledOutputs, math.MaxInt, &calls, filter)
		if !ok {
			return est >= float64(limit)
		}
		est = float64(sampled) / sampledOutputs * float64(width)
		if est < 0.75*float64(limit) || est > 1.25*float64(limit) {
			return est >= float64(limit)
		}
	}
	left, ok := countTaps(width, srcW, 0, k0, limit-known, &calls, filter)
	if !ok {
		return est >= float64(limit)
	}
	right, ok := countTaps(width, srcW, k1, width, limit-known-left, &calls, filter)
	if !ok {
		return est >= float64(limit)
	}
	return known+left+right >= limit
}

// countTaps returns how many weights precomputeWeights keeps for outputs [from, to), stopping once it reaches limit.
// Each kernel call spends one of calls, and it reports false if it needs one after they run out.
func countTaps(dstSize, srcSize, from, to, limit int, calls *int, filter ResampleFilter) (int, bool) {
	du := float64(srcSize) / float64(dstSize)
	scale := max(du, 1)
	ru := reach(dstSize, srcSize, filter)
	taps := 0
	for v := from; v < to && taps < limit; v++ {
		fu, begin, end := tapSpan(v, du, ru, srcSize)
		for ; begin <= end; begin++ {
			if *calls <= 0 {
				return taps, false
			}
			*calls--
			if filter.Kernel((float64(begin)-fu)/scale) != 0 {
				break
			}
		}
		for ; end > begin; end-- {
			if *calls <= 0 {
				return taps, false
			}
			*calls--
			if filter.Kernel((float64(end)-fu)/scale) != 0 {
				break
			}
		}
		taps += max(end-begin+1, 0)
	}
	return taps, true
}

// tapSpan returns output v's centre in source coordinates and the source indices its filter can reach.
func tapSpan(v int, du, ru float64, srcSize int) (float64, int, int) {
	fu := (float64(v)+0.5)*du - 0.5
	return fu, max(int(math.Ceil(fu-ru)), 0), min(int(math.Floor(fu+ru)), srcSize-1)
}

// tapCount counts the weights in the spans.
func tapCount(weights []weightSpan) int {
	taps := 0
	for _, ws := range weights {
		taps += len(ws.weights)
	}
	return taps
}

// resampleRowsHorizontal filters rows [y0, y1) of src, whose first column is source column col0, into the rows of
// dst, scanning only the columns the weights read.
func resampleRowsHorizontal(
	dst []uint8, dstStride int, src *scanner, col0 int, weights []weightSpan, y0, y1 int, floats bool,
) {
	s0, s1 := rebase(weights)
	n := s1 - s0
	if n == 0 {
		return
	}
	if floats {
		parallel(y0, y1, func(q *indices) {
			scanLine := make([]uint8, n*4)
			row := make([][4]float64, n)
			for y, ok := q.Next(); ok; y, ok = q.Next() {
				src.scan(s0-col0, y, s1-col0, y+1, scanLine)
				for i := range row {
					s := (*[4]uint8)(scanLine[i*4:])
					row[i] = [4]float64{float64(s[0]), float64(s[1]), float64(s[2]), float64(s[3])}
				}
				resampleFloats(dst[(y-y0)*dstStride:], row, weights)
			}
		})
		return
	}
	parallel(y0, y1, func(q *indices) {
		scanLine := make([]uint8, n*4)
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			src.scan(s0-col0, y, s1-col0, y+1, scanLine)
			resampleBytes(dst[(y-y0)*dstStride:], 4, scanLine, weights)
		}
	})
}

// resampleFloats filters a float row into dst; outside a closure its loop counters stay in registers.
func resampleFloats(dst []uint8, row [][4]float64, weights []weightSpan) {
	for x, ws := range weights {
		var r, g, b, a float64
		taps := row[ws.start : ws.start+len(ws.weights)]
		for k, w := range ws.weights {
			s := &taps[k]
			aw := s[3] * w
			r += s[0] * aw
			g += s[1] * aw
			b += s[2] * aw
			a += aw
		}
		if a != 0 {
			aInv := 1 / a
			d := (*[4]uint8)(dst[x*4:])
			d[0] = clamp(r * aInv)
			d[1] = clamp(g * aInv)
			d[2] = clamp(b * aInv)
			d[3] = clamp(a)
		}
	}
}

// resampleBytes filters a line of NRGBA pixels into dst, one output pixel per weight span, step bytes apart.
func resampleBytes(dst []uint8, step int, line []uint8, weights []weightSpan) {
	for x, ws := range weights {
		var r, g, b, a float64
		taps := line[ws.start*4 : (ws.start+len(ws.weights))*4]
		for k, w := range ws.weights {
			i := k * 4
			s := taps[i : i+4 : i+4]
			aw := float64(s[3]) * w
			r += float64(s[0]) * aw
			g += float64(s[1]) * aw
			b += float64(s[2]) * aw
			a += aw
		}
		if a != 0 {
			aInv := 1 / a
			d := (*[4]uint8)(dst[x*step:])
			d[0] = clamp(r * aInv)
			d[1] = clamp(g * aInv)
			d[2] = clamp(b * aInv)
			d[3] = clamp(a)
		}
	}
}

// rebase returns the range of source indices the weight spans read, and makes their starts relative to it.
func rebase(weights []weightSpan) (int, int) {
	r0, r1 := weightRows(weights)
	for i := range weights {
		if len(weights[i].weights) > 0 {
			weights[i].start -= r0
		}
	}
	return r0, r1
}

// weightRowSpan returns the source rows that outputs [from, to) read, as weightRows does for their weights, without
// building them.
func weightRowSpan(dstSize, srcSize, from, to int, filter ResampleFilter) (int, int) {
	du := float64(srcSize) / float64(dstSize)
	scale := max(du, 1)
	ru := reach(dstSize, srcSize, filter)
	r0, r1 := 0, 0
	for v := from; v < to; v++ {
		fu, begin, end := tapSpan(v, du, ru, srcSize)
		for begin <= end && filter.Kernel((float64(begin)-fu)/scale) == 0 {
			begin++
		}
		for end > begin && filter.Kernel((float64(end)-fu)/scale) == 0 {
			end--
		}
		if begin > end {
			continue
		}
		if r1 == 0 {
			r0 = begin
		}
		r0, r1 = min(r0, begin), max(r1, end+1)
	}
	return r0, r1
}

// weightRows returns the range of source indices the weight spans read.
func weightRows(weights []weightSpan) (int, int) {
	r0, r1 := 0, 0
	for _, ws := range weights {
		if len(ws.weights) == 0 {
			continue
		}
		if r1 == 0 {
			r0 = ws.start
		}
		r0, r1 = min(r0, ws.start), max(r1, ws.start+len(ws.weights))
	}
	return r0, r1
}

// resizeVertical resizes img to height and returns output rows [y0, y1) of source columns [x0, x1).
func resizeVertical(img image.Image, height, y0, y1, x0, x1 int, filter ResampleFilter) *image.NRGBA {
	srcH := img.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	chunk := weightChunk(height, srcH, filter)
	var src *scanner
	for c0 := y0; c0 < y1; c0 += chunk {
		weights := precomputeWeights(height, srcH, c0, min(c0+chunk, y1), filter)
		d := dst.Pix[(c0-y0)*dst.Stride:]
		switch img := img.(type) {
		case *image.NRGBA:
			resampleColumns(d, dst.Stride, img.Pix, img.Stride, false, weights, 0, x0, x1)
		case *image.RGBA:
			resampleColumns(d, dst.Stride, img.Pix, img.Stride, true, weights, 0, x0, x1)
		default:
			if src == nil {
				src = newScanner(img)
			}
			resizeVerticalScan(d, dst.Stride, src, weights, x0, x1)
		}
	}
	return dst
}

// resampleColumns filters columns [x0, x1) of pix into one row of dst per weight span, counting pix rows from row0.
func resampleColumns(
	dst []uint8, dstStride int, pix []uint8, stride int, premultiplied bool, weights []weightSpan, row0, x0, x1 int,
) {
	w := x1 - x0
	// With fewer outputs than workers, each output's columns are split between them: every pixel's sum is its own.
	blocks := 1
	if n := len(weights); n > 0 && w > 0 {
		blocks = min((workers(n*w)+n-1)/n, w)
	}
	parallel(0, len(weights)*blocks, func(q *indices) {
		for i, ok := q.Next(); ok; i, ok = q.Next() {
			y, b := i/blocks, i%blocks
			ws := weights[y]
			if len(ws.weights) == 0 {
				continue
			}
			c0, c1 := b*w/blocks, (b+1)*w/blocks
			d := dst[y*dstStride+c0*4 : y*dstStride+c1*4]
			src := pix[(ws.start-row0)*stride+(x0+c0)*4:]
			if premultiplied {
				resampleRowsPremultiplied(d, src, stride, ws.weights)
			} else {
				resampleRows(d, src, stride, ws.weights)
			}
		}
	})
}

// resampleRows filters NRGBA rows, stride bytes apart from the start of src, into the row d.
func resampleRows(d, src []uint8, stride int, weights []float64) {
	for x := 0; x+4 <= len(d); x += 4 {
		var r, g, b, a float64
		i := x
		for _, wt := range weights {
			s := src[i : i+4 : i+4]
			aw := float64(s[3]) * wt
			r += float64(s[0]) * aw
			g += float64(s[1]) * aw
			b += float64(s[2]) * aw
			a += aw
			i += stride
		}
		if a != 0 {
			aInv := 1 / a
			p := (*[4]uint8)(d[x:])
			p[0] = clamp(r * aInv)
			p[1] = clamp(g * aInv)
			p[2] = clamp(b * aInv)
			p[3] = clamp(a)
		}
	}
}

// unpremultiply[a] is 255/a in 32.32 fixed point rounded up, so c*unpremultiply[a]>>32 is exactly c*255/a.
var unpremultiply = func() (t [256]uint64) {
	for a := uint64(1); a < 256; a++ {
		t[a] = (255<<32 + a - 1) / a
	}
	return t
}()

// resampleRowsPremultiplied is resampleRows for RGBA, un-premultiplying each pixel as the scanner does.
func resampleRowsPremultiplied(d, src []uint8, stride int, weights []float64) {
	for x := 0; x+4 <= len(d); x += 4 {
		var r, g, b, a float64
		i := x
		for _, wt := range weights {
			s := src[i : i+4 : i+4]
			sr, sg, sb, sa := s[0], s[1], s[2], s[3]
			if sa != 0xff {
				m := unpremultiply[sa]
				sr = uint8(uint64(sr) * m >> 32)
				sg = uint8(uint64(sg) * m >> 32)
				sb = uint8(uint64(sb) * m >> 32)
			}
			aw := float64(sa) * wt
			r += float64(sr) * aw
			g += float64(sg) * aw
			b += float64(sb) * aw
			a += aw
			i += stride
		}
		if a != 0 {
			aInv := 1 / a
			p := (*[4]uint8)(d[x:])
			p[0] = clamp(r * aInv)
			p[1] = clamp(g * aInv)
			p[2] = clamp(b * aInv)
			p[3] = clamp(a)
		}
	}
}

// resizeVerticalScan filters columns [x0, x1) of src into the rows of dst, scanning only the rows the weights read.
func resizeVerticalScan(dst []uint8, dstStride int, src *scanner, weights []weightSpan, x0, x1 int) {
	s0, s1 := rebase(weights)
	if s1 == s0 {
		return
	}
	parallel(x0, x1, func(q *indices) {
		scanLine := make([]uint8, (s1-s0)*4)
		for x, ok := q.Next(); ok; x, ok = q.Next() {
			src.scan(x, s0, x+1, s1, scanLine)
			resampleBytes(dst[(x-x0)*4:], dstStride, scanLine, weights)
		}
	})
}

// resizeNearest is a fast nearest-neighbor resize, no filtering, of the part win of img resized to width x height.
func resizeNearest(img image.Image, width, height int, win image.Rectangle) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, win.Dx(), win.Dy()))
	srcW, srcH := img.Bounds().Dx(), img.Bounds().Dy()
	dx := float64(srcW) / float64(width)
	dy := float64(srcH) / float64(height)

	// A sparse sample is cheaper to scan pixel by pixel than to convert whole rows or check an RGBA is opaque.
	sparse := dx > 1 && dy > 1
	var view *image.NRGBA
	if _, ok := img.(*image.NRGBA); ok || !sparse {
		view = nrgbaView(img)
	}
	if view == nil && sparse {
		src := newScanner(img)
		parallel(0, win.Dy(), func(q *indices) {
			for y, ok := q.Next(); ok; y, ok = q.Next() {
				srcY := int((float64(win.Min.Y+y) + 0.5) * dy)
				dstOff := y * dst.Stride
				for x := range win.Dx() {
					srcX := int((float64(win.Min.X+x) + 0.5) * dx)
					src.scan(srcX, srcY, srcX+1, srcY+1, dst.Pix[dstOff:dstOff+4])
					dstOff += 4
				}
			}
		})
		return dst
	}

	xs := make([]int, win.Dx())
	for x := range xs {
		xs[x] = int((float64(win.Min.X+x) + 0.5) * dx)
	}
	var src *scanner
	if view == nil {
		src = newScanner(img)
	}
	// Workers take blocks of rows, so a row sampling the same source row as the one above is a copy.
	rows := win.Dy()
	block := min(max(rows/(4*runtime.GOMAXPROCS(0)), 1), 16)
	parallel(0, (rows+block-1)/block, func(q *indices) {
		var line []uint8
		if view == nil {
			line = make([]uint8, srcW*4)
		}
		for i, ok := q.Next(); ok; i, ok = q.Next() {
			prev := -1
			for y := i * block; y < min(i*block+block, rows); y++ {
				d := dst.Pix[y*dst.Stride : y*dst.Stride+len(xs)*4]
				sy := int((float64(win.Min.Y+y) + 0.5) * dy)
				if sy == prev {
					copy(d, dst.Pix[(y-1)*dst.Stride:])
					continue
				}
				prev = sy
				if view != nil {
					line = view.Pix[sy*view.Stride : sy*view.Stride+srcW*4]
				} else {
					src.scan(0, sy, srcW, sy+1, line)
				}
				for x, sx := range xs {
					*(*[4]uint8)(d[x*4:]) = *(*[4]uint8)(line[sx*4:])
				}
			}
		}
	})
	return dst
}

// Fit scales down the image using the specified resample filter to fit the specified
// maximum width and height and returns the transformed image.
//
// Example:
//
//	dstImage := imaging.Fit(srcImage, 800, 600, imaging.Lanczos)
func Fit(img image.Image, width, height int, filter ResampleFilter) *image.NRGBA {
	maxW, maxH := width, height

	if maxW <= 0 || maxH <= 0 {
		return &image.NRGBA{}
	}

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()

	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}

	if srcW <= maxW && srcH <= maxH {
		return Clone(img)
	}

	srcAspectRatio := float64(srcW) / float64(srcH)
	maxAspectRatio := float64(maxW) / float64(maxH)

	var newW, newH int
	if srcAspectRatio > maxAspectRatio {
		newW = maxW
		newH = int(float64(newW) / srcAspectRatio)
	} else {
		newH = maxH
		newW = int(float64(newH) * srcAspectRatio)
	}

	return Resize(img, newW, newH, filter)
}

// Fill creates an image with the specified dimensions and fills it with the scaled source image.
// To achieve the correct aspect ratio without stretching, the source image will be cropped.
//
// Example:
//
//	dstImage := imaging.Fill(srcImage, 800, 600, imaging.Center, imaging.Lanczos)
func Fill(img image.Image, width, height int, anchor Anchor, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height

	if dstW <= 0 || dstH <= 0 {
		return &image.NRGBA{}
	}

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()

	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}

	if srcW == dstW && srcH == dstH {
		return Clone(img)
	}

	if srcW >= 100 && srcH >= 100 {
		return cropAndResize(img, dstW, dstH, anchor, filter)
	}
	return resizeAndCrop(img, dstW, dstH, anchor, filter)
}

// cropAndResize crops the image to the smallest possible size that has the required aspect ratio using
// the given anchor point, then scales it to the specified dimensions and returns the transformed image.
//
// This is generally faster than resizing first, but may result in inaccuracies when used on small source images.
func cropAndResize(img image.Image, width, height int, anchor Anchor, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()
	srcAspectRatio := float64(srcW) / float64(srcH)
	dstAspectRatio := float64(dstW) / float64(dstH)

	cropW, cropH := srcW, srcH
	if srcAspectRatio < dstAspectRatio {
		cropH = int(max(1, float64(srcW)*float64(dstH)/float64(dstW)) + 0.5)
	} else {
		cropW = int(max(1, float64(srcH)*float64(dstW)/float64(dstH)) + 0.5)
	}
	r := image.Rect(0, 0, cropW, cropH).Add(anchorPt(srcBounds, cropW, cropH, anchor)).Intersect(srcBounds)
	if r.Dx() == dstW && r.Dy() == dstH {
		return Crop(img, r)
	}

	// A height-only resize reads only NRGBA and RGBA in place, so it copies other types first.
	switch img.(type) {
	case *image.NRGBA, *image.RGBA:
	case *image.NRGBA64, *image.RGBA64, *image.Gray, *image.Gray16, *image.YCbCr, *image.NYCbCrA,
		*image.Paletted, *image.CMYK, *image.Alpha, *image.Alpha16:
		if r.Dx() == dstW && filter.Support > 0 {
			return Resize(Crop(img, r), dstW, dstH, filter)
		}
	default:
		return Resize(Crop(img, r), dstW, dstH, filter)
	}
	sub := img.(interface {
		SubImage(image.Rectangle) image.Image
	}).SubImage(r)
	return Resize(sub, dstW, dstH, filter)
}

// resizeAndCrop resizes the image to the smallest possible size that will cover the specified dimensions,
// crops the resized image to the specified dimensions using the given anchor point and returns
// the transformed image.
func resizeAndCrop(img image.Image, width, height int, anchor Anchor, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()
	srcAspectRatio := float64(srcW) / float64(srcH)
	dstAspectRatio := float64(dstW) / float64(dstH)

	// The size covering the target, as Resize computes it for a zero width or height.
	coverW, coverH := dstW, dstH
	if srcAspectRatio < dstAspectRatio {
		coverH = int(max(1, math.Floor(float64(dstW)*float64(srcH)/float64(srcW)+0.5)))
	} else {
		coverW = int(max(1, math.Floor(float64(dstH)*float64(srcW)/float64(srcH)+0.5)))
	}

	// Only the part CropAnchor would keep is computed, so memory follows the output, not the cover.
	cover := image.Rect(0, 0, coverW, coverH)
	win := image.Rect(0, 0, dstW, dstH).Add(anchorPt(cover, dstW, dstH, anchor)).Intersect(cover)
	return resizeWindow(img, coverW, coverH, win, filter)
}

// Thumbnail scales the image up or down using the specified resample filter, crops it
// to the specified width and hight and returns the transformed image.
//
// Example:
//
//	dstImage := imaging.Thumbnail(srcImage, 100, 100, imaging.Lanczos)
func Thumbnail(img image.Image, width, height int, filter ResampleFilter) *image.NRGBA {
	return Fill(img, width, height, Center, filter)
}

// ResampleFilter specifies a resampling filter to be used for image resizing.
//
//	General filter recommendations:
//
//	- Lanczos
//		A high-quality resampling filter for photographic images yielding sharp results.
//
//	- CatmullRom
//		A sharp cubic filter that is faster than Lanczos filter while providing similar results.
//
//	- MitchellNetravali
//		A cubic filter that produces smoother results with less ringing artifacts than CatmullRom.
//
//	- Linear
//		Bilinear resampling filter, produces a smooth output. Faster than cubic filters.
//
//	- Box
//		Simple and fast averaging filter appropriate for downscaling.
//		When upscaling it's similar to NearestNeighbor.
//
//	- NearestNeighbor
//		Fastest resampling filter, no antialiasing.
type ResampleFilter struct {
	Support float64
	Kernel  func(float64) float64
}

// NearestNeighbor is a nearest-neighbor filter (no anti-aliasing).
var NearestNeighbor ResampleFilter

// Box filter (averaging pixels).
var Box ResampleFilter

// Linear filter.
var Linear ResampleFilter

// Hermite cubic spline filter (BC-spline; B=0; C=0).
var Hermite ResampleFilter

// MitchellNetravali is Mitchell-Netravali cubic filter (BC-spline; B=1/3; C=1/3).
var MitchellNetravali ResampleFilter

// CatmullRom is a Catmull-Rom - sharp cubic filter (BC-spline; B=0; C=0.5).
var CatmullRom ResampleFilter

// BSpline is a smooth cubic filter (BC-spline; B=1; C=0).
var BSpline ResampleFilter

// Gaussian is a Gaussian blurring filter.
var Gaussian ResampleFilter

// Bartlett is a Bartlett-windowed sinc filter (3 lobes).
var Bartlett ResampleFilter

// Lanczos filter (3 lobes).
var Lanczos ResampleFilter

// Hann is a Hann-windowed sinc filter (3 lobes).
var Hann ResampleFilter

// Hamming is a Hamming-windowed sinc filter (3 lobes).
var Hamming ResampleFilter

// Blackman is a Blackman-windowed sinc filter (3 lobes).
var Blackman ResampleFilter

// Welch is a Welch-windowed sinc filter (parabolic window, 3 lobes).
var Welch ResampleFilter

// Cosine is a Cosine-windowed sinc filter (3 lobes).
var Cosine ResampleFilter

func bcspline(x, b, c float64) float64 {
	var y float64
	x = math.Abs(x)
	if x < 1.0 {
		y = ((12-9*b-6*c)*x*x*x + (-18+12*b+6*c)*x*x + (6 - 2*b)) / 6
	} else if x < 2.0 {
		y = ((-b-6*c)*x*x*x + (6*b+30*c)*x*x + (-12*b-48*c)*x + (8*b + 24*c)) / 6
	}
	return y
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

func init() {
	NearestNeighbor = ResampleFilter{
		Support: 0.0, // special case - not applying the filter
	}

	Box = ResampleFilter{
		Support: 0.5,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x <= 0.5 {
				return 1.0
			}
			return 0
		},
	}

	Linear = ResampleFilter{
		Support: 1.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 1.0 {
				return 1.0 - x
			}
			return 0
		},
	}

	Hermite = ResampleFilter{
		Support: 1.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 1.0 {
				return bcspline(x, 0.0, 0.0)
			}
			return 0
		},
	}

	MitchellNetravali = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return bcspline(x, 1.0/3.0, 1.0/3.0)
			}
			return 0
		},
	}

	CatmullRom = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return bcspline(x, 0.0, 0.5)
			}
			return 0
		},
	}

	BSpline = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return bcspline(x, 1.0, 0.0)
			}
			return 0
		},
	}

	Gaussian = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return math.Exp(-2 * x * x)
			}
			return 0
		},
	}

	Bartlett = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (3.0 - x) / 3.0
			}
			return 0
		},
	}

	Lanczos = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * sinc(x/3.0)
			}
			return 0
		},
	}

	Hann = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (0.5 + 0.5*math.Cos(math.Pi*x/3.0))
			}
			return 0
		},
	}

	Hamming = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (0.54 + 0.46*math.Cos(math.Pi*x/3.0))
			}
			return 0
		},
	}

	Blackman = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (0.42 - 0.5*math.Cos(math.Pi*x/3.0+math.Pi) + 0.08*math.Cos(2.0*math.Pi*x/3.0))
			}
			return 0
		},
	}

	Welch = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (1.0 - (x * x / 9.0))
			}
			return 0
		},
	}

	Cosine = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * math.Cos((math.Pi/2.0)*(x/3.0))
			}
			return 0
		},
	}
}
