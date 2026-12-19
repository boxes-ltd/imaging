# Changelog

All notable changes to this fork are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Versions up to 1.6.2 are the original
`disintegration/imaging` releases.

## [Unreleased]

### Fixed

- `New` now panics in `image.NewNRGBA` for every fill colour when the pixel buffer size overflows `int`.
  Previously a non-transparent fill could return an image with an empty pixel buffer and huge bounds
  ([#43](https://github.com/boxes-ltd/imaging/issues/43)).

## [1.8.1] - 2026-12-13

### Changed

- The exact-output pins cover arm64 as well as amd64, and CI also tests on macOS arm64
  ([#42](https://github.com/boxes-ltd/imaging/pull/42)).
- The golden-image tests allow for fused multiply-add on amd64 builds at `GOAMD64=v3` and above, as they already did
  on other architectures ([#41](https://github.com/boxes-ltd/imaging/pull/41)).

### Fixed

- `Fill` and `Thumbnail` on a source under 100px on a side compute only the part they keep, instead of resizing the
  whole source to cover the target first. A thin image cost hundreds of megabytes or more: 1x99 to 1000x1000
  allocated about 400 MB, and a 1x1000000 image would have needed terabytes. The pixels are unchanged
  ([#54](https://github.com/boxes-ltd/imaging/issues/54)).
- A resize filter whose `Support` reaches past the source no longer sizes its weights by that reach, which allocated
  memory in proportion to it ([#54](https://github.com/boxes-ltd/imaging/issues/54)). A `Support` that is infinite or
  beyond about 9.2e18 now resamples like one covering the source, where it returned a transparent image
  ([#55](https://github.com/boxes-ltd/imaging/issues/55)); NaN still does.
- `Resize` and `Fit` on a long, thin source build their filter weights in chunks of about 8 MB instead of all at
  once. Fitting a 39 KB 1x10000000 PNG into 800x600 held about 520 MB at once and now peaks at about 16 MB. The
  pixels are unchanged ([#54](https://github.com/boxes-ltd/imaging/issues/54)).
- `Resize` to a shape that widens a long way while shortening, such as 16x4096 to 4096x16 or a 1-pixel-wide image
  to 800x600, filters columns before rows. Rows first built an intermediate image as wide as the output and as tall
  as the source, 311 MB at peak for a 1x100000 image. Those resizes' pixels change by up to a few levels, and
  neither order is closer to an exact resize in general. `Fit`, `Fill`, `Thumbnail` and every other `Resize` keep
  their order and their pixels ([#54](https://github.com/boxes-ltd/imaging/issues/54)).
- `Save` no longer empties an existing file when the encoder rejects the image before writing anything, as PNG and
  TIFF do an empty image and JPEG and GIF one with a side of 65536 or more. It still opens the file first, so a path
  it can't write fails at once, but empties the file only on the first write. An upload could reach this: a 54-byte
  0x0 BMP decodes without error ([#52](https://github.com/boxes-ltd/imaging/issues/52)).
- `AutoOrientation`'s documentation says that a WebP is read on past its image to the EXIF chunk, and how to bound
  the wait when a truncated file arrives on a stream that stays open, with examples for a download and an upload
  ([#49](https://github.com/boxes-ltd/imaging/issues/49)).

## [1.8.0] - 2026-12-13

### Added

- `Decode` and `Open` read WebP, through `golang.org/x/image/webp`, and `AutoOrientation` reads a WebP's EXIF
  orientation. WebP can't be encoded ([#39](https://github.com/boxes-ltd/imaging/pull/39)).

### Changed

- Go 1.26 is the minimum, raised from 1.24, as `golang.org/x/image` v0.49.0 requires it
  ([#27](https://github.com/boxes-ltd/imaging/pull/27)).
- `Paste` and `PasteCenter` keep the background's size when the pasted image covers it and is larger. They returned
  the pasted image whole, at its own size, ignoring the position
  ([#37](https://github.com/boxes-ltd/imaging/pull/37)).
- Most operations are faster, with the same output on amd64 at the default `GOAMD64` level; see
  [Performance](README.md#performance)
  ([#30](https://github.com/boxes-ltd/imaging/pull/30) to [#36](https://github.com/boxes-ltd/imaging/pull/36)).

### Fixed

- A panic on an operation's worker goroutines, for example in an `AdjustFunc` callback, reaches the caller as an
  error that includes the panic value and the stack, where it can be recovered. It crashed the program
  ([#33](https://github.com/boxes-ltd/imaging/pull/33)).
- `Decode` with `AutoOrientation` no longer leaks a goroutine when the reader or decoder panics
  ([#33](https://github.com/boxes-ltd/imaging/pull/33)).
- `Overlay` leaves a transparent background pixel's colour as it is where the overlay is also transparent or the
  opacity is 0 ([#38](https://github.com/boxes-ltd/imaging/pull/38)).

### Security

- `golang.org/x/image` v0.49.0 closes the advisories reachable through `Decode` in v0.36.0, including TIFF
  out-of-memory and BMP panics ([#27](https://github.com/boxes-ltd/imaging/pull/27)).

## [1.7.5] - 2026-02-28

### Changed

- `golang.org/x/image` updated to v0.36.0.

## [1.7.4] - 2026-01-14

### Changed

- `golang.org/x/image` updated to v0.35.0.

## [1.7.3] - 2025-12-17

### Changed

- `golang.org/x/image` updated to v0.34.0.

## [1.7.2] - 2025-11-13

### Changed

- `golang.org/x/image` updated to v0.33.0.

## [1.7.1] - 2025-10-09

### Changed

- `golang.org/x/image` updated to v0.32.0.

## [1.7.0] - 2025-09-11

### Changed

- Go 1.24 is the minimum, raised from 1.23.
- `golang.org/x/image` updated to v0.31.0.

## [1.6.12] - 2025-08-23

### Changed

- `golang.org/x/image` updated to v0.30.0.

## [1.6.11] - 2025-07-12

### Changed

- `golang.org/x/image` updated to v0.29.0.

## [1.6.10] - 2025-06-06

### Changed

- `golang.org/x/image` updated to v0.28.0.

## [1.6.9] - 2025-05-07

### Changed

- `golang.org/x/image` updated to v0.27.0.

## [1.6.8] - 2025-04-08

### Changed

- `golang.org/x/image` updated to v0.26.0.

## [1.6.7] - 2025-03-06

### Changed

- `golang.org/x/image` updated to v0.25.0, and Go 1.23 is the minimum, raised from 1.21.

## [1.6.6] - 2025-02-06

### Changed

- `golang.org/x/image` updated to v0.24.0.

## [1.6.5] - 2024-12-05

### Changed

- `golang.org/x/image` updated to v0.23.0, and the minimum Go version lowered to 1.21, from 1.22.4.

## [1.6.4] - 2024-11-23

### Changed

- `golang.org/x/image` updated to v0.22.0.

## [1.6.3] - 2024-07-06

The fork's first release, built from the original's unreleased main branch.

### Added

- `AdjustHue` ([disintegration/imaging#130](https://github.com/disintegration/imaging/pull/130)).
- `SetMaxProcs`, to limit how many goroutines an operation uses
  ([disintegration/imaging#123](https://github.com/disintegration/imaging/pull/123)).

### Changed

- Go 1.22.4 is the minimum, and `golang.org/x/image` is updated to v0.18.0.
- `Paste` skips the work when the result is a plain copy
  ([disintegration/imaging#109](https://github.com/disintegration/imaging/pull/109)). For a pasted image larger than
  the background, this returned the pasted image at its own size, fixed in 1.8.0.

### Security

- CVE-2023-36308: a crafted TIFF whose pixels index past the end of its palette made operations on it panic. The
  palette is padded to 256 entries, so those pixels read as transparent black.

[Unreleased]: https://github.com/boxes-ltd/imaging/compare/v1.8.1...HEAD
[1.8.1]: https://github.com/boxes-ltd/imaging/compare/v1.8.0...v1.8.1
[1.8.0]: https://github.com/boxes-ltd/imaging/compare/v1.7.5...v1.8.0
[1.7.5]: https://github.com/boxes-ltd/imaging/compare/v1.7.4...v1.7.5
[1.7.4]: https://github.com/boxes-ltd/imaging/compare/v1.7.3...v1.7.4
[1.7.3]: https://github.com/boxes-ltd/imaging/compare/v1.7.2...v1.7.3
[1.7.2]: https://github.com/boxes-ltd/imaging/compare/v1.7.1...v1.7.2
[1.7.1]: https://github.com/boxes-ltd/imaging/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/boxes-ltd/imaging/compare/v1.6.12...v1.7.0
[1.6.12]: https://github.com/boxes-ltd/imaging/compare/v1.6.11...v1.6.12
[1.6.11]: https://github.com/boxes-ltd/imaging/compare/v1.6.10...v1.6.11
[1.6.10]: https://github.com/boxes-ltd/imaging/compare/v1.6.9...v1.6.10
[1.6.9]: https://github.com/boxes-ltd/imaging/compare/v1.6.8...v1.6.9
[1.6.8]: https://github.com/boxes-ltd/imaging/compare/v1.6.7...v1.6.8
[1.6.7]: https://github.com/boxes-ltd/imaging/compare/v1.6.6...v1.6.7
[1.6.6]: https://github.com/boxes-ltd/imaging/compare/v1.6.5...v1.6.6
[1.6.5]: https://github.com/boxes-ltd/imaging/compare/v1.6.4...v1.6.5
[1.6.4]: https://github.com/boxes-ltd/imaging/compare/v1.6.3...v1.6.4
[1.6.3]: https://github.com/boxes-ltd/imaging/compare/v1.6.2...v1.6.3
