package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"media_service/internal/httpx"
	"media_service/internal/media"
	"media_service/internal/reqctx"

	"github.com/google/uuid"
)

const base = "/api/v1/media"

var (
	pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 100)...)
	gifBytes = append([]byte("GIF89a"), bytes.Repeat([]byte{0}, 100)...)

	// настоящая картинка 300×200 для обработки аватара
	realPNG = func() []byte {
		img := image.NewRGBA(image.Rect(0, 0, 300, 200))
		for i := range img.Pix {
			img.Pix[i] = byte(i)
		}
		var buf bytes.Buffer
		png.Encode(&buf, img)
		return buf.Bytes()
	}()
	// минимальный заголовок MP4: бокс ftyp с брендом mp42
	mp4Bytes = append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), bytes.Repeat([]byte{0}, 100)...)
)

// ---------- помощники ----------

func setup(files ...media.File) (*Handlers, *fakeStore, *fakeObjects) {
	s, o := newFakeStore(files...), newFakeObjects()
	return &Handlers{Files: s, Objects: o, PublicURL: base}, s, o
}

// request собирает запрос так, как его увидит обработчик: с Holder в контексте
// (это делает Logger), пользователем (RequireAuth) и {mediaId} из пути.
func request(method, body, contentType string, user *uuid.UUID, mediaID string) *http.Request {
	r := httptest.NewRequest(method, "/x", strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	if mediaID != "" {
		r.SetPathValue("mediaId", mediaID)
	}
	ctx, _ := reqctx.New(r.Context())
	if user != nil {
		reqctx.SetUserID(ctx, *user)
	}
	return r.WithContext(ctx)
}

func uploadRequest(user uuid.UUID, field string, content []byte) *http.Request {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile(field, "upload.bin")
	part.Write(content)
	mw.Close()
	return request(http.MethodPost, buf.String(), mw.FormDataContentType(), &user, "")
}

func serve(h httpx.HandlerFunc, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	httpx.Adapt(h)(rec, r)
	return rec
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("статус %d, ожидали %d; тело: %s", rec.Code, status, rec.Body.String())
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("тело не JSON: %s", rec.Body.String())
	}
	return v
}

func ptr[T any](v T) *T { return &v }

func file(owner uuid.UUID, purpose *string, fileType string) media.File {
	id := uuid.New()
	return media.File{
		ID: id, OwnerID: owner, ObjectKey: media.ObjectKey(owner, id, ".png"),
		ContentType: "image/png", FileType: fileType, SizeBytes: int64(len(pngBytes)), Purpose: purpose,
	}
}

// ---------- POST /api/v1/media ----------

func TestUpload_StoresFileAndRow(t *testing.T) {
	h, s, o := setup()
	user := uuid.New()

	rec := serve(h.Upload, uploadRequest(user, "file", pngBytes))
	wantStatus(t, rec, http.StatusCreated)

	resp := decode[MediaResponse](t, rec)
	if resp.Type != media.TypeImage || resp.ContentType != "image/png" || resp.SizeBytes != int64(len(pngBytes)) {
		t.Errorf("ответ = %+v", resp)
	}
	if resp.URL != base+"/"+resp.ID.String()+"/file" {
		t.Errorf("url = %q", resp.URL)
	}
	row, err := s.Get(context.Background(), resp.ID)
	if err != nil || row.OwnerID != user || row.Attached() {
		t.Fatalf("строка в БД: %+v, %v", row, err)
	}
	if got := o.data[media.ObjectKey(user, resp.ID, ".png")]; !bytes.Equal(got, pngBytes) {
		t.Error("содержимое в хранилище не совпадает с загруженным")
	}
}

func TestUpload_DetectsByContentNotByName(t *testing.T) {
	cases := map[string]struct {
		content []byte
		want    string
	}{
		"video": {mp4Bytes, media.TypeVideo},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h, _, _ := setup()
			rec := serve(h.Upload, uploadRequest(uuid.New(), "file", c.content))
			wantStatus(t, rec, http.StatusCreated)
			if got := decode[MediaResponse](t, rec).Type; got != c.want {
				t.Errorf("type = %s, ожидали %s", got, c.want)
			}
		})
	}
}

