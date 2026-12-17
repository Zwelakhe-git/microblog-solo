package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeGitHub keeps one branch head and records what was committed.
type fakeGitHub struct {
	head       string
	conflicts  int32 // how many ref updates to reject with 422
	gotTree    []map[string]any
	gotMessage string
}

func (f *fakeGitHub) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/me/r/git/ref/heads/main", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"object": map[string]string{"sha": f.head}})
	})
	mux.HandleFunc("GET /repos/me/r/git/commits/{sha}", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"tree": map[string]string{"sha": "tree-of-" + r.PathValue("sha")}})
	})
	mux.HandleFunc("GET /repos/me/r/git/trees/{sha}", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"tree": []map[string]string{
			{"path": "services/a/main.go", "type": "blob"},
			{"path": "services/a", "type": "tree"},
			{"path": "services/ab/main.go", "type": "blob"},
			{"path": "README.md", "type": "blob"},
		}})
	})
	mux.HandleFunc("POST /repos/me/r/git/trees", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			BaseTree string           `json:"base_tree"`
			Tree     []map[string]any `json:"tree"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.BaseTree != "tree-of-"+f.head {
			t.Errorf("base_tree %s", in.BaseTree)
		}
		f.gotTree = in.Tree
		json.NewEncoder(w).Encode(map[string]string{"sha": "newtree"})
	})
	mux.HandleFunc("POST /repos/me/r/git/commits", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Message string   `json:"message"`
			Parents []string `json:"parents"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		f.gotMessage = in.Message
		json.NewEncoder(w).Encode(map[string]string{"sha": "commit-on-" + in.Parents[0]})
	})
	mux.HandleFunc("PATCH /repos/me/r/git/refs/heads/main", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&f.conflicts, -1) >= 0 {
			f.head = f.head + "+other" // someone else pushed meanwhile
			w.WriteHeader(422)
			json.NewEncoder(w).Encode(map[string]string{"message": "Update is not a fast forward"})
			return
		}
		var in struct {
			SHA   string `json:"sha"`
			Force bool   `json:"force"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.Force {
			t.Error("must never force-push")
		}
		f.head = in.SHA
		w.Write([]byte(`{}`))
	})
	return mux
}

func newClient(t *testing.T, f *fakeGitHub) *Client {
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	c := New(srv.URL, srv.URL, "me/r", "main", "tok")
	return c
}

func TestCommitCreatesAndDeletes(t *testing.T) {
	f := &fakeGitHub{head: "h1"}
	c := newClient(t, f)
	content := "package main"
	sha, err := c.Commit(context.Background(), "msg", Author{"me", "me@x"}, map[string]*string{
		"services/a/main.go": &content,
		"services/a/old.go":  nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sha != "commit-on-h1" || f.head != sha || f.gotMessage != "msg" {
		t.Fatalf("sha=%s head=%s", sha, f.head)
	}
	if len(f.gotTree) != 2 {
		t.Fatalf("tree %v", f.gotTree)
	}
	// sorted: main.go then old.go
	if _, hasSHA := f.gotTree[0]["sha"]; f.gotTree[0]["content"] != content || hasSHA {
		t.Errorf("create entry %v", f.gotTree[0])
	}
	del := f.gotTree[1]
	if v, ok := del["sha"]; !ok || v != nil {
		t.Errorf("delete entry must send sha:null, got %v", del)
	}
	if _, ok := del["content"]; ok {
		t.Errorf("delete entry must not send content: %v", del)
	}
}

func TestCommitRetriesWhenBranchMoved(t *testing.T) {
	f := &fakeGitHub{head: "h1", conflicts: 1}
	c := newClient(t, f)
	s := "x"
	sha, err := c.Commit(context.Background(), "m", Author{"a", "b"}, map[string]*string{"f": &s})
	if err != nil {
		t.Fatal(err)
	}
	if sha != "commit-on-h1+other" {
		t.Fatalf("retry must build on the new head, got %s", sha)
	}
}

func TestCommitGivesUp(t *testing.T) {
	f := &fakeGitHub{head: "h1", conflicts: 10}
	s := "x"
	if _, err := newClient(t, f).Commit(context.Background(), "m", Author{}, map[string]*string{"f": &s}); err == nil {
		t.Fatal("want error")
	}
}

func TestPaths(t *testing.T) {
	c := newClient(t, &fakeGitHub{head: "h"})
	got, err := c.Paths(context.Background(), "services/a/")
	if err != nil || len(got) != 1 || got[0] != "services/a/main.go" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestBadToken(t *testing.T) {
	c := newClient(t, &fakeGitHub{head: "h"})
	c.Token = "wrong"
	_, err := c.Paths(context.Background(), "")
	if !IsStatus(err, 401) {
		t.Fatalf("want 401, got %v", err)
	}
}

func TestExchange(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		if r.Header.Get("Accept") != "application/json" {
			t.Error("OAuth token request must ask for JSON")
		}
		if in["code"] == "good" {
			json.NewEncoder(w).Encode(map[string]string{"access_token": "user-tok"})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"error_description": "bad code"})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-tok" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"login":"Zwelakhe-git"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL, srv.URL, "me/r", "main", "")
	login, err := c.Exchange(context.Background(), "id", "secret", "good", "cb")
	if err != nil || login != "Zwelakhe-git" {
		t.Fatalf("%q %v", login, err)
	}
	if _, err := c.Exchange(context.Background(), "id", "secret", "bad", "cb"); err == nil || !strings.Contains(err.Error(), "bad code") {
		t.Fatalf("want bad code error, got %v", err)
	}
	if u := c.AuthorizeURL("id", "http://x/cb", "st"); !strings.Contains(u, "state=st") || !strings.Contains(u, "client_id=id") {
		t.Fatal(u)
	}
}
