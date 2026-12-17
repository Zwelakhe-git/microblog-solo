package store

import (
	"testing"
	"time"
)

func TestPersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	s.PutService(Service{Name: "b", Author: "me", CreatedAt: now})
	s.PutService(Service{Name: "a", Author: "me", CreatedAt: now})
	s.AddEvent(Event{Service: "a", Type: EventCreated})
	s.AddEvent(Event{Service: "b", Type: EventCreated})
	s.AddEvent(Event{Service: "a", Type: EventHealthy})

	dep := now.Add(5 * time.Minute)
	sv, _ := s.Service("a")
	sv.DeployedAt = &dep
	s.PutService(sv)

	s2, err := Open(dir) // reopen from disk
	if err != nil {
		t.Fatal(err)
	}
	svcs := s2.Services()
	if len(svcs) != 2 || svcs[0].Name != "a" || svcs[0].DeployedAt == nil || !svcs[0].DeployedAt.Equal(dep) {
		t.Fatalf("%+v", svcs)
	}
	ev := s2.Events("a")
	if len(ev) != 2 || ev[0].Type != EventHealthy || ev[0].ID != 3 || ev[0].At.IsZero() {
		t.Fatalf("%+v", ev)
	}
	if len(s2.Events("")) != 3 {
		t.Fatal("all events")
	}
	s2.AddEvent(Event{Service: "a"})
	if s2.Events("")[0].ID != 4 {
		t.Fatal("ids must continue after reopen")
	}

	s2.DeleteService("a")
	if _, ok := s2.Service("a"); ok || len(s2.Services()) != 1 {
		t.Fatal("delete")
	}
}

func TestEventsCapped(t *testing.T) {
	s, _ := Open(t.TempDir())
	for i := 0; i < MaxEvents+10; i++ {
		s.st.Events = append(s.st.Events, Event{ID: int64(i)})
	}
	s.AddEvent(Event{Service: "x"})
	if len(s.st.Events) != MaxEvents || s.Events("")[0].Service != "x" {
		t.Fatalf("len %d", len(s.st.Events))
	}
}
