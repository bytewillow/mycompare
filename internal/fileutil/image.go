package fileutil

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"

	"golang.org/x/image/bmp"
	"golang.org/x/image/webp"
)

// ReadBytes reads a whole file and also returns its size, so a caller
// decoding it (an image, say) doesn't need a second stat.
func ReadBytes(path string) ([]byte, int64, error) {
	if path == "" {
		return nil, 0, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	return data, int64(len(data)), nil
}

// decodeAny decodes PNG, JPEG, GIF, BMP or WebP data into an image.Image,
// trying formats image.Decode's registry doesn't cover by default.
func decodeAny(data []byte) (image.Image, error) {
	// image.Decode covers PNG, JPEG and GIF once their packages are
	// imported for side effects (image/png, image/jpeg, image/gif).
	if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		return img, nil
	}
	if img, err := bmp.Decode(bytes.NewReader(data)); err == nil {
		return img, nil
	}
	if img, err := webp.Decode(bytes.NewReader(data)); err == nil {
		return img, nil
	}
	// Try each decoder once more for its actual error, since the
	// image.Decode above swallowed whichever one almost matched.
	if _, err := png.Decode(bytes.NewReader(data)); err == nil {
		return png.Decode(bytes.NewReader(data))
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
		return jpeg.Decode(bytes.NewReader(data))
	}
	if _, err := gif.Decode(bytes.NewReader(data)); err == nil {
		return gif.Decode(bytes.NewReader(data))
	}
	_, _, err := image.Decode(bytes.NewReader(data))
	return nil, err
}

// PixelDiff decodes the two images at left and right and builds an
// image.RGBA the same size as them: red (with an alpha proportional to
// how different the pixel is) where they differ, transparent where they
// match. It also returns the percentage of pixels that differ. The two
// images must be the same size; callers check that first (a resize-aware
// comparison is out of scope).
func PixelDiff(left, right string) (*image.RGBA, float64, error) {
	ld, _, err := ReadBytes(left)
	if err != nil {
		return nil, 0, err
	}
	rd, _, err := ReadBytes(right)
	if err != nil {
		return nil, 0, err
	}
	limg, err := decodeAny(ld)
	if err != nil {
		return nil, 0, err
	}
	rimg, err := decodeAny(rd)
	if err != nil {
		return nil, 0, err
	}
	bounds := limg.Bounds()
	out := image.NewRGBA(bounds)
	var diff, total int
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			total++
			lr, lg, lb, la := limg.At(x, y).RGBA()
			rr, rg, rb, ra := rimg.At(x, y).RGBA()
			if lr == rr && lg == rg && lb == rb && la == ra {
				continue
			}
			diff++
			d := channelDiff(lr, rr) + channelDiff(lg, rg) + channelDiff(lb, rb)
			alpha := uint8(min(255, 80+d/3))
			out.Set(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: alpha})
		}
	}
	pct := 0.0
	if total > 0 {
		pct = float64(diff) * 100 / float64(total)
	}
	return out, pct, nil
}

func channelDiff(a, b uint32) int {
	// RGBA() returns 16-bit-scaled values; bring the difference back to
	// roughly an 8-bit range for a readable alpha.
	d := int(a>>8) - int(b>>8)
	if d < 0 {
		d = -d
	}
	return d
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
