package imaging

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodeJPEG(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("результат не JPEG: %v", err)
	}
	return img
}

func TestAvatar_CropsCenterToSquare(t *testing.T) {
	// 300×100: слева и справа красные полосы по 100 px, в центре — синий квадрат
	src := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 300; x++ {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 100 && x < 200 {
				c = color.RGBA{0, 0, 255, 255}
			}
			src.Set(x, y, c)
		}
	}
	out, err := Avatar(bytes.NewReader(encodePNG(t, src)))
	if err != nil {
		t.Fatal(err)
	}
	img := decodeJPEG(t, out)
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 100 {
		t.Fatalf("размер %v, ожидали 100×100", b.Size())
	}
	r, _, bl, _ := img.At(50, 50).RGBA()
	if bl>>8 < 200 || r>>8 > 60 {
		t.Errorf("в центре не синий: обрезка не по центру (r=%d b=%d)", r>>8, bl>>8)
	}
}

func TestAvatar_LargeNoisyImageFitsLimit(t *testing.T) {
	// шум плохо сжимается — проверяем, что цикл качества и размера доводит до 500 КБ
	src := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	rnd := rand.New(rand.NewSource(1))
	rnd.Read(src.Pix)
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	out, err := Avatar(bytes.NewReader(encodePNG(t, src)))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > MaxAvatarBytes {
		t.Fatalf("результат %d байт, больше 500 КБ", len(out))
	}
	b := decodeJPEG(t, out).Bounds()
	if b.Dx() != b.Dy() || b.Dx() > maxSide {
		t.Errorf("размер %v: ожидали квадрат не больше %d", b.Size(), maxSide)
	}
}

func TestAvatar_TransparentBecomesWhite(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 50, 50)) // полностью прозрачный
	out, err := Avatar(bytes.NewReader(encodePNG(t, src)))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decodeJPEG(t, out).At(25, 25).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("прозрачное стало (%d,%d,%d), ожидали белый", r>>8, g>>8, b>>8)
	}
}

func TestAvatar_NotAnImage(t *testing.T) {
	if _, err := Avatar(bytes.NewReader([]byte("definitely not an image"))); err != ErrDecode {
		t.Fatalf("ожидали ErrDecode, получили %v", err)
	}
}
