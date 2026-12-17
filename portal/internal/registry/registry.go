// Package registry lists image tags from a Docker registry (Registry HTTP API v2).
package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"
)

type Client struct {
	URL  string
	HTTP *http.Client
}

func New(baseURL string) *Client {
	return &Client{URL: baseURL, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Tags returns the tags of one image, newest first. platform/build.sh names
// tags YYYYMMDD-HHMM-<commit>, so sorting by name sorts by time; "latest"
// goes first. An image that was never pushed has no tags (not an error).
func (c *Client) Tags(ctx context.Context, repo string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/v2/"+repo+"/tags/list", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return []string{}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("registry: %s: %d", repo, resp.StatusCode)
	}
	var out struct {
		Tags []string `json:"tags"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	tags := out.Tags
	if tags == nil {
		tags = []string{}
	}
	sort.Slice(tags, func(i, j int) bool {
		if (tags[i] == "latest") != (tags[j] == "latest") {
			return tags[i] == "latest"
		}
		return tags[i] > tags[j]
	})
	return tags, nil
}
