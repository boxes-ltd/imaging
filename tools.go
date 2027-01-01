package imaging

import (
	"bytes"
	"image"
	"image/color"
)

// New creates a new image with the specified width and height, and fills it with the specified color.
func New(width, height int, fillColor color.Color) *image.NRGBA {
	if width <= 0 || height <= 0 {
		return &image.NRGBA{}
	}

	c := color.NRGBAModel.Convert(fillColor).(color.NRGBA)
	if (c == color.NRGBA{0, 0, 0, 0}) {
		return image.NewNRGBA(image.Rect(0, 0, width, height))
	}

	return &image.NRGBA{
		Pix:    bytes.Repeat([]byte{c.R, c.G, c.B, c.A}, width*height),
		Stride: 4 * width,
		Rect:   image.Rect(0, 0, width, height),
	}
}

// Clone returns a copy of the given image.
func Clone(img image.Image) *image.NRGBA {
	return newScanner(img).scanAll()
}

// scanAll scans the whole source into a new NRGBA image.
func (s *scanner) scanAll() *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, s.w, s.h))
	size := s.w * 4
	parallel(0, s.h, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			i := y * dst.Stride
			s.scan(0, y, s.w, y+1, dst.Pix[i:i+size])
		}
	})
	return dst
}

// Anchor is the anchor point for image alignment.
type Anchor int

// Anchor point positions.
const (
	Center Anchor = iota
	TopLeft
	Top
	TopRight
	Left
	Right
	BottomLeft
	Bottom
	BottomRight
)

func anchorPt(b image.Rectangle, w, h int, anchor Anchor) image.Point {
	var x, y int
	switch anchor {
	case TopLeft:
		x = b.Min.X
		y = b.Min.Y
	case Top:
		x = b.Min.X + (b.Dx()-w)/2
		y = b.Min.Y
	case TopRight:
		x = b.Max.X - w
		y = b.Min.Y
	case Left:
		x = b.Min.X
		y = b.Min.Y + (b.Dy()-h)/2
	case Right:
		x = b.Max.X - w
		y = b.Min.Y + (b.Dy()-h)/2
	case BottomLeft:
		x = b.Min.X
		y = b.Max.Y - h
	case Bottom:
		x = b.Min.X + (b.Dx()-w)/2
		y = b.Max.Y - h
	case BottomRight:
		x = b.Max.X - w
		y = b.Max.Y - h
	default:
		x = b.Min.X + (b.Dx()-w)/2
		y = b.Min.Y + (b.Dy()-h)/2
	}
	return image.Pt(x, y)
}

// Crop cuts out a rectangular region with the specified bounds
// from the image and returns the cropped image.
func Crop(img image.Image, rect image.Rectangle) *image.NRGBA {
	r := rect.Intersect(img.Bounds()).Sub(img.Bounds().Min)
	if r.Empty() {
		return &image.NRGBA{}
	}
	if r.Eq(img.Bounds().Sub(img.Bounds().Min)) {
		return Clone(img)
	}

	src := newScanner(img)
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	rowSize := r.Dx() * 4
	parallel(r.Min.Y, r.Max.Y, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			i := (y - r.Min.Y) * dst.Stride
			src.scan(r.Min.X, y, r.Max.X, y+1, dst.Pix[i:i+rowSize])
		}
	})
	return dst
}

// CropAnchor cuts out a rectangular region with the specified size
// from the image using the specified anchor point and returns the cropped image.
// Each dimension is limited to the source size. A non-positive width or height
// yields an empty image.
func CropAnchor(img image.Image, width, height int, anchor Anchor) *image.NRGBA {
	srcBounds := img.Bounds()
	width = min(width, srcBounds.Dx())
	height = min(height, srcBounds.Dy())
	if width <= 0 || height <= 0 {
		return &image.NRGBA{}
	}

	pt := anchorPt(srcBounds, width, height, anchor)
	return Crop(img, image.Rect(0, 0, width, height).Add(pt))
}

// CropCenter cuts out a rectangular region with the specified size
// from the center of the image and returns the cropped image.
func CropCenter(img image.Image, width, height int) *image.NRGBA {
	return CropAnchor(img, width, height, Center)
}

// Paste pastes the img image to the background image at the specified position and returns the combined image.
func Paste(background, img image.Image, pos image.Point) *image.NRGBA {
	bgBounds := background.Bounds()
	full := image.Rect(0, 0, bgBounds.Dx(), bgBounds.Dy())
	pos = pos.Sub(bgBounds.Min)
	pasteRect := image.Rectangle{Min: pos, Max: pos.Add(img.Bounds().Size())}
	interRect := pasteRect.Intersect(full)
	if interRect.Empty() {
		return Clone(background)
	}
	if pasteRect.Eq(full) {
		return Clone(img)
	}

	bg, src := newScanner(background), newScanner(img)
	dst := image.NewNRGBA(full)
	x1, x2 := interRect.Min.X-pasteRect.Min.X, interRect.Max.X-pasteRect.Min.X
	parallel(0, full.Dy(), func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+full.Dx()*4]
			if y < interRect.Min.Y || y >= interRect.Max.Y {
				bg.scan(0, y, bg.w, y+1, row)
				continue
			}
			if interRect.Min.X > 0 {
				bg.scan(0, y, interRect.Min.X, y+1, row[:interRect.Min.X*4])
			}
			sy := y - pasteRect.Min.Y
			src.scan(x1, sy, x2, sy+1, row[interRect.Min.X*4:interRect.Max.X*4])
			if interRect.Max.X < bg.w {
				bg.scan(interRect.Max.X, y, bg.w, y+1, row[interRect.Max.X*4:])
			}
		}
	})
	return dst
}

