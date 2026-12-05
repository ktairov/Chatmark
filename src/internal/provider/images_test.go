package provider

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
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
