package provider

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestModelImageResizesOutboundCopyAndPreservesAlpha(t *testing.T) {
	original := image.NewNRGBA(image.Rect(0, 0, modelImageMaxSide+128, 2))
	original.SetNRGBA(0, 0, color.NRGBA{R: 220, A: 128})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, original); err != nil {
		t.Fatal(err)
	}
	saved := bytes.Clone(encoded.Bytes())
	data, mime, err := modelImage(encoded.Bytes(), "image/png")
	if err != nil || mime != "image/png" {
		t.Fatalf("Resize: %s %v", mime, err)
	}
	resized, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if resized.Bounds().Dx() != modelImageMaxSide || resized.Bounds().Dy() != 1 {
		t.Fatalf("Unexpected image size: %v", resized.Bounds())
	}
	if _, _, _, alpha := resized.At(0, 0).RGBA(); alpha == 0xffff {
		t.Fatal("Image lost transparency")
	}
	if !bytes.Equal(saved, encoded.Bytes()) {
		t.Fatal("Original image was modified")
	}
}

func TestModelImageChecksPixelBudgetBeforeDecoding(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	binary.BigEndian.PutUint32(data[16:20], 10000)
	binary.BigEndian.PutUint32(data[20:24], 10000)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	if _, _, err := modelImage(data, "image/png"); err == nil {
		t.Fatal("Accepted oversized decode")
	}
}

func TestResizedJPEGKeepsEXIFOrientation(t *testing.T) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, modelImageMaxSide+128, 2)), nil); err != nil {
		t.Fatal(err)
	}
	// Little-endian TIFF with one SHORT orientation entry (rotate clockwise).
	exif := []byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	data := append([]byte{0xff, 0xd8, 0xff, 0xe1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	data = append(data, encoded.Bytes()[2:]...)
	if jpegOrientation(data) != 6 {
		t.Fatal("Missing EXIF orientation")
	}
	resized, _, err := modelImage(data, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(resized))
	if err != nil || config.Width != 1 || config.Height != modelImageMaxSide {
		t.Fatalf("Photo was rotated incorrectly: %+v %v", config, err)
	}
}