// PasteCenter pastes the img image to the center of the background image and returns the combined image.
func PasteCenter(background, img image.Image) *image.NRGBA {
	bgBounds := background.Bounds()
	bgW := bgBounds.Dx()
	bgH := bgBounds.Dy()
	bgMinX := bgBounds.Min.X
	bgMinY := bgBounds.Min.Y

	centerX := bgMinX + bgW/2
	centerY := bgMinY + bgH/2

	x0 := centerX - img.Bounds().Dx()/2
	y0 := centerY - img.Bounds().Dy()/2

	return Paste(background, img, image.Pt(x0, y0))
}

// Overlay draws the img image over the background image at given position
// and returns the combined image. Opacity parameter is the opacity of the img
// image layer, used to compose the images, it must be from 0.0 to 1.0.
//
// Examples:
//
//	// Draw spriteImage over backgroundImage at the given position (x=50, y=50).
//	dstImage := imaging.Overlay(backgroundImage, spriteImage, image.Pt(50, 50), 1.0)
//
//	// Blend two opaque images of the same size.
//	dstImage := imaging.Overlay(imageOne, imageTwo, image.Pt(0, 0), 0.5)
func Overlay(background, img image.Image, pos image.Point, opacity float64) *image.NRGBA {
	opacity = min(max(opacity, 0), 1)
	bgBounds := background.Bounds()
	full := image.Rect(0, 0, bgBounds.Dx(), bgBounds.Dy())
	pos = pos.Sub(bgBounds.Min)
	pasteRect := image.Rectangle{Min: pos, Max: pos.Add(img.Bounds().Size())}
	interRect := pasteRect.Intersect(full)
	if interRect.Empty() {
		return Clone(background)
	}

	bg, src := newScanner(background), newScanner(img)
	dst := image.NewNRGBA(full)
	x1, x2 := interRect.Min.X-pasteRect.Min.X, interRect.Max.X-pasteRect.Min.X
	parallel(0, full.Dy(), func(q *indices) {
		scanLine := make([]uint8, interRect.Dx()*4)
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+full.Dx()*4]
			bg.scan(0, y, bg.w, y+1, row)
			if y < interRect.Min.Y || y >= interRect.Max.Y {
				continue
			}
			sy := y - pasteRect.Min.Y
			src.scan(x1, sy, x2, sy+1, scanLine)
			overlayRow(row[interRect.Min.X*4:interRect.Max.X*4], scanLine, opacity)
		}
	})
	return dst
}

// overlayRow blends the NRGBA pixels of s over d, working out the coefficients again only when an alpha changes.
func overlayRow(d, s []uint8, opacity float64) {
	lastA1, lastA2 := -1, -1
	var coef1, coef2 float64
	var alpha uint8
	for k := 0; k+4 <= len(d); k += 4 {
		dp, sp := (*[4]uint8)(d[k:]), (*[4]uint8)(s[k:])
		if int(dp[3]) != lastA1 || int(sp[3]) != lastA2 {
			lastA1, lastA2 = int(dp[3]), int(sp[3])
			a1, a2 := float64(dp[3]), float64(sp[3])
			coef2 = opacity * a2 / 255
			coef1 = (1 - coef2) * a1 / 255
			coefSum := coef1 + coef2
			if coefSum == 0 {
				// Neither layer has any alpha to blend, so the background stays as it is.
				coef1, coef2 = 1, 0
			} else {
				coef1 /= coefSum
				coef2 /= coefSum
			}
			alpha = uint8(min(a1+a2*opacity*(255-a1)/255, 255))
		}
		dp[0] = uint8(float64(dp[0])*coef1 + float64(sp[0])*coef2)
		dp[1] = uint8(float64(dp[1])*coef1 + float64(sp[1])*coef2)
		dp[2] = uint8(float64(dp[2])*coef1 + float64(sp[2])*coef2)
		dp[3] = alpha
	}
}

// OverlayCenter overlays the img image to the center of the background image and
// returns the combined image. Opacity parameter is the opacity of the img
// image layer, used to compose the images, it must be from 0.0 to 1.0.
func OverlayCenter(background, img image.Image, opacity float64) *image.NRGBA {
	bgBounds := background.Bounds()
	bgW := bgBounds.Dx()
	bgH := bgBounds.Dy()
	bgMinX := bgBounds.Min.X
	bgMinY := bgBounds.Min.Y

	centerX := bgMinX + bgW/2
	centerY := bgMinY + bgH/2

	x0 := centerX - img.Bounds().Dx()/2
	y0 := centerY - img.Bounds().Dy()/2

	return Overlay(background, img, image.Point{x0, y0}, opacity)
}
