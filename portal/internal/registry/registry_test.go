package registry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/feed/tags/list":
			w.Write([]byte(`{"name":"feed","tags":["20261201-0900-aaa","latest","20261217-1200-bbb"]}`))
		case "/v2/empty/tags/list":
			w.Write([]byte(`{"name":"empty","tags":null}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	got, err := c.Tags(context.Background(), "feed")
	want := []string{"latest", "20261217-1200-bbb", "20261201-0900-aaa"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", got, err)
	}
	for _, repo := range []string{"empty", "never-pushed"} {
		if got, err := c.Tags(context.Background(), repo); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("%s: %v %v", repo, got, err)
		}
	}
}
