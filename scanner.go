package imaging

import (
	"image"
	"image/color"
)

type scanner struct {
	image   image.Image
	w, h    int
	palette []color.NRGBA
}

func newScanner(img image.Image) *scanner {
	size := scanSize(img.Bounds())
	s := &scanner{
		image: img,
		w:     size.X,
		h:     size.Y,
	}
	if img, ok := img.(*image.Paletted); ok {
		s.palette = make([]color.NRGBA, max(256, len(img.Palette)))
		for i, c := range img.Palette {
			s.palette[i] = color.NRGBAModel.Convert(c).(color.NRGBA)
		}
	}
	return s
}

// scanSize preserves zero-sized axes but treats inverted bounds as 0x0.
func scanSize(bounds image.Rectangle) image.Point {
	if bounds.Max.X < bounds.Min.X || bounds.Max.Y < bounds.Min.Y {
		return image.Point{}
	}
	return bounds.Size()
}

// scan scans the given rectangular region of the image into dst.
func (s *scanner) scan(x1, y1, x2, y2 int, dst []uint8) {
	switch img := s.image.(type) {
	case *image.NRGBA:
		size := (x2 - x1) * 4
		j := 0
		i := y1*img.Stride + x1*4
		if size == 4 {
			for y := y1; y < y2; y++ {
				d := dst[j : j+4 : j+4]
				s := img.Pix[i : i+4 : i+4]
				d[0] = s[0]
				d[1] = s[1]
				d[2] = s[2]
				d[3] = s[3]
				j += size
				i += img.Stride
			}
		} else {
			for y := y1; y < y2; y++ {
				copy(dst[j:j+size], img.Pix[i:i+size])
				j += size
				i += img.Stride
			}
		}

	case *image.NRGBA64:
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1*8
			for x := x1; x < x2; x++ {
				s := img.Pix[i : i+8 : i+8]
				d := dst[j : j+4 : j+4]
				d[0] = s[0]
				d[1] = s[2]
				d[2] = s[4]
				d[3] = s[6]
				j += 4
				i += 8
			}
		}

	case *image.RGBA:
		if x2-x1 == 1 {
			// Columns and single pixels: a per-row copy would cost more than it saves.
			j := 0
			for y := y1; y < y2; y++ {
				i := y*img.Stride + x1*4
				for x := x1; x < x2; x++ {
					d := dst[j : j+4 : j+4]
					a := img.Pix[i+3]
					switch a {
					case 0:
						d[0] = 0
						d[1] = 0
						d[2] = 0
						d[3] = a
					case 0xff:
						s := img.Pix[i : i+4 : i+4]
						d[0] = s[0]
						d[1] = s[1]
						d[2] = s[2]
						d[3] = a
					default:
						s := img.Pix[i : i+4 : i+4]
						r16 := uint16(s[0])
						g16 := uint16(s[1])
						b16 := uint16(s[2])
						a16 := uint16(a)
						d[0] = uint8(r16 * 0xff / a16)
						d[1] = uint8(g16 * 0xff / a16)
						d[2] = uint8(b16 * 0xff / a16)
						d[3] = a
					}
					j += 4
					i += 4
				}
			}
			break
		}

		// Copy the row, then un-premultiply only the pixels that aren't opaque.
		w4 := (x2 - x1) * 4
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1*4
			src := img.Pix[i : i+w4 : i+w4]
			d := dst[j : j+w4 : j+w4]
			copy(d, src)
			for k := 3; k < w4; k += 4 {
				switch a := src[k]; a {
				case 0xff:
				case 0:
					d[k-3], d[k-2], d[k-1] = 0, 0, 0
				default:
					a16 := uint16(a)
					d[k-3] = uint8(uint16(src[k-3]) * 0xff / a16)
					d[k-2] = uint8(uint16(src[k-2]) * 0xff / a16)
					d[k-1] = uint8(uint16(src[k-1]) * 0xff / a16)
				}
			}
			j += w4
		}

	case *image.RGBA64:
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1*8
			for x := x1; x < x2; x++ {
				s := img.Pix[i : i+8 : i+8]
				d := dst[j : j+4 : j+4]
				a := s[6]
				switch a {
				case 0:
					d[0] = 0
					d[1] = 0
					d[2] = 0
				case 0xff:
					d[0] = s[0]
					d[1] = s[2]
					d[2] = s[4]
				default:
					r32 := uint32(s[0])<<8 | uint32(s[1])
					g32 := uint32(s[2])<<8 | uint32(s[3])
					b32 := uint32(s[4])<<8 | uint32(s[5])
					a32 := uint32(s[6])<<8 | uint32(s[7])
					d[0] = uint8((r32 * 0xffff / a32) >> 8)
					d[1] = uint8((g32 * 0xffff / a32) >> 8)
					d[2] = uint8((b32 * 0xffff / a32) >> 8)
				}
				d[3] = a
				j += 4
				i += 8
			}
		}

	case *image.Gray:
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1
			for x := x1; x < x2; x++ {
				c := img.Pix[i]
				d := dst[j : j+4 : j+4]
				d[0] = c
				d[1] = c
				d[2] = c
				d[3] = 0xff
				j += 4
				i++
			}
		}

	case *image.Gray16:
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1*2
			for x := x1; x < x2; x++ {
				c := img.Pix[i]
				d := dst[j : j+4 : j+4]
				d[0] = c
				d[1] = c
				d[2] = c
				d[3] = 0xff
				j += 4
				i += 2
			}
		}

	case *image.YCbCr:
		if x2-x1 == 1 {
			// Columns and single pixels: per-row setup would cost more than it saves.
			j := 0
			x1 += img.Rect.Min.X
			x2 += img.Rect.Min.X
			y1 += img.Rect.Min.Y
			y2 += img.Rect.Min.Y

			hy := img.Rect.Min.Y / 2
			hx := img.Rect.Min.X / 2
			for y := y1; y < y2; y++ {
				iy := (y-img.Rect.Min.Y)*img.YStride + (x1 - img.Rect.Min.X)

				var yBase int
				switch img.SubsampleRatio {
				case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422:
					yBase = (y - img.Rect.Min.Y) * img.CStride
				case image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440:
					yBase = (y/2 - hy) * img.CStride
				}

				for x := x1; x < x2; x++ {
					var ic int
					switch img.SubsampleRatio {
					case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio440:
						ic = yBase + (x - img.Rect.Min.X)
					case image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420:
						ic = yBase + (x/2 - hx)
					default:
						ic = img.COffset(x, y)
					}

					yy1 := int32(img.Y[iy]) * 0x10101
					cb1 := int32(img.Cb[ic]) - 128
					cr1 := int32(img.Cr[ic]) - 128

					r := yy1 + 91881*cr1
					if uint32(r)&0xff000000 == 0 {
						r >>= 16
					} else {
						r = ^(r >> 31)
					}

					g := yy1 - 22554*cb1 - 46802*cr1
					if uint32(g)&0xff000000 == 0 {
						g >>= 16
					} else {
						g = ^(g >> 31)
					}

					b := yy1 + 116130*cb1
					if uint32(b)&0xff000000 == 0 {
						b >>= 16
					} else {
						b = ^(b >> 31)
					}

					d := dst[j : j+4 : j+4]
					d[0] = uint8(r)
					d[1] = uint8(g)
					d[2] = uint8(b)
					d[3] = 0xff

					iy++
					j += 4
				}
			}
			break
		}

		// One layout decision per call; the chroma terms are reused while pixels, in a row or a column, share a sample.
		minX, minY := img.Rect.Min.X, img.Rect.Min.Y
		hx, hy := minX/2, minY/2
		j := 0
		last := -1
		var rc, gc, bc int32
		switch ratio := img.SubsampleRatio; ratio {
		case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio440:
			for y := y1; y < y2; y++ {
				iy := y*img.YStride + x1
				cy := y
				if ratio == image.YCbCrSubsampleRatio440 {
					cy = (y+minY)/2 - hy
				}
				ic := cy*img.CStride + x1
				for range x2 - x1 {
					if ic != last {
						rc, gc, bc = chromaTerms(img.Cb[ic], img.Cr[ic])
						last = ic
					}
					yy := int32(img.Y[iy]) * 0x10101
					d := (*[4]uint8)(dst[j:])
					d[0], d[1], d[2], d[3] = clampFixed(yy+rc), clampFixed(yy+gc), clampFixed(yy+bc), 0xff
					iy++
					ic++
					j += 4
				}
			}

		case image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420:
			for y := y1; y < y2; y++ {
				iy := y*img.YStride + x1
				cy := y
				if ratio == image.YCbCrSubsampleRatio420 {
					cy = (y+minY)/2 - hy
				}
				cBase := cy*img.CStride - hx
				for x := x1 + minX; x < x2+minX; x++ {
					if ic := cBase + x/2; ic != last {
						rc, gc, bc = chromaTerms(img.Cb[ic], img.Cr[ic])
						last = ic
					}
					yy := int32(img.Y[iy]) * 0x10101
					d := (*[4]uint8)(dst[j:])
					d[0], d[1], d[2], d[3] = clampFixed(yy+rc), clampFixed(yy+gc), clampFixed(yy+bc), 0xff
					iy++
					j += 4
				}
			}

		default:
			for y := y1; y < y2; y++ {
				iy := y*img.YStride + x1
				for x := x1 + minX; x < x2+minX; x++ {
					ic := img.COffset(x, y+minY)
					rc, gc, bc = chromaTerms(img.Cb[ic], img.Cr[ic])
					yy := int32(img.Y[iy]) * 0x10101
					d := (*[4]uint8)(dst[j:])
					d[0], d[1], d[2], d[3] = clampFixed(yy+rc), clampFixed(yy+gc), clampFixed(yy+bc), 0xff
					iy++
					j += 4
				}
			}
		}

	case *image.Paletted:
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1
			for x := x1; x < x2; x++ {
				c := s.palette[img.Pix[i]]
				d := dst[j : j+4 : j+4]
				d[0] = c.R
				d[1] = c.G
				d[2] = c.B
				d[3] = c.A
				j += 4
				i++
			}
		}

	case *image.CMYK:
		j := 0
		for y := y1; y < y2; y++ {
			i := y*img.Stride + x1*4
			for range x2 - x1 {
				p := (*[4]uint8)(img.Pix[i:])
				d := (*[4]uint8)(dst[j:])
				d[0], d[1], d[2] = color.CMYKToRGB(p[0], p[1], p[2], p[3])
				d[3] = 0xff
				i += 4
				j += 4
			}
		}

	case *image.NYCbCrA, *image.Alpha, *image.Alpha16:
		// Standard types only, whose RGBA64At returns At's values without boxing a color per pixel.
		scanRGBA64(s.image.(image.RGBA64Image), x1, y1, x2, y2, dst)

	default:
		j := 0
		b := s.image.Bounds()
		for y := y1 + b.Min.Y; y < y2+b.Min.Y; y++ {
			for x := x1 + b.Min.X; x < x2+b.Min.X; x++ {
				r16, g16, b16, a16 := s.image.At(x, y).RGBA()
				storeRGBA64(dst[j:], r16, g16, b16, a16)
				j += 4
			}
		}
	}
}