func TestUpload_Rejects(t *testing.T) {
	user := uuid.New()
	tooBigImage := append(append([]byte{}, pngBytes...), make([]byte, media.MaxImageSize)...)

	cases := []struct {
		name   string
		req    *http.Request
		status int
	}{
		{"нет поля file", uploadRequest(user, "photo", pngBytes), http.StatusBadRequest},
		{"не multipart", request(http.MethodPost, `{"a":1}`, "application/json", &user, ""), http.StatusBadRequest},
		{"пустой файл", uploadRequest(user, "file", nil), http.StatusBadRequest},
		{"текст вместо картинки", uploadRequest(user, "file", []byte("hello, this is not an image")), http.StatusUnsupportedMediaType},
		{"GIF (нет в требованиях)", uploadRequest(user, "file", gifBytes), http.StatusUnsupportedMediaType},
		{"картинка больше 10 МБ", uploadRequest(user, "file", tooBigImage), http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, s, o := setup()
			wantStatus(t, serve(h.Upload, c.req), c.status)
			if len(s.files) != 0 || len(o.data) != 0 {
				t.Error("при ошибке ничего не должно сохраниться")
			}
		})
	}
}

func TestUpload_StorageDown(t *testing.T) {
	h, s, o := setup()
	o.putErr = errors.New("dial tcp minio:9000: connection refused")

	rec := serve(h.Upload, uploadRequest(uuid.New(), "file", pngBytes))
	wantStatus(t, rec, http.StatusServiceUnavailable)
	if strings.Contains(rec.Body.String(), "dial tcp") {
		t.Error("клиенту ушла внутренняя ошибка")
	}
	if len(s.files) != 0 {
		t.Error("строка записана, хотя файла в хранилище нет")
	}
}

func TestUpload_DBErrorRemovesObject(t *testing.T) {
	h, s, o := setup()
	s.createErr = errors.New("db down")

	wantStatus(t, serve(h.Upload, uploadRequest(uuid.New(), "file", pngBytes)), http.StatusInternalServerError)
	if len(o.data) != 0 || len(o.deleted) != 1 {
		t.Error("объект должен быть удалён, раз строка в БД не записалась")
	}
}

// ---------- GET /api/v1/media/{id}/url ----------

func TestGetURL(t *testing.T) {
	owner, other := uuid.New(), uuid.New()
	draft := file(owner, nil, media.TypeImage)
	avatar := file(owner, ptr(media.PurposeAvatar), media.TypeImage)
	h, _, _ := setup(draft, avatar)

	cases := []struct {
		name   string
		user   uuid.UUID
		id     string
		status int
	}{
		{"владелец видит неприкреплённый", owner, draft.ID.String(), http.StatusOK},
		{"чужой не видит неприкреплённый", other, draft.ID.String(), http.StatusNotFound},
		{"прикреплённый видят все", other, avatar.ID.String(), http.StatusOK},
		{"нет такого", owner, uuid.NewString(), http.StatusNotFound},
		{"id не UUID", owner, "abc", http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := serve(h.GetURL, request(http.MethodGet, "", "", &c.user, c.id))
			wantStatus(t, rec, c.status)
			if c.status == http.StatusOK && decode[MediaResponse](t, rec).URL != base+"/"+c.id+"/file" {
				t.Error("неверный url")
			}
		})
	}
}

// ---------- GET /api/v1/media/{id}/file ----------

func TestGetFile_ServesAttached(t *testing.T) {
	f := file(uuid.New(), ptr(media.PurposePost), media.TypeImage)
	h, _, o := setup(f)
	o.data[f.ObjectKey] = pngBytes

	rec := serve(h.GetFile, request(http.MethodGet, "", "", nil, f.ID.String()))
	wantStatus(t, rec, http.StatusOK)
	if !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Error("отдано не то содержимое")
	}
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("Cache-Control") == "" {
		t.Errorf("заголовки: %v", rec.Header())
	}
}

