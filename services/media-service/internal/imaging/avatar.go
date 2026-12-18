// Package imaging — обработка аватара по требованиям:
// обрезка по центру до квадрата 1:1 и сжатие до размера не более 500 КБ.
package imaging

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // регистрирует декодер PNG для image.Decode
	"io"

	_ "golang.org/x/image/webp" // регистрирует декодер WebP
)

const (
	MaxAvatarBytes = 500 << 10 // 500 КБ — требование
	maxSide        = 1024      // больше аватару не нужно
	minSide        = 64        // меньше уже бессмысленно
)

var (
	ErrDecode   = errors.New("cannot decode image")
	ErrTooLarge = errors.New("cannot compress avatar to 500 KB")
)

// Avatar читает JPEG/PNG/WebP и возвращает квадратный JPEG не больше 500 КБ.
// Сначала понижаем качество JPEG; если не помогло — уменьшаем сторону на четверть.
// Прозрачные области (PNG, WebP) становятся белыми: JPEG не умеет прозрачность.
func Avatar(r io.Reader) ([]byte, error) {
	src, _, err := image.Decode(r)
	if err != nil {
		return nil, ErrDecode
	}

	crop := centerSquare(src.Bounds())
	side := min(crop.Dx(), maxSide)
	if side < 1 {
		return nil, ErrDecode
	}
	img := resize(src, crop, side) // один раз из оригинала, дальше — из уже уменьшенного

	for {
		for _, q := range []int{90, 80, 70, 60, 50} {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
				return nil, err
			}
			if buf.Len() <= MaxAvatarBytes {
				return buf.Bytes(), nil
			}
		}
		side = side * 3 / 4
		if side < minSide {
			return nil, ErrTooLarge
		}
		img = resize(img, img.Bounds(), side)
	}
}

// centerSquare — наибольший квадрат в центре прямоугольника.
func centerSquare(b image.Rectangle) image.Rectangle {
	s := min(b.Dx(), b.Dy())
	x0 := b.Min.X + (b.Dx()-s)/2
	y0 := b.Min.Y + (b.Dy()-s)/2
	return image.Rect(x0, y0, x0+s, y0+s)
}

// resize сжимает квадрат rect из src до side×side усреднением по площади
// (каждый пиксель результата — среднее всех исходных пикселей, которые в него попали)
// и кладёт результат на белый фон.
func resize(src image.Image, rect image.Rectangle, side int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	s := rect.Dx()
	for dy := 0; dy < side; dy++ {
		y0 := rect.Min.Y + dy*s/side
		y1 := max(rect.Min.Y+(dy+1)*s/side, y0+1)
		for dx := 0; dx < side; dx++ {
			x0 := rect.Min.X + dx*s/side
			x1 := max(rect.Min.X+(dx+1)*s/side, x0+1)

			var r, g, b, a, n uint64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					cr, cg, cb, ca := src.At(x, y).RGBA() // 16 бит, с предумножением на альфу
					r, g, b, a = r+uint64(cr), g+uint64(cg), b+uint64(cb), a+uint64(ca)
					n++
				}
			}
			r, g, b, a = r/n, g/n, b/n, a/n
			// поверх белого: цвет + белый × (1 − альфа)
			white := 0xffff - a
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8((r + white) >> 8),
				G: uint8((g + white) >> 8),
				B: uint8((b + white) >> 8),
				A: 0xff,
			})
		}
	}
	return dst
}
