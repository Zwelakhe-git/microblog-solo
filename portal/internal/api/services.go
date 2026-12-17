package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"microblog-solo/portal/internal/argocd"
	"microblog-solo/portal/internal/github"
	"microblog-solo/portal/internal/golden"
	"microblog-solo/portal/internal/store"
)

// serviceView is one row of the Service Catalog: the portal's record plus
// what Argo CD says right now.
type serviceView struct {
	store.Service
	SyncStatus   *string  `json:"sync_status"`
	HealthStatus *string  `json:"health_status"`
	Revision     string   `json:"revision,omitempty"`
	Images       []string `json:"images"`
	URL          string   `json:"url"`
	ArgoURL      string   `json:"argocd_url"`
	RepoURL      string   `json:"repo_url"`
}

// appsByName asks Argo CD for all service applications. If Argo CD is down
// the catalog still works, just without statuses.
func (s *Server) appsByName(r *http.Request) (map[string]argocd.App, error) {
	apps, err := s.Argo.List(r.Context(), ServiceSelector)
	if err != nil {
		slog.Warn("argocd unavailable", "err", err)
		return map[string]argocd.App{}, err
	}
	m := make(map[string]argocd.App, len(apps))
	for _, a := range apps {
		m[a.Name] = a
	}
	return m, nil
}

func (s *Server) view(sv store.Service, apps map[string]argocd.App) serviceView {
	v := serviceView{
		Service: sv,
		Images:  []string{},
		URL:     "http://" + sv.Name + "." + s.Cfg.Domain,
		ArgoURL: s.Cfg.ArgoPublicURL + "/applications/argocd/" + sv.Name,
		RepoURL: s.Cfg.GitHubWeb + "/" + s.Cfg.GitHubRepo + "/tree/" + s.Cfg.GitHubBranch + "/services/" + sv.Name,
	}
	if a, ok := apps[sv.Name]; ok {
		v.SyncStatus, v.HealthStatus = &a.Sync, &a.Health
		v.Revision = a.Revision
		if a.Images != nil {
			v.Images = a.Images
		}
	}
	return v
}

func (s *Server) listServices(w http.ResponseWriter, r *http.Request) {
	apps, _ := s.appsByName(r)
	out := []serviceView{}
	for _, sv := range s.Store.Services() {
		out = append(out, s.view(sv, apps))
	}
	writeJSON(w, http.StatusOK, out)
}

func author(login string) github.Author {
	return github.Author{Name: login, Email: login + "@users.noreply.github.com"}
}

// createService is the Golden Path: render the template and commit it.
// Argo CD notices the new deploy/apps/<name>.yaml on its own.
func (s *Server) createService(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"service_name"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := golden.Validate(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	user := userFrom(r)

	s.gitMu.Lock()
	defer s.gitMu.Unlock()

	if _, ok := s.Store.Service(in.Name); ok {
		writeError(w, http.StatusConflict, fmt.Sprintf("service %q already exists", in.Name))
		return
	}
	existing, err := s.Git.Paths(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusBadGateway, "cannot read the repository: "+err.Error())
		return
	}
	for _, p := range existing {
		if golden.Owns(in.Name, p) {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s already exists in the repository", p))
			return
		}
	}

	files, err := golden.Render(golden.Params{
		Name: in.Name, RepoURL: s.Cfg.RepoURL(), Branch: s.Cfg.GitHubBranch,
		ImageRegistry: s.Cfg.ImageRegistry, Domain: s.Cfg.Domain,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	changes := make(map[string]*string, len(files))
	for p, body := range files {
		changes[p] = &body
	}
	sha, err := s.Git.Commit(r.Context(), fmt.Sprintf("feat(%s): create service via portal", in.Name), author(user), changes)
	if err != nil {
		_ = s.Store.AddEvent(store.Event{Service: in.Name, Type: store.EventError, Actor: user, Message: "create failed: " + err.Error()})
		writeError(w, http.StatusBadGateway, "could not commit to GitHub: "+err.Error())
		return
	}

	sv := store.Service{Name: in.Name, Author: user, CreatedAt: s.now()}
	if err := s.Store.PutService(sv); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.Store.AddEvent(store.Event{Service: in.Name, Type: store.EventCreated, Actor: user,
		Message: fmt.Sprintf("Golden Path commit %.7s with %d files", sha, len(files))})
	writeJSON(w, http.StatusCreated, s.view(sv, nil))
}

// deleteService removes the service's files in one commit. The root
// application prunes deploy/apps/<name>.yaml, and the Application's finalizer
// makes Argo CD delete the Deployment, Service and Ingress with it.
func (s *Server) deleteService(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	user := userFrom(r)

	s.gitMu.Lock()
	defer s.gitMu.Unlock()

	_, known := s.Store.Service(name)
	all, err := s.Git.Paths(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusBadGateway, "cannot read the repository: "+err.Error())
		return
	}
	changes := map[string]*string{}
	for _, p := range all {
		if golden.Owns(name, p) {
			changes[p] = nil
		}
	}
	if !known && len(changes) == 0 {
		writeError(w, http.StatusNotFound, "no such service")
		return
	}
	if len(changes) > 0 {
		if _, err := s.Git.Commit(r.Context(), fmt.Sprintf("chore(%s): delete service via portal", name), author(user), changes); err != nil {
			writeError(w, http.StatusBadGateway, "could not commit to GitHub: "+err.Error())
			return
		}
	}
	if err := s.Store.DeleteService(name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.Store.AddEvent(store.Event{Service: name, Type: store.EventDeleted, Actor: user,
		Message: fmt.Sprintf("removed %d files; Argo CD prunes the deployment", len(changes))})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) serviceEvents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.Events(r.PathValue("name")))
}

