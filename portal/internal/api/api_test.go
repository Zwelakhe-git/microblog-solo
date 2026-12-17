package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"microblog-solo/portal/internal/argocd"
	"microblog-solo/portal/internal/auth"
	"microblog-solo/portal/internal/config"
	"microblog-solo/portal/internal/github"
	"microblog-solo/portal/internal/store"
)

// --- fakes ---

type fakeGit struct {
	files   map[string]string
	commits []string
	authors []string
	err     error
}

func (f *fakeGit) Paths(ctx context.Context, prefix string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []string
	for p := range f.files {
		if strings.HasPrefix(p, prefix) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeGit) Commit(ctx context.Context, msg string, a github.Author, changes map[string]*string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	for p, c := range changes {
		if c == nil {
			delete(f.files, p)
		} else {
			f.files[p] = *c
		}
	}
	f.commits = append(f.commits, msg)
	f.authors = append(f.authors, a.Name)
	return "abcdef1234", nil
}

type fakeArgo struct {
	apps   []argocd.App
	err    error
	tagSet map[string]string
	synced []string
}

func (f *fakeArgo) List(ctx context.Context, sel string) ([]argocd.App, error) { return f.apps, f.err }
func (f *fakeArgo) SetImageTag(ctx context.Context, app, tag string) error {
	f.tagSet[app] = tag
	return f.err
}
func (f *fakeArgo) Sync(ctx context.Context, app string) error {
	f.synced = append(f.synced, app)
	return nil
}

type fakeRegistry map[string][]string

func (f fakeRegistry) Tags(ctx context.Context, repo string) ([]string, error) {
	if repo == "broken" {
		return nil, errors.New("registry down")
	}
	if t, ok := f[repo]; ok {
		return t, nil
	}
	return []string{}, nil
}

type fakeOAuth struct{}

func (fakeOAuth) AuthorizeURL(id, redirect, state string) string {
	return "https://github.test/authorize?state=" + state
}
func (fakeOAuth) Exchange(ctx context.Context, id, secret, code, redirect string) (string, error) {
	if code == "good" {
		return "Zwelakhe-git", nil
	}
	return "", errors.New("bad code")
}

type env struct {
	srv  *Server
	h    http.Handler
	git  *fakeGit
	argo *fakeArgo
	now  time.Time
}

func newEnv(t *testing.T, oauth bool) *env {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PublicURL: "http://portal.test", GitHubWeb: "https://github.com", GitHubRepo: "me/solo",
		GitHubBranch: "main", ArgoPublicURL: "http://argocd.test", ImageRegistry: "reg:5050",
		Domain: "127.0.0.1.sslip.io", PollInterval: time.Second, Location: time.UTC,
	}
	if oauth {
		cfg.OAuthClientID, cfg.OAuthClientSecret = "id", "secret"
		cfg.AllowedUsers = []string{"zwelakhe-git"}
	}
	e := &env{
		git:  &fakeGit{files: map[string]string{"README.md": "x", "services/taken/main.go": "x"}},
		argo: &fakeArgo{tagSet: map[string]string{}},
		now:  time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC), // Thursday
	}
	e.srv = &Server{
		Cfg: cfg, Store: st, Git: e.git, OAuth: fakeOAuth{}, Argo: e.argo,
		Registry: fakeRegistry{"feed": {"latest", "20261217-1100-aaa"}},
		Sessions: &auth.Sessions{Secret: []byte("0123456789abcdef")},
		Now:      func() time.Time { return e.now },
	}
	e.h = e.srv.Routes()
	return e
}

