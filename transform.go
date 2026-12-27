package imaging

import (
	"image"
	"image/color"
	"math"
)

// FlipH flips the image horizontally (from left to right) and returns the transformed image.
func FlipH(img image.Image) *image.NRGBA {
	src := newScanner(img)
	dstW := src.w
	dstH := src.h
	rowSize := dstW * 4
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	parallel(0, dstH, func(q *indices) {
		for dstY, ok := q.Next(); ok; dstY, ok = q.Next() {
			i := dstY * dst.Stride
			srcY := dstY
			src.scan(0, srcY, src.w, srcY+1, dst.Pix[i:i+rowSize])
			reverse(dst.Pix[i : i+rowSize])
		}
	})
	return dst
}

// FlipV flips the image vertically (from top to bottom) and returns the transformed image.
func FlipV(img image.Image) *image.NRGBA {
	src := newScanner(img)
	dstW := src.w
	dstH := src.h
	rowSize := dstW * 4
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	parallel(0, dstH, func(q *indices) {
		for dstY, ok := q.Next(); ok; dstY, ok = q.Next() {
			i := dstY * dst.Stride
			srcY := dstH - dstY - 1
			src.scan(0, srcY, src.w, srcY+1, dst.Pix[i:i+rowSize])
		}
	})
	return dst
}

// Transpose flips the image horizontally and rotates 90 degrees counter-clockwise.
func Transpose(img image.Image) *image.NRGBA {
	return transposeTiles(img, false, false)
}

// Transverse flips the image vertically and rotates 90 degrees counter-clockwise.
func Transverse(img image.Image) *image.NRGBA {
	return transposeTiles(img, true, true)
}

// Rotate90 rotates the image 90 degrees counter-clockwise and returns the transformed image.
func Rotate90(img image.Image) *image.NRGBA {
	return transposeTiles(img, false, true)
}

// Rotate180 rotates the image 180 degrees counter-clockwise and returns the transformed image.
func Rotate180(img image.Image) *image.NRGBA {
	src := newScanner(img)
	dstW := src.w
	dstH := src.h
	rowSize := dstW * 4
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	parallel(0, dstH, func(q *indices) {
		for dstY, ok := q.Next(); ok; dstY, ok = q.Next() {
			i := dstY * dst.Stride
			srcY := dstH - dstY - 1
			src.scan(0, srcY, src.w, srcY+1, dst.Pix[i:i+rowSize])
			reverse(dst.Pix[i : i+rowSize])
		}
	})
	return dst
}

// Rotate270 rotates the image 270 degrees counter-clockwise and returns the transformed image.
func Rotate270(img image.Image) *image.NRGBA {
	return transposeTiles(img, true, false)
}

// transposeTiles transposes img in square tiles read by rows, mirroring across x (mirrorX) and y (mirrorY) as asked.
func transposeTiles(img image.Image, mirrorX, mirrorY bool) *image.NRGBA {
	src := newScanner(img)
	dst := image.NewNRGBA(image.Rect(0, 0, src.h, src.w))
	const tile = 64
	tilesX := (src.w + tile - 1) / tile
	tilesY := (src.h + tile - 1) / tile
	step := dst.Stride
	if mirrorY {
		step = -step
	}
	parallel(0, tilesX*tilesY, func(q *indices) {
		buf := make([]uint8, tile*4)
		for t, ok := q.Next(); ok; t, ok = q.Next() {
			x0, y0 := t%tilesX*tile, t/tilesX*tile
			x1, y1 := min(x0+tile, src.w), min(y0+tile, src.h)
			line := buf[:(x1-x0)*4]
			dy := x0
			if mirrorY {
				dy = src.w - 1 - x0
			}
			for sy := y0; sy < y1; sy++ {
				src.scan(x0, sy, x1, sy+1, line)
				dx := sy
				if mirrorX {
					dx = src.h - 1 - sy
				}
				scatter(dst.Pix, dy*dst.Stride+dx*4, step, line)
			}
		}
	})
	return dst
}

// scatter writes the pixels of line into dst, the first at offset o and each next one step bytes on.
func scatter(dst []uint8, o, step int, line []uint8) {
	for k := 0; k+4 <= len(line); k += 4 {
		*(*[4]uint8)(dst[o:]) = *(*[4]uint8)(line[k:])
		o += step
	}
}

// Rotate rotates an image by the given angle counter-clockwise.
// The angle is in degrees. A non-finite angle returns an empty image.
// The background color fills the uncovered area. A nil bgColor means transparent.
func Rotate(img image.Image, angle float64, bgColor color.Color) *image.NRGBA {
	if math.IsNaN(angle) || math.IsInf(angle, 0) {
		return &image.NRGBA{}
	}

	angle = angle - math.Floor(angle/360)*360

	switch angle {
	case 0:
		return Clone(img)
	case 90:
		return Rotate90(img)
	case 180:
		return Rotate180(img)
	case 270:
		return Rotate270(img)
	}

	src := toNRGBA(img)
	srcW := src.Bounds().Max.X
	srcH := src.Bounds().Max.Y
	dstW, dstH := rotatedSize(srcW, srcH, angle)
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))

	if dstW <= 0 || dstH <= 0 {
		return dst
	}

	srcXOff := float64(srcW)/2 - 0.5
	srcYOff := float64(srcH)/2 - 0.5
	dstXOff := float64(dstW)/2 - 0.5
	dstYOff := float64(dstH)/2 - 0.5

	if bgColor == nil {
		bgColor = color.Transparent
	}
	bgColorNRGBA := color.NRGBAModel.Convert(bgColor).(color.NRGBA)
	sin, cos := math.Sincos(math.Pi * angle / 180)

	parallel(0, dstH, func(q *indices) {
		for dstY, ok := q.Next(); ok; dstY, ok = q.Next() {
			for dstX := range dstW {
				xf, yf := rotatePoint(float64(dstX)-dstXOff, float64(dstY)-dstYOff, sin, cos)
				xf, yf = xf+srcXOff, yf+srcYOff
				x0, y0 := int(math.Floor(xf)), int(math.Floor(yf))
				if x0 >= 0 && y0 >= 0 && x0 < srcW-1 && y0 < srcH-1 {
					bilinear(dst.Pix[dstY*dst.Stride+dstX*4:], src.Pix[y0*src.Stride+x0*4:], src.Stride,
						xf-float64(x0), yf-float64(y0))
					continue
				}
				interpolatePoint(dst, dstX, dstY, src, xf, yf, bgColorNRGBA)
			}
		}
	})

	return dst
}

