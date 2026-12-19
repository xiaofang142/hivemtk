package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestDecodeImageDimensionsReadsPNGHeader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	width, height, err := decodeImageDimensions(&buf)
	if err != nil {
		t.Fatalf("decode dimensions: %v", err)
	}
	if width != 320 || height != 180 {
		t.Fatalf("got %dx%d, want 320x180", width, height)
	}
	if _, _, err := decodeImageDimensions(bytes.NewReader([]byte("not an image"))); err == nil {
		t.Fatal("expected error for invalid image data")
	}
}
