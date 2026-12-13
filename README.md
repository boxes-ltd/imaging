# Imaging

[![Release](https://img.shields.io/github/v/release/boxes-ltd/imaging)](https://github.com/boxes-ltd/imaging/releases)
[![PkgGoDev](https://pkg.go.dev/badge/github.com/boxes-ltd/imaging)](https://pkg.go.dev/github.com/boxes-ltd/imaging)
[![Build Status](https://github.com/boxes-ltd/imaging/actions/workflows/go.yml/badge.svg)](https://github.com/boxes-ltd/imaging/actions)

Package imaging provides basic image processing functions (resize, rotate, crop, brightness/contrast adjustments, etc.).

All the image processing functions provided by the package accept any image type that implements `image.Image` interface
as an input, and return a new image of `*image.NRGBA` type (32bit RGBA colors, non-premultiplied alpha).

## Changes in this fork

This fork is maintained: dependencies stay current, security fixes land, and every release is listed in the
[full changelog](CHANGELOG.md).

- Go 1.26 from version 1.8.0 onwards
- Latest `golang.org/x/image`
- Decode support for WebP via `golang.org/x/image/webp`, with `AutoOrientation` reading its EXIF orientation
- A panic on an operation's worker goroutines, for example in an `AdjustFunc` callback, reaches the caller as an
  error, where it can be recovered, instead of crashing the program
- Security fixes for CVE-2023-36308 and for the `golang.org/x/image` advisories reachable through `Decode`
- Bug fixes for `Overlay` on transparent backgrounds, and for a goroutine `Decode` leaked when decoding panicked
- A behavioural change: `Paste` and `PasteCenter` keep the background's size when the pasted image is larger

### Performance

Every operation returns exactly the same pixels as the original repository's latest code, on amd64 at the default
`GOAMD64` level, checked by `TestPins`, with three exceptions: the `Paste` and `Overlay` changes above, which also
apply to `PasteCenter` and `OverlayCenter`; a resize filter with an infinite or enormous `Support`, which no longer
returns a transparent image; and a `Resize` that widens a long way while shortening, such as 16x4096 to 4096x16,
which now filters columns first to save memory. Each figure in the table is from `benchstat` against the code before
the change in its row, so two figures for the same operation compound.

| Operation | Faster by | Change |
|-----------|-----------|--------|
| Resize | 3-8% for most resizes, then 16-28% for Lanczos and cubic, 30% for nearest-neighbour upscales | [#30][30], [#32][32] |
| Fill | 13-45%, with 13-51% less memory | [#32][32] |
| Blur | 7-12% | [#34][34] |
| Sharpen | 10-11%, with a third less memory for NRGBA sources | [#34][34] |
| Convolve | 12-38%, then 22-40% | [#30][30], [#34][34] |
| AdjustSaturation | 21-27%, then 25-31% | [#30][30], [#35][35] |
| AdjustHue | 21-27%, then 36-43% (90% for paletted images) | [#30][30], [#35][35] |
| Grayscale, AdjustContrast, AdjustBrightness, AdjustGamma, AdjustSigmoid | 7-10% | [#35][35] |
| Invert | 19-35% | [#35][35] |
| Histogram | 10-12%, then 13-29% | [#30][30], [#35][35] |
| Rotate270, Transverse | 35% | [#36][36] |
| FlipH, Rotate180 | 20% | [#36][36] |
| Transpose, Rotate90 | 11-17% | [#36][36] |
| Rotate | 13-18% | [#36][36] |
| Paste | 14% | [#36][36] |
| Overlay | 20% | [#36][36] |
| JPEG encoding of translucent images | 25%, with 17 allocations instead of about one per pixel | [#31][31] |
| Decode with `AutoOrientation`, from a seekable reader | 3-16% | [#31][31] |

Lanczos and cubic downscales use 5-11% more memory. Across the whole benchmark suite, the scanning and parallelism
work made operations 15.5% faster on average, and the resize work 8.7%.

[30]: https://github.com/boxes-ltd/imaging/pull/30
[31]: https://github.com/boxes-ltd/imaging/pull/31
[32]: https://github.com/boxes-ltd/imaging/pull/32
[34]: https://github.com/boxes-ltd/imaging/pull/34
[35]: https://github.com/boxes-ltd/imaging/pull/35
[36]: https://github.com/boxes-ltd/imaging/pull/36

## Installation

    go get -u github.com/boxes-ltd/imaging

## Documentation

https://pkg.go.dev/github.com/boxes-ltd/imaging

## Usage examples

A few usage examples can be found below. See the documentation for the full list of supported functions.

### Image resizing

```go
// Resize srcImage to size = 128x128px using the Lanczos filter.
dstImage128 := imaging.Resize(srcImage, 128, 128, imaging.Lanczos)

// Resize srcImage to width = 800px preserving the aspect ratio.
dstImage800 := imaging.Resize(srcImage, 800, 0, imaging.Lanczos)

// Scale down srcImage to fit the 800x600px bounding box.
dstImageFit := imaging.Fit(srcImage, 800, 600, imaging.Lanczos)

// Resize and crop the srcImage to fill the 100x100px area.
dstImageFill := imaging.Fill(srcImage, 100, 100, imaging.Center, imaging.Lanczos)
```

Imaging supports image resizing using various resampling filters. The most notable ones:
- `Lanczos` - A high-quality resampling filter for photographic images yielding sharp results.
- `CatmullRom` - A sharp cubic filter that is faster than Lanczos filter while providing similar results.
- `MitchellNetravali` - A cubic filter that produces smoother results with less ringing artifacts than CatmullRom.
- `Linear` - Bilinear resampling filter, produces smooth output. Faster than cubic filters.
- `Box` - Simple and fast averaging filter appropriate for downscaling. When upscaling it's similar to NearestNeighbor.
- `NearestNeighbor` - Fastest resampling filter, no antialiasing.

The full list of supported filters:  NearestNeighbor, Box, Linear, Hermite, MitchellNetravali, CatmullRom, BSpline, Gaussian, Lanczos, Hann, Hamming, Blackman, Bartlett, Welch, Cosine. Custom filters can be created using ResampleFilter struct.

**Resampling filters comparison**

Original image:

![srcImage](testdata/branches.png)

The same image resized from 600x400px to 150x100px using different resampling filters.
From faster (lower quality) to slower (higher quality):

Filter                    | Resize result
--------------------------|---------------------------------------------
`imaging.NearestNeighbor` | ![dstImage](testdata/out_resize_nearest.png)
`imaging.Linear`          | ![dstImage](testdata/out_resize_linear.png)
`imaging.CatmullRom`      | ![dstImage](testdata/out_resize_catrom.png)
`imaging.Lanczos`         | ![dstImage](testdata/out_resize_lanczos.png)


### Gaussian Blur

```go
dstImage := imaging.Blur(srcImage, 0.5)
```

Sigma parameter allows to control the strength of the blurring effect.

Original image                     | Sigma = 0.5                            | Sigma = 1.5
-----------------------------------|----------------------------------------|---------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_blur_0.5.png) | ![dstImage](testdata/out_blur_1.5.png)

### Sharpening

```go
dstImage := imaging.Sharpen(srcImage, 0.5)
```

`Sharpen` uses gaussian function internally. Sigma parameter allows to control the strength of the sharpening effect.

Original image                     | Sigma = 0.5                               | Sigma = 1.5
-----------------------------------|-------------------------------------------|------------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_sharpen_0.5.png) | ![dstImage](testdata/out_sharpen_1.5.png)

### Gamma correction

```go
dstImage := imaging.AdjustGamma(srcImage, 0.75)
```

Original image                     | Gamma = 0.75                             | Gamma = 1.25
-----------------------------------|------------------------------------------|-----------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_gamma_0.75.png) | ![dstImage](testdata/out_gamma_1.25.png)

### Contrast adjustment

```go
dstImage := imaging.AdjustContrast(srcImage, 20)
```

Original image                     | Contrast = 15                              | Contrast = -15
-----------------------------------|--------------------------------------------|-------------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_contrast_p15.png) | ![dstImage](testdata/out_contrast_m15.png)

### Brightness adjustment

```go
dstImage := imaging.AdjustBrightness(srcImage, 20)
```

Original image                     | Brightness = 10                              | Brightness = -10
-----------------------------------|----------------------------------------------|---------------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_brightness_p10.png) | ![dstImage](testdata/out_brightness_m10.png)

### Saturation adjustment

```go
dstImage := imaging.AdjustSaturation(srcImage, 20)
```

Original image                     | Saturation = 30                              | Saturation = -30
-----------------------------------|----------------------------------------------|---------------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_saturation_p30.png) | ![dstImage](testdata/out_saturation_m30.png)

### Hue adjustment

```go
dstImage := imaging.AdjustHue(srcImage, 20)
```

Original image                     | Hue = 60                                     | Hue = -60
-----------------------------------|----------------------------------------------|---------------------------------------------
![srcImage](testdata/flowers_small.png) | ![dstImage](testdata/out_hue_p60.png) | ![dstImage](testdata/out_hue_m60.png)

## FAQ

### Incorrect image orientation after processing (e.g. an image appears rotated after resizing)

Most probably, the given image contains the EXIF orientation tag.
The standard `image/*` packages do not support loading and saving
this kind of information. To fix the issue, try opening images with
the `AutoOrientation` decode option. If this option is set to `true`,
the image orientation is changed after decoding, according to the
orientation tag (if present). Here's the example:

```go
img, err := imaging.Open("test.jpg", imaging.AutoOrientation(true))
```

### What's the difference between `imaging` and `gift` packages?

[imaging](https://github.com/boxes-ltd/imaging)
is designed to be a lightweight and simple image manipulation package.
It provides basic image processing functions and a few helper functions
such as `Open` and `Save`. It consistently returns *image.NRGBA image 
type (8 bits per channel, RGBA).

[gift](https://github.com/boxes-ltd/gift)
supports more advanced image processing, for example, sRGB/Linear color
space conversions. It also supports different output image types
(e.g. 16 bits per channel) and provides easy-to-use API for chaining
multiple processing steps together.

## Example code

```go
package main

import (
	"image"
	"image/color"
	"log"

	"github.com/boxes-ltd/imaging"
)

func main() {
	// Open a test image.
	src, err := imaging.Open("testdata/flowers.png")
	if err != nil {
		log.Fatalf("failed to open image: %v", err)
	}

	// Crop the original image to 300x300px size using the center anchor.
	src = imaging.CropAnchor(src, 300, 300, imaging.Center)

	// Resize the cropped image to width = 200px preserving the aspect ratio.
	src = imaging.Resize(src, 200, 0, imaging.Lanczos)

	// Create a blurred version of the image.
	img1 := imaging.Blur(src, 5)

	// Create a grayscale version of the image with higher contrast and sharpness.
	img2 := imaging.Grayscale(src)
	img2 = imaging.AdjustContrast(img2, 20)
	img2 = imaging.Sharpen(img2, 2)

	// Create an inverted version of the image.
	img3 := imaging.Invert(src)

	// Create an embossed version of the image using a convolution filter.
	img4 := imaging.Convolve3x3(
		src,
		[9]float64{
			-1, -1, 0,
			-1, 1, 1,
			0, 1, 1,
		},
		nil,
	)

	// Create a new image and paste the four produced images into it.
	dst := imaging.New(400, 400, color.NRGBA{0, 0, 0, 0})
	dst = imaging.Paste(dst, img1, image.Pt(0, 0))
	dst = imaging.Paste(dst, img2, image.Pt(0, 200))
	dst = imaging.Paste(dst, img3, image.Pt(200, 0))
	dst = imaging.Paste(dst, img4, image.Pt(200, 200))

	// Save the resulting image as JPEG.
	err = imaging.Save(dst, "testdata/out_example.jpg")
	if err != nil {
		log.Fatalf("failed to save image: %v", err)
	}
}
```

Output:

![dstImage](testdata/out_example.jpg)