func TestGetFile_RangeForSeeking(t *testing.T) {
	f := file(uuid.New(), ptr(media.PurposePost), media.TypeVideo)
	h, _, o := setup(f)
	o.data[f.ObjectKey] = pngBytes

	r := request(http.MethodGet, "", "", nil, f.ID.String())
	r.Header.Set("Range", "bytes=0-3")
	rec := serve(h.GetFile, r)

	wantStatus(t, rec, http.StatusPartialContent)
	if !bytes.Equal(rec.Body.Bytes(), pngBytes[:4]) {
		t.Errorf("тело %q, ожидали первые 4 байта", rec.Body.Bytes())
	}
	if want := fmt.Sprintf("bytes 0-3/%d", len(pngBytes)); rec.Header().Get("Content-Range") != want {
		t.Errorf("Content-Range = %q, ожидали %q", rec.Header().Get("Content-Range"), want)
	}
}

func TestGetFile_Errors(t *testing.T) {
	draft := file(uuid.New(), nil, media.TypeImage)
	lost := file(uuid.New(), ptr(media.PurposeAvatar), media.TypeImage) // строка есть, объекта нет

	cases := []struct {
		name   string
		id     string
		getErr error
		status int
	}{
		{"неприкреплённый не отдаётся", draft.ID.String(), nil, http.StatusNotFound},
		{"нет в хранилище", lost.ID.String(), nil, http.StatusNotFound},
		{"нет в БД", uuid.NewString(), nil, http.StatusNotFound},
		{"хранилище недоступно", lost.ID.String(), errors.New("minio down"), http.StatusServiceUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _, o := setup(draft, lost)
			o.data[draft.ObjectKey] = pngBytes
			o.getErr = c.getErr
			wantStatus(t, serve(h.GetFile, request(http.MethodGet, "", "", nil, c.id)), c.status)
		})
	}
}

// ---------- DELETE /api/v1/media/{id} ----------

func TestDelete(t *testing.T) {
	owner := uuid.New()

	t.Run("свой неприкреплённый удаляется вместе с объектом", func(t *testing.T) {
		f := file(owner, nil, media.TypeImage)
		h, s, o := setup(f)
		o.data[f.ObjectKey] = pngBytes

		wantStatus(t, serve(h.Delete, request(http.MethodDelete, "", "", &owner, f.ID.String())), http.StatusNoContent)
		if _, ok := s.files[f.ID]; ok || len(o.data) != 0 {
			t.Error("строка или объект остались")
		}
	})

	cases := []struct {
		name   string
		f      media.File
		user   uuid.UUID
		status int
	}{
		{"чужой файл", file(owner, nil, media.TypeImage), uuid.New(), http.StatusForbidden},
		{"прикреплён к посту", file(owner, ptr(media.PurposePost), media.TypeImage), owner, http.StatusConflict},
		{"текущий аватар", file(owner, ptr(media.PurposeAvatar), media.TypeImage), owner, http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, s, _ := setup(c.f)
			wantStatus(t, serve(h.Delete, request(http.MethodDelete, "", "", &c.user, c.f.ID.String())), c.status)
			if _, ok := s.files[c.f.ID]; !ok {
				t.Error("файл не должен был удалиться")
			}
		})
	}

	t.Run("нет такого", func(t *testing.T) {
		h, _, _ := setup()
		wantStatus(t, serve(h.Delete, request(http.MethodDelete, "", "", &owner, uuid.NewString())), http.StatusNotFound)
	})
}

// ---------- POST /internal/avatars ----------

func avatarBody(mediaID, userID uuid.UUID) string {
	return fmt.Sprintf(`{"media_id":"%s","user_id":"%s"}`, mediaID, userID)
}