// bilinear blends the 2x2 NRGBA pixels at the start of s, rows stride bytes apart, into d as interpolatePoint does.
func bilinear(d, s []uint8, stride int, xq, yq float64) {
	p0, p1 := (*[4]uint8)(s), (*[4]uint8)(s[4:])
	p2, p3 := (*[4]uint8)(s[stride:]), (*[4]uint8)(s[stride+4:])
	w0, w1, w2, w3 := (1-xq)*(1-yq), xq*(1-yq), (1-xq)*yq, xq*yq
	var r, g, b, a float64
	wa := float64(p0[3]) * w0
	r += float64(p0[0]) * wa
	g += float64(p0[1]) * wa
	b += float64(p0[2]) * wa
	a += wa
	wa = float64(p1[3]) * w1
	r += float64(p1[0]) * wa
	g += float64(p1[1]) * wa
	b += float64(p1[2]) * wa
	a += wa
	wa = float64(p2[3]) * w2
	r += float64(p2[0]) * wa
	g += float64(p2[1]) * wa
	b += float64(p2[2]) * wa
	a += wa
	wa = float64(p3[3]) * w3
	r += float64(p3[0]) * wa
	g += float64(p3[1]) * wa
	b += float64(p3[2]) * wa
	a += wa
	if a != 0 {
		aInv := 1 / a
		p := (*[4]uint8)(d)
		p[0] = clamp(r * aInv)
		p[1] = clamp(g * aInv)
		p[2] = clamp(b * aInv)
		p[3] = clamp(a)
	}
}

func rotatePoint(x, y, sin, cos float64) (float64, float64) {
	return x*cos - y*sin, x*sin + y*cos
}

func rotatedSize(w, h int, angle float64) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}

	sin, cos := math.Sincos(math.Pi * angle / 180)
	x1, y1 := rotatePoint(float64(w-1), 0, sin, cos)
	x2, y2 := rotatePoint(float64(w-1), float64(h-1), sin, cos)
	x3, y3 := rotatePoint(0, float64(h-1), sin, cos)

	minx := min(x1, x2, x3, 0)
	maxx := max(x1, x2, x3, 0)
	miny := min(y1, y2, y3, 0)
	maxy := max(y1, y2, y3, 0)

	neww := maxx - minx + 1
	if neww-math.Floor(neww) > 0.1 {
		neww++
	}
	newh := maxy - miny + 1
	if newh-math.Floor(newh) > 0.1 {
		newh++
	}

	return int(neww), int(newh)
}

func interpolatePoint(dst *image.NRGBA, dstX, dstY int, src *image.NRGBA, xf, yf float64, bgColor color.NRGBA) {
	j := dstY*dst.Stride + dstX*4
	d := dst.Pix[j : j+4 : j+4]

	x0 := int(math.Floor(xf))
	y0 := int(math.Floor(yf))
	bounds := src.Bounds()
	if !image.Pt(x0, y0).In(image.Rect(bounds.Min.X-1, bounds.Min.Y-1, bounds.Max.X, bounds.Max.Y)) {
		d[0] = bgColor.R
		d[1] = bgColor.G
		d[2] = bgColor.B
		d[3] = bgColor.A
		return
	}

	xq := xf - float64(x0)
	yq := yf - float64(y0)
	points := [4]image.Point{
		{x0, y0},
		{x0 + 1, y0},
		{x0, y0 + 1},
		{x0 + 1, y0 + 1},
	}
	weights := [4]float64{
		(1 - xq) * (1 - yq),
		xq * (1 - yq),
		(1 - xq) * yq,
		xq * yq,
	}

	var r, g, b, a float64
	for k := range points {
		p, w := points[k], weights[k]
		if p.In(bounds) {
			i := p.Y*src.Stride + p.X*4
			s := src.Pix[i : i+4 : i+4]
			wa := float64(s[3]) * w
			r += float64(s[0]) * wa
			g += float64(s[1]) * wa
			b += float64(s[2]) * wa
			a += wa
		} else {
			wa := float64(bgColor.A) * w
			r += float64(bgColor.R) * wa
			g += float64(bgColor.G) * wa
			b += float64(bgColor.B) * wa
			a += wa
		}
	}
	if a != 0 {
		aInv := 1 / a
		d[0] = clamp(r * aInv)
		d[1] = clamp(g * aInv)
		d[2] = clamp(b * aInv)
		d[3] = clamp(a)
	}
}
