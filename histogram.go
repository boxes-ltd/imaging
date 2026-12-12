package imaging

import (
	"image"
	"sync"
)

// Histogram returns a normalized histogram of an image.
//
// Resulting histogram is represented as an array of 256 floats, where
// histogram[i] is a probability of a pixel being of a particular luminance i.
func Histogram(img image.Image) [256]float64 {
	var mu sync.Mutex
	var histogram [256]float64
	var total float64

	src := newScanner(img)
	if src.w == 0 || src.h == 0 {
		return histogram
	}

	parallel(0, src.h, func(q *indices) {
		var tmpHistogram [256]float64
		var tmpTotal float64
		scanLine := make([]uint8, src.w*4)
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			src.scan(0, y, src.w, y+1, scanLine)
			i := 0
			for range src.w {
				s := scanLine[i : i+3 : i+3]
				r := s[0]
				g := s[1]
				b := s[2]
				lum := 0.299*float32(r) + 0.587*float32(g) + 0.114*float32(b)
				tmpHistogram[int(lum+0.5)]++
				tmpTotal++
				i += 4
			}
		}
		mu.Lock()
		for i, c := range tmpHistogram {
			histogram[i] += c
		}
		total += tmpTotal
		mu.Unlock()
	})

	for i := range histogram {
		histogram[i] /= total
	}
	return histogram
}
