// Package golden is the "Golden Path": the files every new service starts with.
//
// The template folder mirrors the repository. A "__name__" in a path becomes the
// service name. Files ending in .tmpl go through text/template with [[ ]] as
// delimiters (so Helm-style {{ }} could pass through untouched); the suffix is dropped.
package golden

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"text/template"
)

//go:embed all:template
var templateFS embed.FS

var (
	ErrInvalidName = errors.New("service name must be 3-40 characters: lowercase letters, digits and dashes, starting with a letter")
	ErrReserved    = errors.New("this name is reserved")

	nameRe   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)
	reserved = map[string]bool{"portal": true, "argocd": true, "platform": true, "registry": true}
)

func Validate(name string) error {
	if !nameRe.MatchString(name) || strings.Contains(name, "--") {
		return ErrInvalidName
	}
	if reserved[name] {
		return ErrReserved
	}
	return nil
}

type Params struct {
	Name          string
	RepoURL       string // https://github.com/owner/repo.git
	Branch        string
	ImageRegistry string // k3d-microblog-registry:5050
	Domain        string // 127.0.0.1.sslip.io
}

// Render returns repo path -> file content for a new service.
func Render(p Params) (map[string]string, error) {
	if err := Validate(p.Name); err != nil {
		return nil, err
	}
	out := map[string]string{}
	err := fs.WalkDir(templateFS, "template", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := templateFS.ReadFile(path)
		if err != nil {
			return err
		}
		target := strings.ReplaceAll(strings.TrimPrefix(path, "template/"), "__name__", p.Name)
		if strings.HasSuffix(target, ".tmpl") {
			target = strings.TrimSuffix(target, ".tmpl")
			t, err := template.New(path).Delims("[[", "]]").Option("missingkey=error").Parse(string(raw))
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			var buf bytes.Buffer
			if err := t.Execute(&buf, p); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			raw = buf.Bytes()
		}
		out[target] = string(raw)
		return nil
	})
	return out, err
}

// Owns reports whether a repository path belongs to the service: deleting the
// service deletes exactly these paths.
func Owns(name, path string) bool {
	return strings.HasPrefix(path, "services/"+name+"/") ||
		path == "deploy/apps/"+name+".yaml" ||
		path == "deploy/values/"+name+".yaml"
}
