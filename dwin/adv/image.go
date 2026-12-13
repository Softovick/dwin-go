package adv

import (
	"fmt"
	"image"
)

// ImageLimitFor maps the project's image_limit name to the per-image byte limit.
func ImageLimitFor(name string) (int, error) {
	switch name {
	case "", "t5l1":
		return JPEGLimitT5L1, nil
	case "t5l2":
		return JPEGLimitT5L2, nil
	}
	return 0, fmt.Errorf("unknown image limit %q; use t5l1 or t5l2", name)
}

// encodeOptimised encodes a baseline JPEG and, when needed, steps quality down to fit
// maxBytes. allowShrink additionally resizes the raster for icon libraries; backgrounds
// must keep the canvas size, so they only lower quality.
func encodeOptimised(img image.Image, quality, maxBytes, minQuality int, allowShrink bool) ([]byte, error) {
	q := quality
	if q < 1 {
		q = 1
	}
	if q > 100 {
		q = 100
	}
	floor := minQuality
	if floor < 1 {
		floor = 1
	}
	if floor > q {
		floor = q
	}
	for {
		data, err := EncodeJPEG(img, q)
		if err != nil {
			return nil, err
		}
		if len(data) <= maxBytes {
			return data, nil
		}
		if q > floor {
			q -= 5
			if q < floor {
				q = floor
			}
			continue
		}
		if !allowShrink {
			return nil, fmt.Errorf("JPEG is %d bytes at quality %d, limit %d; "+
				"lower jpeg_quality, shrink the art or use image_limit: t5l2",
				len(data), q, maxBytes)
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		if w <= 16 || h <= 16 {
			return nil, fmt.Errorf("JPEG still %d bytes at %dx%d, limit %d", len(data), w, h, maxBytes)
		}
		img = resize(img, image.Pt(max(1, w*9/10), max(1, h*9/10)))
		q = quality
	}
}