// scanRGBA64 converts a region of img, relative to its bounds, through RGBA64At.
func scanRGBA64(img image.RGBA64Image, x1, y1, x2, y2 int, dst []uint8) {
	j := 0
	b := img.Bounds()
	for y := y1 + b.Min.Y; y < y2+b.Min.Y; y++ {
		for x := x1 + b.Min.X; x < x2+b.Min.X; x++ {
			c := img.RGBA64At(x, y)
			storeRGBA64(dst[j:], uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A))
			j += 4
		}
	}
}

// storeRGBA64 writes one pixel from premultiplied 16-bit channels as non-premultiplied 8-bit ones.
func storeRGBA64(dst []uint8, r16, g16, b16, a16 uint32) {
	d := (*[4]uint8)(dst)
	switch a16 {
	case 0xffff:
		d[0], d[1], d[2], d[3] = uint8(r16>>8), uint8(g16>>8), uint8(b16>>8), 0xff
	case 0:
		d[0], d[1], d[2], d[3] = 0, 0, 0, 0
	default:
		d[0] = uint8(((r16 * 0xffff) / a16) >> 8)
		d[1] = uint8(((g16 * 0xffff) / a16) >> 8)
		d[2] = uint8(((b16 * 0xffff) / a16) >> 8)
		d[3] = uint8(a16 >> 8)
	}
}

// chromaTerms returns the chroma contributions to R, G and B in image/color's 16.16 fixed point.
func chromaTerms(cb, cr uint8) (int32, int32, int32) {
	cb1 := int32(cb) - 128
	cr1 := int32(cr) - 128
	return 91881 * cr1, -22554*cb1 - 46802*cr1, 116130 * cb1
}

// clampFixed converts a 16.16 fixed-point channel to uint8, clamping to [0, 255].
func clampFixed(v int32) uint8 {
	if uint32(v)&0xff000000 == 0 {
		return uint8(v >> 16)
	}
	return uint8(^(v >> 31))
}
