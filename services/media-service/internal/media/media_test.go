package media

import (
	"testing"

	"github.com/google/uuid"
)

func TestDetect(t *testing.T) {
	cases := map[string]string{
		"image/jpeg": TypeImage, "image/png": TypeImage, "image/webp": TypeImage,
		"video/mp4": TypeVideo, "video/webm": TypeVideo,
	}
	for ct, want := range cases {
		k, ok := Detect(ct)
		if !ok || k.FileType != want {
			t.Errorf("Detect(%q) = %+v, %v; ожидали %s", ct, k, ok, want)
		}
	}
	for _, ct := range []string{"image/gif", "text/plain; charset=utf-8", "application/pdf", "image/svg+xml", ""} {
		if _, ok := Detect(ct); ok {
			t.Errorf("Detect(%q) разрешил запрещённый формат", ct)
		}
	}
	if k, _ := Detect("video/mp4"); k.MaxSize != MaxVideoSize {
		t.Error("для видео должен быть лимит MaxVideoSize")
	}
}

func TestObjectKeyAndURL(t *testing.T) {
	owner, id := uuid.New(), uuid.New()
	if got := ObjectKey(owner, id, ".png"); got != "media/"+owner.String()+"/"+id.String()+".png" {
		t.Errorf("ObjectKey = %q", got)
	}
	if got := URL("/api/v1/media", id); got != "/api/v1/media/"+id.String()+"/file" {
		t.Errorf("URL = %q", got)
	}
}

func TestAttached(t *testing.T) {
	p := PurposeAvatar
	if (File{}).Attached() || !(File{Purpose: &p}).Attached() {
		t.Fatal("Attached() работает неверно")
	}
}
