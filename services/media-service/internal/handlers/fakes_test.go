package handlers

import (
	"bytes"
	"context"
	"io"
	"time"

	"media_service/internal/media"

	"github.com/google/uuid"
)

// fakeStore — FileStore в памяти.
type fakeStore struct {
	files       map[uuid.UUID]media.File
	createErr   error
	setAvatar   func(id, userID uuid.UUID) (*media.File, error)
	processed   media.StoredObject // что пришло в последний SetAvatar
	attachErr   error
	attachCalls int
}

func newFakeStore(files ...media.File) *fakeStore {
	s := &fakeStore{files: map[uuid.UUID]media.File{}}
	for _, f := range files {
		s.files[f.ID] = f
	}
	return s
}

func (s *fakeStore) Create(_ context.Context, f media.File) (media.File, error) {
	if s.createErr != nil {
		return media.File{}, s.createErr
	}
	f.CreatedAt = time.Now()
	s.files[f.ID] = f
	return f, nil
}

func (s *fakeStore) Get(_ context.Context, id uuid.UUID) (media.File, error) {
	f, ok := s.files[id]
	if !ok {
		return media.File{}, media.ErrNotFound
	}
	return f, nil
}

func (s *fakeStore) List(_ context.Context, ids []uuid.UUID) ([]media.File, error) {
	var out []media.File
	for _, id := range ids {
		if f, ok := s.files[id]; ok {
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *fakeStore) Delete(_ context.Context, id uuid.UUID) error {
	if s.files[id].Attached() {
		return media.ErrAttached
	}
	delete(s.files, id)
	return nil
}

func (s *fakeStore) SetAvatar(_ context.Context, id, userID uuid.UUID, processed media.StoredObject) (*media.File, error) {
	s.processed = processed
	if s.setAvatar != nil {
		return s.setAvatar(id, userID)
	}
	f := s.files[id]
	p := media.PurposeAvatar
	f.Purpose = &p
	f.ObjectKey, f.ContentType, f.SizeBytes = processed.Key, processed.ContentType, processed.Size
	s.files[id] = f
	return nil, nil
}

func (s *fakeStore) AttachToPost(_ context.Context, ids []uuid.UUID, _, postID uuid.UUID, _ string) ([]media.File, error) {
	s.attachCalls++
	if s.attachErr != nil {
		return nil, s.attachErr
	}
	p := media.PurposePost
	var out []media.File
	for _, id := range ids {
		f := s.files[id]
		f.Purpose, f.PostID = &p, &postID
		s.files[id] = f
		out = append(out, f)
	}
	return out, nil
}

// fakeObjects — ObjectStorage в памяти.
type fakeObjects struct {
	data    map[string][]byte
	putErr  error
	getErr  error
	deleted []string
}

func newFakeObjects() *fakeObjects { return &fakeObjects{data: map[string][]byte{}} }

func (o *fakeObjects) Put(_ context.Context, key string, r io.Reader, size int64, _ string) error {
	if o.putErr != nil {
		return o.putErr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if int64(len(b)) != size {
		return io.ErrUnexpectedEOF
	}
	o.data[key] = b
	return nil
}

// readSeekNopCloser — bytes.Reader с пустым Close (нужен io.ReadSeekCloser).
type readSeekNopCloser struct{ *bytes.Reader }

func (readSeekNopCloser) Close() error { return nil }

func (o *fakeObjects) Get(_ context.Context, key string) (io.ReadSeekCloser, error) {
	if o.getErr != nil {
		return nil, o.getErr
	}
	b, ok := o.data[key]
	if !ok {
		return nil, media.ErrObjectNotFound
	}
	return readSeekNopCloser{bytes.NewReader(b)}, nil
}

func (o *fakeObjects) Delete(_ context.Context, key string) error {
	o.deleted = append(o.deleted, key)
	delete(o.data, key)
	return nil
}