func (s *Server) allEvents(w http.ResponseWriter, r *http.Request) {
	ev := s.Store.Events("")
	if len(ev) > 100 {
		ev = ev[:100]
	}
	writeJSON(w, http.StatusOK, ev)
}

// --- dashboard ---

type statsView struct {
	TotalServices   int      `json:"total_services"`
	HealthyServices int      `json:"healthy_services"`
	TotalEvents     int      `json:"total_events"`
	TimeToDeployMin *float64 `json:"time_to_first_deploy_minutes"` // null until something deployed
	DeploysPerDay   [7]int   `json:"deploys_this_week"`            // Monday..Sunday
	ArgoAvailable   bool     `json:"argocd_available"`
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	apps, err := s.appsByName(r)
	services := s.Store.Services()
	events := s.Store.Events("")

	st := statsView{TotalServices: len(services), TotalEvents: len(events), ArgoAvailable: err == nil}

	var sum time.Duration
	var n int
	for _, sv := range services {
		if a, ok := apps[sv.Name]; ok && a.Health == "Healthy" {
			st.HealthyServices++
		}
		if sv.DeployedAt != nil {
			sum += sv.DeployedAt.Sub(sv.CreatedAt)
			n++
		}
	}
	if n > 0 {
		avg := (sum / time.Duration(n)).Minutes()
		st.TimeToDeployMin = &avg
	}

	// Week starts on Monday, in the portal's time zone.
	now := s.now().In(s.Cfg.Location)
	day := (int(now.Weekday()) + 6) % 7 // Monday = 0
	weekStart := time.Date(now.Year(), now.Month(), now.Day()-day, 0, 0, 0, 0, s.Cfg.Location)
	for _, e := range events {
		if e.Type != store.EventDeployed && e.Type != store.EventPreviewDeploy {
			continue
		}
		at := e.At.In(s.Cfg.Location)
		if at.Before(weekStart) || !at.Before(weekStart.AddDate(0, 0, 7)) {
			continue
		}
		st.DeploysPerDay[(int(at.Weekday())+6)%7]++
	}
	writeJSON(w, http.StatusOK, st)
}

// --- preview builds ---

type imageView struct {
	Service    string   `json:"service"`
	Tags       []string `json:"tags"`
	CurrentTag string   `json:"current_tag"`
	Pinned     bool     `json:"pinned"` // set on the Preview Builds page; CI deploys do not override it
	Error      string   `json:"error,omitempty"`
}