func (e *env) do(t *testing.T, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func detail(rec *httptest.ResponseRecorder) string {
	var v struct{ Detail string }
	json.Unmarshal(rec.Body.Bytes(), &v)
	return v.Detail
}

// --- tests ---

func TestCreateService(t *testing.T) {
	e := newEnv(t, false)
	rec := e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, ok := e.git.files["deploy/apps/feed.yaml"]; !ok {
		t.Fatal("app manifest not committed")
	}
	if _, ok := e.git.files["services/feed/main.go"]; !ok {
		t.Fatal("service code not committed")
	}
	if len(e.git.commits) != 1 || e.git.authors[0] != "local" {
		t.Fatalf("%v %v", e.git.commits, e.git.authors)
	}
	if ev := e.srv.Store.Events("feed"); len(ev) != 1 || ev[0].Type != store.EventCreated {
		t.Fatalf("%+v", ev)
	}

	// twice -> 409
	if rec := e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`); rec.Code != 409 {
		t.Fatalf("duplicate: %d", rec.Code)
	}
	// already in the repo but unknown to the portal -> 409, nothing committed
	if rec := e.do(t, "POST", "/api/v1/services", `{"service_name":"taken"}`); rec.Code != 409 || len(e.git.commits) != 1 {
		t.Fatalf("taken: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateServiceBadInput(t *testing.T) {
	e := newEnv(t, false)
	for body, want := range map[string]int{
		`{"service_name":"Bad Name"}`:     400,
		`{"service_name":"portal"}`:       400,
		`{"service_name":"ok","extra":1}`: 400,
		`not json`:                        400,
	} {
		if rec := e.do(t, "POST", "/api/v1/services", body); rec.Code != want || detail(rec) == "" {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	e.git.err = errors.New("github down")
	if rec := e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`); rec.Code != 502 {
		t.Fatalf("github down: %d", rec.Code)
	}
	if _, ok := e.srv.Store.Service("feed"); ok {
		t.Fatal("service recorded although the commit failed")
	}
}

func TestDeleteService(t *testing.T) {
	e := newEnv(t, false)
	e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`)
	e.git.files["services/feed-two/main.go"] = "keep me"

	if rec := e.do(t, "DELETE", "/api/v1/services/feed", ""); rec.Code != 204 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for p := range e.git.files {
		if strings.Contains(p, "/feed/") || strings.HasSuffix(p, "/feed.yaml") {
			t.Errorf("%s not deleted", p)
		}
	}
	if _, ok := e.git.files["services/feed-two/main.go"]; !ok {
		t.Fatal("deleted another service's file")
	}
	if _, ok := e.srv.Store.Service("feed"); ok {
		t.Fatal("record not deleted")
	}
	if rec := e.do(t, "DELETE", "/api/v1/services/feed", ""); rec.Code != 404 {
		t.Fatalf("second delete: %d", rec.Code)
	}
}

func TestListShowsArgoStatus(t *testing.T) {
	e := newEnv(t, false)
	e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`)
	e.do(t, "POST", "/api/v1/services", `{"service_name":"likes"}`)
	e.argo.apps = []argocd.App{{Name: "feed", Sync: "Synced", Health: "Healthy", Images: []string{"reg/feed:latest"}}}

	rec := e.do(t, "GET", "/api/v1/services", "")
	var got []map[string]any
	json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got) != 2 || got[0]["service_name"] != "feed" || got[0]["health_status"] != "Healthy" ||
		got[1]["health_status"] != nil || got[0]["url"] != "http://feed.127.0.0.1.sslip.io" {
		t.Fatalf("%s", rec.Body)
	}

	e.argo.err = errors.New("down")
	if rec := e.do(t, "GET", "/api/v1/services", ""); rec.Code != 200 {
		t.Fatalf("catalog must work without Argo CD: %d", rec.Code)
	}
}

