package avatar

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	_ "image/png"
)

const (
	MaxSide     = 256
	JPEGQuality = 80
	MaxInput    = 2_000_000
)

func Compress(raw []byte) ([]byte, string, error) {
	if len(raw) == 0 || len(raw) > MaxInput {
		return nil, "", fmt.Errorf("картинка слишком большая")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		if g, gifErr := gif.Decode(bytes.NewReader(raw)); gifErr == nil {
			img = g
		} else {
			return nil, "", fmt.Errorf("нужна картинка")
		}
	}
	fitted := fit(img, MaxSide)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, fitted, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, "", fmt.Errorf("не удалось сжать картинку")
	}
	return out.Bytes(), "image/jpeg", nil
}

func fit(src image.Image, max int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	if w <= max && h <= max {
		return src
	}
	nw, nh := w, h
	if w >= h {
		nw = max
		nh = h * max / w
	} else {
		nh = max
		nw = w * max / h
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*h/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*w/nw
			dst.Set(x, y, color.RGBAModel.Convert(src.At(sx, sy)))
		}
	}
	return dst
}
