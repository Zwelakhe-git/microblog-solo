package config

import "testing"

func set(t *testing.T, kv map[string]string) {
	for _, k := range []string{"PORT", "GITHUB_REPO", "GITHUB_TOKEN", "GITHUB_OAUTH_CLIENT_ID",
		"GITHUB_OAUTH_CLIENT_SECRET", "SESSION_SECRET", "ALLOWED_USERS", "POLL_INTERVAL", "TZ"} {
		t.Setenv(k, "")
	}
	for k, v := range kv {
		t.Setenv(k, v)
	}
}

func TestDefaults(t *testing.T) {
	set(t, map[string]string{"GITHUB_REPO": "me/microblog-solo", "GITHUB_TOKEN": "x"})
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8090" || c.GitHubBranch != "main" || c.OAuthEnabled() {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.RepoURL() != "https://github.com/me/microblog-solo.git" {
		t.Fatal(c.RepoURL())
	}
}

func TestMissing(t *testing.T) {
	set(t, nil)
	if _, err := Load(); err == nil {
		t.Fatal("want error")
	}
}

func TestOAuthNeedsSecrets(t *testing.T) {
	set(t, map[string]string{"GITHUB_REPO": "me/r", "GITHUB_TOKEN": "x", "GITHUB_OAUTH_CLIENT_ID": "id"})
	if _, err := Load(); err == nil {
		t.Fatal("want error without client secret and session secret")
	}
}

func TestAllowedUsers(t *testing.T) {
	set(t, map[string]string{"GITHUB_REPO": "me/r", "GITHUB_TOKEN": "x", "ALLOWED_USERS": " Alice, bob ,,"})
	c, _ := Load()
	if len(c.AllowedUsers) != 2 || c.AllowedUsers[0] != "alice" {
		t.Fatal(c.AllowedUsers)
	}
}

func TestBadRepo(t *testing.T) {
	set(t, map[string]string{"GITHUB_REPO": "noslash", "GITHUB_TOKEN": "x"})
	if _, err := Load(); err == nil {
		t.Fatal("want error")
	}
}
