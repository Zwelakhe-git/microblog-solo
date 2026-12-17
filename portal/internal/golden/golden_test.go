package golden

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	good := []string{"abc", "post-service", "a1-b2"}
	bad := []string{"", "ab", "Post", "1abc", "abc-", "a--b", "a_b", "with space", strings.Repeat("a", 41)}
	for _, n := range good {
		if err := Validate(n); err != nil {
			t.Errorf("%q: %v", n, err)
		}
	}
	for _, n := range bad {
		if Validate(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
	if Validate("portal") != ErrReserved {
		t.Error("portal must be reserved")
	}
}

func TestRender(t *testing.T) {
	files, err := Render(Params{Name: "feed-service", RepoURL: "https://github.com/me/r.git", Branch: "main",
		ImageRegistry: "reg:5050", Domain: "127.0.0.1.sslip.io"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"services/feed-service/main.go", "services/feed-service/main_test.go", "services/feed-service/go.mod",
		"services/feed-service/Dockerfile", "services/feed-service/.dockerignore", "services/feed-service/README.md",
		"deploy/apps/feed-service.yaml", "deploy/values/feed-service.yaml",
	}
	if len(files) != len(want) {
		t.Fatalf("got %d files: %v", len(files), keys(files))
	}
	for _, p := range want {
		body, ok := files[p]
		if !ok {
			t.Fatalf("missing %s", p)
		}
		if strings.Contains(body, "[[") || strings.Contains(p, "__name__") {
			t.Errorf("%s not fully rendered", p)
		}
		if !Owns("feed-service", p) {
			t.Errorf("Owns(%s) = false", p)
		}
		if strings.HasSuffix(p, ".go") {
			if _, err := parser.ParseFile(token.NewFileSet(), p, body, 0); err != nil {
				t.Errorf("%s does not parse: %v", p, err)
			}
		}
	}
	if !strings.Contains(files["deploy/apps/feed-service.yaml"], "repoURL: https://github.com/me/r.git") ||
		!strings.Contains(files["deploy/values/feed-service.yaml"], "repository: reg:5050/feed-service") ||
		!strings.Contains(files["services/feed-service/go.mod"], "module feed-service") {
		t.Error("parameters not substituted")
	}
}

func TestOwns(t *testing.T) {
	if Owns("feed", "services/feed-service/main.go") || Owns("feed", "deploy/apps/feed-x.yaml") {
		t.Error("prefix of another service must not match")
	}
}

func TestRenderRejectsBadName(t *testing.T) {
	if _, err := Render(Params{Name: "Bad"}); err == nil {
		t.Fatal("want error")
	}
}

func keys(m map[string]string) (k []string) {
	for p := range m {
		k = append(k, p)
	}
	return
}