func TestSetAvatar_OK(t *testing.T) {
	user := uuid.New()
	f := file(user, nil, media.TypeImage)
	old := file(user, ptr(media.PurposeAvatar), media.TypeImage)
	h, s, o := setup(f, old)
	o.data[f.ObjectKey] = realPNG
	o.data[old.ObjectKey] = pngBytes
	s.setAvatar = func(id, userID uuid.UUID) (*media.File, error) { return &old, nil }

	rec := serve(h.SetAvatar, request(http.MethodPost, avatarBody(f.ID, user), "application/json", nil, ""))
	wantStatus(t, rec, http.StatusOK)
	if got := decode[map[string]string](t, rec)["url"]; got != base+"/"+f.ID.String()+"/file" {
		t.Errorf("url = %q", got)
	}

	// в хранилище лежит обработанный аватар: JPEG, квадрат, не больше 500 КБ
	key := media.AvatarKey(user, f.ID)
	if s.processed.Key != key || s.processed.ContentType != "image/jpeg" || s.processed.Size != int64(len(o.data[key])) {
		t.Fatalf("в БД записано %+v", s.processed)
	}
	img, err := jpeg.Decode(bytes.NewReader(o.data[key]))
	if err != nil {
		t.Fatalf("обработанный аватар не JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 200 {
		t.Errorf("размер %v, ожидали квадрат 200×200", b.Size())
	}
	if len(o.data[key]) > 500<<10 {
		t.Error("аватар больше 500 КБ")
	}

	// оригинал и прежний аватар удалены
	if _, ok := o.data[f.ObjectKey]; ok {
		t.Error("оригинал не удалён")
	}
	if _, ok := o.data[old.ObjectKey]; ok {
		t.Error("прежний аватар не удалён")
	}
}

func TestSetAvatar_AlreadyAvatarIsNoop(t *testing.T) {
	user := uuid.New()
	f := file(user, ptr(media.PurposeAvatar), media.TypeImage)
	h, s, o := setup(f)

	rec := serve(h.SetAvatar, request(http.MethodPost, avatarBody(f.ID, user), "application/json", nil, ""))
	wantStatus(t, rec, http.StatusOK)
	if s.processed.Key != "" || len(o.data) != 0 {
		t.Error("повторная установка того же аватара не должна ничего обрабатывать")
	}
}

func TestSetAvatar_StorageAndDecodeErrors(t *testing.T) {
	user := uuid.New()
	broken := file(user, nil, media.TypeImage) // заголовок PNG, дальше мусор
	lost := file(user, nil, media.TypeImage)   // в БД есть, в хранилище нет

	cases := []struct {
		name   string
		id     uuid.UUID
		getErr error
		status int
	}{
		{"не декодируется", broken.ID, nil, http.StatusBadRequest},
		{"нет в хранилище", lost.ID, nil, http.StatusNotFound},
		{"хранилище недоступно", broken.ID, errors.New("minio down"), http.StatusServiceUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, s, o := setup(broken, lost)
			o.data[broken.ObjectKey] = pngBytes
			o.getErr = c.getErr
			wantStatus(t, serve(h.SetAvatar, request(http.MethodPost, avatarBody(c.id, user), "application/json", nil, "")), c.status)
			if s.files[c.id].Attached() {
				t.Error("файл стал аватаром, хотя обработка не удалась")
			}
		})
	}
}

func TestSetAvatar_Rejects(t *testing.T) {
	user := uuid.New()
	video := file(user, nil, media.TypeVideo)
	onPost := file(user, ptr(media.PurposePost), media.TypeImage)
	mine := file(user, nil, media.TypeImage)
	big := file(user, nil, media.TypeImage)
	big.SizeBytes = media.MaxAvatarSize + 1

	cases := []struct {
		name   string
		body   string
		status int
	}{
		{"кривой JSON", `{`, http.StatusBadRequest},
		{"лишнее поле", `{"media_id":"` + mine.ID.String() + `","user_id":"` + user.String() + `","x":1}`, http.StatusBadRequest},
		{"нет user_id", `{"media_id":"` + mine.ID.String() + `"}`, http.StatusBadRequest},
		{"нет файла", avatarBody(uuid.New(), user), http.StatusNotFound},
		{"чужой файл", avatarBody(mine.ID, uuid.New()), http.StatusForbidden},
		{"видео", avatarBody(video.ID, user), http.StatusBadRequest},
		{"файл поста", avatarBody(onPost.ID, user), http.StatusBadRequest},
		{"больше 5 МБ", avatarBody(big.ID, user), http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _, _ := setup(video, onPost, mine, big)
			wantStatus(t, serve(h.SetAvatar, request(http.MethodPost, c.body, "application/json", nil, "")), c.status)
		})
	}
}

