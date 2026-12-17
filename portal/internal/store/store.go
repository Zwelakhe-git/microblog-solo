// Package store keeps the portal's own records (who created which service
// when, and an events log) in one JSON file. Plenty for a one-person
// platform; a team portal would use a database here.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Service struct {
	Name       string     `json:"service_name"`
	Author     string     `json:"author"`
	CreatedAt  time.Time  `json:"created_at"`
	DeployedAt *time.Time `json:"deployed_at"` // first time Argo CD reported it Healthy
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
}

// Event types.
const (
	EventCreated       = "created"
	EventDeleted       = "deleted"
	EventHealthy       = "healthy"  // first Healthy after creation
	EventDeployed      = "deployed" // Argo CD finished a sync
	EventPreviewDeploy = "preview_deploy"
	EventError         = "error"
)

type Event struct {
	ID      int64     `json:"id"`
	Service string    `json:"service_name"`
	Type    string    `json:"type"`
	Actor   string    `json:"actor"`
	Message string    `json:"message"`
	At      time.Time `json:"created_at"`
}

type state struct {
	Services []Service `json:"services"`
	Events   []Event   `json:"events"`
	NextID   int64     `json:"next_id"`
}

type Store struct {
	mu   sync.Mutex
	path string
	st   state
}

// MaxEvents caps the log; the oldest events are dropped.
const MaxEvents = 5000

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "state.json"), st: state{NextID: 1}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.st); err != nil {
		return nil, err
	}
	if s.st.NextID == 0 {
		s.st.NextID = 1
	}
	return s, nil
}

// save writes to a temp file and renames it, so a crash never leaves half a file.
func (s *Store) save() error {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) Services() []Service {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Service(nil), s.st.Services...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Store) Service(name string) (Service, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.st.Services {
		if sv.Name == name {
			return sv, true
		}
	}
	return Service{}, false
}

// PutService inserts or replaces a service record.
func (s *Store) PutService(sv Service) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.st.Services {
		if s.st.Services[i].Name == sv.Name {
			s.st.Services[i] = sv
			return s.save()
		}
	}
	s.st.Services = append(s.st.Services, sv)
	return s.save()
}

func (s *Store) DeleteService(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.st.Services[:0]
	for _, sv := range s.st.Services {
		if sv.Name != name {
			kept = append(kept, sv)
		}
	}
	s.st.Services = kept
	return s.save()
}

func (s *Store) AddEvent(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.ID = s.st.NextID
	s.st.NextID++
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	s.st.Events = append(s.st.Events, e)
	if len(s.st.Events) > MaxEvents {
		s.st.Events = append([]Event(nil), s.st.Events[len(s.st.Events)-MaxEvents:]...)
	}
	return s.save()
}

// Events returns events newest first; service "" means all services.
func (s *Store) Events(service string) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Event{}
	for i := len(s.st.Events) - 1; i >= 0; i-- {
		if service == "" || s.st.Events[i].Service == service {
			out = append(out, s.st.Events[i])
		}
	}
	return out
}
