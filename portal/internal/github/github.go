// Package github talks to the GitHub REST API with plain net/http:
// the portal commits new services straight into the repository, without git on disk.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type Client struct {
	API    string // https://api.github.com
	Web    string // https://github.com
	Repo   string // owner/name
	Branch string
	Token  string
	HTTP   *http.Client
}

func New(api, web, repo, branch, token string) *Client {
	return &Client{API: api, Web: web, Repo: repo, Branch: branch, Token: token,
		HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// StatusError is a non-2xx answer from GitHub.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string { return fmt.Sprintf("github: %d %s", e.Status, e.Message) }

func IsStatus(err error, status int) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == status
}

// do sends a request and decodes the JSON answer into out (when out is not nil).
func (c *Client) do(ctx context.Context, method, rawURL, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return err
	}
	if strings.Contains(rawURL, "/login/oauth/") {
		req.Header.Set("Accept", "application/json") // the OAuth endpoint answers form-encoded otherwise
	} else {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e)
		return &StatusError{Status: resp.StatusCode, Message: e.Message}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) repoURL(format string, args ...any) string {
	return c.API + "/repos/" + c.Repo + fmt.Sprintf(format, args...)
}

// head returns the branch's latest commit and that commit's tree.
func (c *Client) head(ctx context.Context) (commit, tree string, err error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err = c.do(ctx, http.MethodGet, c.repoURL("/git/ref/heads/%s", url.PathEscape(c.Branch)), c.Token, nil, &ref); err != nil {
		return "", "", err
	}
	var cm struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err = c.do(ctx, http.MethodGet, c.repoURL("/git/commits/%s", ref.Object.SHA), c.Token, nil, &cm); err != nil {
		return "", "", err
	}
	return ref.Object.SHA, cm.Tree.SHA, nil
}

// Paths lists every file in the branch whose path starts with prefix.
func (c *Client) Paths(ctx context.Context, prefix string) ([]string, error) {
	_, tree, err := c.head(ctx)
	if err != nil {
		return nil, err
	}
	var t struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoURL("/git/trees/%s?recursive=1", tree), c.Token, nil, &t); err != nil {
		return nil, err
	}
	if t.Truncated {
		return nil, errors.New("github: repository tree too large to list")
	}
	var out []string
	for _, e := range t.Tree {
		if e.Type == "blob" && strings.HasPrefix(e.Path, prefix) {
			out = append(out, e.Path)
		}
	}
	return out, nil
}

type Author struct {
	Name  string
	Email string
}

// Commit makes one commit on the branch. changes maps path -> new content;
// a nil content deletes the file. If someone pushed in between, it retries
// on top of the new head, so other commits are never overwritten.
func (c *Client) Commit(ctx context.Context, message string, author Author, changes map[string]*string) (string, error) {
	paths := make([]string, 0, len(changes))
	for p := range changes {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	// GitHub reads an entry with "content" as a new or changed file, and an
	// entry with "sha": null (and no content) as a deleted file.
	entries := make([]map[string]any, 0, len(paths))
	for _, p := range paths {
		e := map[string]any{"path": p, "mode": "100644", "type": "blob"}
		if content := changes[p]; content != nil {
			e["content"] = *content
		} else {
			e["sha"] = nil
		}
		entries = append(entries, e)
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		parent, baseTree, err := c.head(ctx)
		if err != nil {
			return "", err
		}
		var tree struct {
			SHA string `json:"sha"`
		}
		if err := c.do(ctx, http.MethodPost, c.repoURL("/git/trees"), c.Token,
			map[string]any{"base_tree": baseTree, "tree": entries}, &tree); err != nil {
			return "", err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var commit struct {
			SHA string `json:"sha"`
		}
		if err := c.do(ctx, http.MethodPost, c.repoURL("/git/commits"), c.Token, map[string]any{
			"message": message,
			"tree":    tree.SHA,
			"parents": []string{parent},
			"author":  map[string]string{"name": author.Name, "email": author.Email, "date": now},
		}, &commit); err != nil {
			return "", err
		}
		err = c.do(ctx, http.MethodPatch, c.repoURL("/git/refs/heads/%s", url.PathEscape(c.Branch)), c.Token,
			map[string]any{"sha": commit.SHA, "force": false}, nil)
		if err == nil {
			return commit.SHA, nil
		}
		if !IsStatus(err, http.StatusUnprocessableEntity) { // 422 = not a fast-forward
			return "", err
		}
		lastErr = err
	}
	return "", fmt.Errorf("github: branch kept moving, gave up: %w", lastErr)
}

// --- GitHub login (OAuth web flow) ---

// AuthorizeURL is where the browser is sent to sign in with GitHub.
func (c *Client) AuthorizeURL(clientID, redirectURI, state string) string {
	q := url.Values{"client_id": {clientID}, "redirect_uri": {redirectURI}, "state": {state}, "scope": {"read:user"}}
	return c.Web + "/login/oauth/authorize?" + q.Encode()
}

// Exchange turns the one-time code from the callback into the user's login.
func (c *Client) Exchange(ctx context.Context, clientID, clientSecret, code, redirectURI string) (string, error) {
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error_description"`
	}
	err := c.do(ctx, http.MethodPost, c.Web+"/login/oauth/access_token", "", map[string]string{
		"client_id": clientID, "client_secret": clientSecret, "code": code, "redirect_uri": redirectURI,
	}, &tok)
	if err != nil {
		return "", err
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("github login: %s", tok.Error)
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := c.do(ctx, http.MethodGet, c.API+"/user", tok.AccessToken, nil, &user); err != nil {
		return "", err
	}
	return user.Login, nil
}
