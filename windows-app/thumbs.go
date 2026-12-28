package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"os"
	"runtime"
	"sync"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
)

const thumbSize = 640

type thumbCache struct {
	mu   sync.Mutex
	data map[string][]byte
	sem  chan struct{}
}

func newThumbCache() *thumbCache {
	return &thumbCache{data: map[string][]byte{}, sem: make(chan struct{}, max(1, runtime.NumCPU()-1))}
}

func (c *thumbCache) get(path string, orientation int) ([]byte, error) {
	c.mu.Lock()
	b, ok := c.data[path]
	c.mu.Unlock()
	if ok {
		return b, nil
	}
	c.sem <- struct{}{}
	defer func() { <-c.sem }()
	b, err := renderJPEG(path, orientation, thumbSize)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.data[path] = b
	c.mu.Unlock()
	return b, nil
}

func (c *thumbCache) clear() {
	c.mu.Lock()
	c.data = map[string][]byte{}
	c.mu.Unlock()
}

func renderJPEG(path string, orientation, size int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	scale := min(1, float64(size)/float64(max(b.Dx(), b.Dy())))
	small := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, orient(small, orientation), &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// orient applies an EXIF orientation value.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}