func TestWatcherAndStats(t *testing.T) {
	e := newEnv(t, false)
	e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`) // created 12:00 Thursday

	e.now = e.now.Add(7 * time.Minute)
	synced := time.Date(2026, 12, 17, 12, 6, 0, 0, time.UTC)
	e.argo.apps = []argocd.App{{Name: "feed", Health: "Healthy", Sync: "Synced", Revision: "abcdef123",
		OperationPhase: "Succeeded", OperationFinished: &synced}}
	e.srv.pollOnce()
	e.srv.pollOnce() // nothing new the second time

	sv, _ := e.srv.Store.Service("feed")
	if sv.DeployedAt == nil || sv.DeployedAt.Sub(sv.CreatedAt) != 7*time.Minute {
		t.Fatalf("%+v", sv)
	}
	types := []string{}
	for _, ev := range e.srv.Store.Events("feed") {
		types = append(types, ev.Type)
	}
	if strings.Join(types, ",") != "deployed,healthy,created" {
		t.Fatalf("events %v", types)
	}

	rec := e.do(t, "GET", "/api/v1/services/dashboard/stats", "")
	var st statsView
	json.Unmarshal(rec.Body.Bytes(), &st)
	if st.TotalServices != 1 || st.HealthyServices != 1 || st.TimeToDeployMin == nil || *st.TimeToDeployMin != 7 ||
		st.DeploysPerDay[3] != 1 || !st.ArgoAvailable {
		t.Fatalf("%s", rec.Body)
	}
}

func TestPreview(t *testing.T) {
	e := newEnv(t, false)
	e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`)
	e.do(t, "POST", "/api/v1/services", `{"service_name":"broken"}`)
	e.argo.apps = []argocd.App{{Name: "feed", ImageTag: "20261217-1100-aaa"},
		{Name: "broken", Images: []string{"k3d-microblog-registry:5050/broken:20261218-0900-ccc"}}}

	rec := e.do(t, "GET", "/api/v1/preview/images", "")
	var imgs []imageView
	json.Unmarshal(rec.Body.Bytes(), &imgs)
	if len(imgs) != 2 || imgs[0].Service != "broken" || imgs[0].Error == "" ||
		imgs[0].CurrentTag != "20261218-0900-ccc" || imgs[0].Pinned ||
		imgs[1].CurrentTag != "20261217-1100-aaa" || !imgs[1].Pinned || len(imgs[1].Tags) != 2 {
		t.Fatalf("%s", rec.Body)
	}

	if rec := e.do(t, "POST", "/api/v1/preview/deploy", `{"service":"feed","tag":"nope"}`); rec.Code != 400 {
		t.Fatalf("unknown tag: %d", rec.Code)
	}
	if rec := e.do(t, "POST", "/api/v1/preview/deploy", `{"service":"ghost","tag":"latest"}`); rec.Code != 404 {
		t.Fatalf("unknown service: %d", rec.Code)
	}
	rec = e.do(t, "POST", "/api/v1/preview/deploy", `{"service":"feed","tag":"latest"}`)
	if rec.Code != 200 || e.argo.tagSet["feed"] != "latest" || len(e.argo.synced) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestRunningTag(t *testing.T) {
	for _, c := range []struct {
		app  argocd.App
		want string
	}{
		{argocd.App{}, "latest"},
		{argocd.App{Images: []string{"reg:5050/x:abc"}}, "abc"},
		{argocd.App{Images: []string{"reg:5050/x"}}, "latest"},
		{argocd.App{ImageTag: "pin", Images: []string{"reg:5050/x:abc"}}, "pin"},
	} {
		if got := runningTag(c.app); got != c.want {
			t.Errorf("%+v: %s, want %s", c.app, got, c.want)
		}
	}
}

func TestOAuthFlow(t *testing.T) {
	e := newEnv(t, true)

	if rec := e.do(t, "GET", "/api/v1/services", ""); rec.Code != 401 {
		t.Fatalf("no session: %d", rec.Code)
	}

	rec := e.do(t, "GET", "/api/v1/auth/login", "")
	if rec.Code != 302 {
		t.Fatalf("login: %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	state := loc[strings.Index(loc, "state=")+6:]
	stateCookie := rec.Result().Cookies()[0]

	// wrong state
	if rec := e.do(t, "GET", "/api/v1/auth/callback?code=good&state=evil", "", stateCookie); rec.Code != 400 {
		t.Fatalf("csrf: %d", rec.Code)
	}

	rec = e.do(t, "GET", "/api/v1/auth/callback?code=good&state="+state, "", stateCookie)
	if rec.Code != 302 {
		t.Fatalf("callback: %d %s", rec.Code, rec.Body)
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie && c.Value != "" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no session cookie")
	}

	rec = e.do(t, "GET", "/api/v1/auth/me", "", session)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"login":"Zwelakhe-git"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	e.do(t, "POST", "/api/v1/services", `{"service_name":"feed"}`, session)
	if e.git.authors[0] != "Zwelakhe-git" {
		t.Fatal("commit author must be the signed-in user")
	}
}

func TestOAuthAllowList(t *testing.T) {
	e := newEnv(t, true)
	e.srv.Cfg.AllowedUsers = []string{"someone-else"}
	rec := e.do(t, "GET", "/api/v1/auth/login", "")
	loc := rec.Header().Get("Location")
	state := loc[strings.Index(loc, "state=")+6:]
	rec = e.do(t, "GET", "/api/v1/auth/callback?code=good&state="+state, "", rec.Result().Cookies()[0])
	if rec.Code != 403 {
		t.Fatalf("%d", rec.Code)
	}
}

func TestUnknownAPI(t *testing.T) {
	e := newEnv(t, false)
	if rec := e.do(t, "GET", "/api/v1/nope", ""); rec.Code != 404 || detail(rec) == "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
