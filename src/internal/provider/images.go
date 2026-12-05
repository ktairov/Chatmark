package provider

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const modelImageMaxSide = 4096
const modelImageMaxPixels = 16_000_000
const decodedImageMaxPixels = 40_000_000

// modelImage prepares an outbound copy; originals in the workspace are unchanged.
// PNG/WebP use lossless PNG output to preserve alpha and screenshot text. Animated
// GIFs are passed through to avoid silently discarding their remaining frames.
func modelImage(data []byte, mime string) ([]byte, string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return data, mime, nil
	} // Preserve provider handling of unknown formats.
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > decodedImageMaxPixels {
		return nil, "", errors.New("Image exceeds the 40 megapixel decoding limit")
	}
	if format == "gif" || (config.Width <= modelImageMaxSide && config.Height <= modelImageMaxSide && int64(config.Width)*int64(config.Height) <= modelImageMaxPixels) {
		return data, mime, nil
	}
	orientation := 1
	if format == "jpeg" {
		orientation = jpegOrientation(data)
	}
	width, height := config.Width, config.Height
	if orientation >= 5 {
		width, height = height, width
	}
	originalWidth, originalHeight := width, height
	if width >= height {
		width, height = modelImageMaxSide, max(1, int(int64(height)*modelImageMaxSide/int64(width)))
	} else {
		width, height = max(1, int(int64(width)*modelImageMaxSide/int64(height))), modelImageMaxSide
	}
	for int64(width)*int64(height) > modelImageMaxPixels {
		width--
		height = max(1, int(int64(originalHeight)*int64(width)/int64(originalWidth)))
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if orientation != 1 {
		source = orientedImage{source: source, orientation: orientation}
	}
	resized := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(resized, resized.Bounds(), source, source.Bounds(), draw.Src, nil)
	var encoded bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&encoded, resized, &jpeg.Options{Quality: 90})
		mime = "image/jpeg"
	} else {
		err = png.Encode(&encoded, resized)
		mime = "image/png"
	}
	if err != nil {
		return nil, "", err
	}
	return encoded.Bytes(), mime, nil
}
