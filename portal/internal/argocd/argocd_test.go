package argocd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListAndPatch(t *testing.T) {
	var patched map[string]string
	synced := false
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("selector") != "microblog-solo/kind=service" {
			t.Errorf("selector %q", r.URL.RawQuery)
		}
		w.Write([]byte(`{"items":[{"metadata":{"name":"feed"},
			"spec":{"source":{"helm":{"parameters":[{"name":"image.tag","value":"20261217-1200-abc"}]}}},
			"status":{"sync":{"status":"Synced","revision":"deadbeef"},"health":{"status":"Healthy"},
			"summary":{"images":["reg/feed:20261217-1200-abc"]},
			"operationState":{"phase":"Succeeded","finishedAt":"2026-12-17T12:00:00Z"}}},
			{"metadata":{"name":"new"},"status":{"health":{"status":"Missing"}}}]}`))
	})
	mux.HandleFunc("PATCH /api/v1/applications/feed", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&patched)
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("POST /api/v1/applications/feed/sync", func(w http.ResponseWriter, r *http.Request) {
		synced = true
		w.Write([]byte(`{}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New(srv.URL, "tok")
	ctx := context.Background()

	apps, err := c.List(ctx, "microblog-solo/kind=service")
	if err != nil || len(apps) != 2 {
		t.Fatalf("%v %v", apps, err)
	}
	a := apps[0]
	if a.Health != "Healthy" || a.Sync != "Synced" || a.ImageTag != "20261217-1200-abc" ||
		a.OperationPhase != "Succeeded" || a.OperationFinished == nil || a.Revision != "deadbeef" {
		t.Fatalf("%+v", a)
	}
	if apps[1].OperationFinished != nil || apps[1].ImageTag != "" {
		t.Fatalf("%+v", apps[1])
	}

	if err := c.SetImageTag(ctx, "feed", "v2"); err != nil {
		t.Fatal(err)
	}
	if patched["patchType"] != "merge" ||
		patched["patch"] != `{"spec":{"source":{"helm":{"parameters":[{"name":"image.tag","value":"v2"}]}}}}` {
		t.Fatalf("%v", patched)
	}
	if err := c.Sync(ctx, "feed"); err != nil || !synced {
		t.Fatal("sync", err)
	}

	c.Token = "bad"
	if _, err := c.List(ctx, "x"); err == nil {
		t.Fatal("want error")
	}
}
