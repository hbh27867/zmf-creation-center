package server

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
)

// scaleToWidth returns a bilinear-scaled copy. It exists so the catalog grid
// can request cheap thumbnails instead of 3 MB 4K stills.
func scaleToWidth(src image.Image, width int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || width <= 0 || width >= sw {
		return src
	}
	height := sh * width / sw
	if height < 1 {
		height = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	// Bilinear sampling with fixed-point weights.
	for y := 0; y < height; y++ {
		fy := (float64(y)+0.5)*float64(sh)/float64(height) - 0.5
		y0 := int(fy)
		if y0 < 0 {
			y0 = 0
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := fy - float64(y0)
		if wy < 0 {
			wy = 0
		}
		for x := 0; x < width; x++ {
			fx := (float64(x)+0.5)*float64(sw)/float64(width) - 0.5
			x0 := int(fx)
			if x0 < 0 {
				x0 = 0
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := fx - float64(x0)
			if wx < 0 {
				wx = 0
			}
			r00, g00, b00, a00 := src.At(b.Min.X+x0, b.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(b.Min.X+x1, b.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(b.Min.X+x0, b.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(b.Min.X+x1, b.Min.Y+y1).RGBA()
			mix := func(v00, v10, v01, v11 uint32) uint8 {
				top := float64(v00)*(1-wx) + float64(v10)*wx
				bottom := float64(v01)*(1-wx) + float64(v11)*wx
				return uint8((top*(1-wy) + bottom*wy) / 257)
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: mix(r00, r10, r01, r11), G: mix(g00, g10, g01, g11),
				B: mix(b00, b10, b01, b11), A: mix(a00, a10, a01, a11),
			})
		}
	}
	return dst
}

func writeJPEGThumb(path string, img image.Image) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 82}); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