func (s *Server) previewImages(w http.ResponseWriter, r *http.Request) {
	apps, _ := s.appsByName(r)
	out := []imageView{}
	for _, sv := range s.Store.Services() {
		v := imageView{Service: sv.Name, Tags: []string{}, CurrentTag: "latest"}
		if a, ok := apps[sv.Name]; ok {
			v.CurrentTag = runningTag(a)
			v.Pinned = a.ImageTag != ""
		}
		tags, err := s.Registry.Tags(r.Context(), sv.Name)
		if err != nil {
			v.Error = err.Error()
		} else {
			v.Tags = tags
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// runningTag is the tag Argo CD runs: the Preview Builds pin if there is one,
// otherwise the tag of the deployed image (from deploy/values, set by CI).
func runningTag(a argocd.App) string {
	if a.ImageTag != "" {
		return a.ImageTag
	}
	for _, img := range a.Images {
		if i := strings.LastIndex(img, ":"); i > strings.LastIndex(img, "/") {
			return img[i+1:]
		}
	}
	return "latest"
}

func (s *Server) previewDeploy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Service string `json:"service"`
		Tag     string `json:"tag"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := s.Store.Service(in.Service); !ok {
		writeError(w, http.StatusNotFound, "no such service")
		return
	}
	tags, err := s.Registry.Tags(r.Context(), in.Service)
	if err != nil {
		writeError(w, http.StatusBadGateway, "registry: "+err.Error())
		return
	}
	found := false
	for _, t := range tags {
		found = found || t == in.Tag
	}
	if !found {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("image %s:%s is not in the registry", in.Service, in.Tag))
		return
	}
	if err := s.Argo.SetImageTag(r.Context(), in.Service, in.Tag); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := s.Argo.Sync(r.Context(), in.Service); err != nil {
		// The tag is set; Argo CD will still deploy it on its next check.
		slog.Warn("sync request failed", "service", in.Service, "err", err)
	}
	_ = s.Store.AddEvent(store.Event{Service: in.Service, Type: store.EventPreviewDeploy, Actor: userFrom(r),
		Message: "deploy image tag " + in.Tag})
	writeJSON(w, http.StatusOK, map[string]string{"message": fmt.Sprintf("%s is deploying %s", in.Service, in.Tag)})
}

// --- settings ---

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"user":           userFrom(r),
		"auth_enabled":   s.Cfg.OAuthEnabled(),
		"repo":           s.Cfg.GitHubRepo,
		"branch":         s.Cfg.GitHubBranch,
		"repo_url":       s.Cfg.GitHubWeb + "/" + s.Cfg.GitHubRepo,
		"argocd_url":     s.Cfg.ArgoPublicURL,
		"image_registry": s.Cfg.ImageRegistry,
		"domain":         s.Cfg.Domain,
		"poll_interval":  s.Cfg.PollInterval.String(),
	})
}

// --- watcher ---

// Watch polls Argo CD and turns status changes into events: the first
// Healthy after creation ("time to first deploy") and every finished sync.
func (s *Server) Watch(stop <-chan struct{}) {
	t := time.NewTicker(s.Cfg.PollInterval)
	defer t.Stop()
	for {
		s.pollOnce()
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

var errNoArgo = errors.New("argocd unavailable")

func (s *Server) pollOnce() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	apps, err := s.Argo.List(ctx, ServiceSelector)
	if err != nil {
		slog.Warn("watch: argocd unavailable", "err", err)
		return errNoArgo
	}
	for _, a := range apps {
		sv, ok := s.Store.Service(a.Name)
		if !ok {
			continue
		}
		changed := false
		if a.Health == "Healthy" && sv.DeployedAt == nil {
			now := s.now()
			sv.DeployedAt = &now
			changed = true
			_ = s.Store.AddEvent(store.Event{Service: sv.Name, Type: store.EventHealthy, Actor: "argocd",
				Message: fmt.Sprintf("first Healthy %s after creation", now.Sub(sv.CreatedAt).Round(time.Second))})
		}
		if f := a.OperationFinished; f != nil && a.OperationPhase == "Succeeded" &&
			(sv.LastSyncAt == nil || f.After(*sv.LastSyncAt)) {
			t := f.UTC()
			sv.LastSyncAt = &t
			changed = true
			_ = s.Store.AddEvent(store.Event{Service: sv.Name, Type: store.EventDeployed, Actor: "argocd",
				Message: fmt.Sprintf("synced commit %.7s", a.Revision), At: t})
		}
		if changed {
			_ = s.Store.PutService(sv)
		}
	}
	return nil
}
