package testutil

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TextImage(lines ...string) []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, textGray(lines)); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func TextJPEG(lines ...string) (data []byte, width, height int) {
	img := textGray(lines)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return out.Bytes(), img.Bounds().Dx(), img.Bounds().Dy()
}

func textGray(lines []string) *image.Gray {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		panic(err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 40, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	defer face.Close()

	lineHeight := face.Metrics().Height.Ceil() + 16
	width := 0
	for _, l := range lines {
		if w := font.MeasureString(face, l).Ceil(); w > width {
			width = w
		}
	}

	const pad = 40
	img := image.NewGray(image.Rect(0, 0, width+2*pad, len(lines)*lineHeight+2*pad))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	d := &font.Drawer{Dst: img, Src: image.NewUniform(color.Black), Face: face}
	for i, l := range lines {
		d.Dot = fixed.P(pad, pad+(i+1)*lineHeight-16)
		d.DrawString(l)
	}
	return img
}