// ---------- POST /internal/attachments ----------

func attachBody(postID, ownerID uuid.UUID, ids ...uuid.UUID) string {
	b, _ := json.Marshal(map[string]any{"post_id": postID, "owner_id": ownerID, "media_ids": ids})
	return string(b)
}

func TestAttach_OK(t *testing.T) {
	owner, post := uuid.New(), uuid.New()
	a, b := file(owner, nil, media.TypeImage), file(owner, nil, media.TypeVideo)
	h, _, _ := setup(a, b)

	rec := serve(h.AttachToPost, request(http.MethodPost, attachBody(post, owner, a.ID, b.ID), "application/json", nil, ""))
	wantStatus(t, rec, http.StatusOK)
	items := decode[struct{ Items []MediaResponse }](t, rec).Items
	if len(items) != 2 || items[0].ID != a.ID || items[1].Type != media.TypeVideo {
		t.Fatalf("items = %+v", items)
	}
}

func TestAttach_ValidatesBeforeStore(t *testing.T) {
	owner, post := uuid.New(), uuid.New()
	id := uuid.New()
	five := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}

	cases := map[string]string{
		"нет файлов":    attachBody(post, owner),
		"больше 4":      attachBody(post, owner, five...),
		"повтор id":     attachBody(post, owner, id, id),
		"нет post_id":   attachBody(uuid.Nil, owner, id),
		"нет owner_id":  attachBody(post, uuid.Nil, id),
		"нулевой медиа": attachBody(post, owner, uuid.Nil),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			h, s, _ := setup()
			wantStatus(t, serve(h.AttachToPost, request(http.MethodPost, body, "application/json", nil, "")), http.StatusBadRequest)
			if s.attachCalls != 0 {
				t.Error("store вызван с некорректными данными")
			}
		})
	}
}

func TestAttach_MapsStoreErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{fmt.Errorf("%w: x", media.ErrNotFound), http.StatusNotFound},
		{media.ErrPostNotFound, http.StatusNotFound},
		{fmt.Errorf("%w: x", media.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("%w: x", media.ErrAttached), http.StatusConflict},
		{media.ErrTooMany, http.StatusBadRequest},
		{errors.New("db down"), http.StatusInternalServerError},
	}
	for _, c := range cases {
		t.Run(c.err.Error(), func(t *testing.T) {
			h, s, _ := setup()
			s.attachErr = c.err
			body := attachBody(uuid.New(), uuid.New(), uuid.New())
			wantStatus(t, serve(h.AttachToPost, request(http.MethodPost, body, "application/json", nil, "")), c.status)
		})
	}
}

// ---------- POST /internal/urls ----------

func TestURLs_OnlyAttached(t *testing.T) {
	owner := uuid.New()
	onPost := file(owner, ptr(media.PurposePost), media.TypeImage)
	draft := file(owner, nil, media.TypeImage)
	h, _, _ := setup(onPost, draft)

	body, _ := json.Marshal(map[string]any{"media_ids": []uuid.UUID{onPost.ID, draft.ID, uuid.New()}})
	rec := serve(h.URLs, request(http.MethodPost, string(body), "application/json", nil, ""))
	wantStatus(t, rec, http.StatusOK)
	items := decode[struct{ Items []MediaResponse }](t, rec).Items
	if len(items) != 1 || items[0].ID != onPost.ID {
		t.Fatalf("items = %+v", items)
	}
}

func TestURLs_EmptyIsArray(t *testing.T) {
	h, _, _ := setup()
	rec := serve(h.URLs, request(http.MethodPost, `{"media_ids":[]}`, "application/json", nil, ""))
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("пустой список должен быть [], а не null: %s", rec.Body.String())
	}
}
