// Package argocd reads application status from the Argo CD API and changes
// the image tag of an application (used by Preview Builds).
package argocd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	URL   string
	Token string
	HTTP  *http.Client
}

func New(baseURL, token string) *Client {
	return &Client{URL: baseURL, Token: token, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// App is the part of an Argo CD Application the portal cares about.
type App struct {
	Name     string
	Sync     string // Synced, OutOfSync, Unknown
	Health   string // Healthy, Progressing, Degraded, Missing, ...
	Revision string // git commit Argo CD last synced
	Images   []string
	ImageTag string // image.tag Helm parameter set by Preview Builds; "" = the values file decides

	OperationPhase    string     // Succeeded, Failed, Running, ...
	OperationFinished *time.Time // when the last sync finished
}

type apiApp struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		Source struct {
			Helm struct {
				Parameters []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"parameters"`
			} `json:"helm"`
		} `json:"source"`
	} `json:"spec"`
	Status struct {
		Sync struct {
			Status   string `json:"status"`
			Revision string `json:"revision"`
		} `json:"sync"`
		Health struct {
			Status string `json:"status"`
		} `json:"health"`
		Summary struct {
			Images []string `json:"images"`
		} `json:"summary"`
		OperationState *struct {
			Phase      string     `json:"phase"`
			FinishedAt *time.Time `json:"finishedAt"`
		} `json:"operationState"`
	} `json:"status"`
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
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
		return fmt.Errorf("argocd: %s %s: %d %s", method, path, resp.StatusCode, e.Message)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// List returns the applications matching a label selector, e.g. "microblog-solo/kind=service".
func (c *Client) List(ctx context.Context, selector string) ([]App, error) {
	var res struct {
		Items []apiApp `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/applications?selector="+url.QueryEscape(selector), nil, &res); err != nil {
		return nil, err
	}
	apps := make([]App, 0, len(res.Items))
	for _, it := range res.Items {
		a := App{
			Name:     it.Metadata.Name,
			Sync:     it.Status.Sync.Status,
			Health:   it.Status.Health.Status,
			Revision: it.Status.Sync.Revision,
			Images:   it.Status.Summary.Images,
		}
		for _, p := range it.Spec.Source.Helm.Parameters {
			if p.Name == "image.tag" {
				a.ImageTag = p.Value
			}
		}
		if op := it.Status.OperationState; op != nil {
			a.OperationPhase = op.Phase
			a.OperationFinished = op.FinishedAt
		}
		apps = append(apps, a)
	}
	return apps, nil
}

// SetImageTag pins the application to one image tag via a Helm parameter.
// The root application ignores this field, so the pin survives its syncs
// (see platform/argocd/root.yaml).
func (c *Client) SetImageTag(ctx context.Context, app, tag string) error {
	patch, err := json.Marshal(map[string]any{"spec": map[string]any{"source": map[string]any{"helm": map[string]any{
		"parameters": []map[string]string{{"name": "image.tag", "value": tag}},
	}}}})
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPatch, "/api/v1/applications/"+url.PathEscape(app),
		map[string]string{"name": app, "patch": string(patch), "patchType": "merge"}, nil)
}

// Sync asks Argo CD to deploy now instead of waiting for its next check.
func (c *Client) Sync(ctx context.Context, app string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/applications/"+url.PathEscape(app)+"/sync", map[string]any{}, nil)
}
