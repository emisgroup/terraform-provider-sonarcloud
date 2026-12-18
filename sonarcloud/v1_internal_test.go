package sonarcloud

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestV1InternalClient(t *testing.T, h http.HandlerFunc) *v1InternalClient {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := newV1InternalClient("my-org", "secret")
	c.baseURL = srv.URL
	return c
}

func TestV1InternalRepositoryIsCached(t *testing.T) {
	calls := 0
	c := newTestV1InternalClient(t, func(w http.ResponseWriter, r *http.Request) {
		if user, _, _ := r.BasicAuth(); user != "secret" || r.URL.Query().Get("organization") != "my-org" {
			t.Errorf("unexpected request: user=%q query=%v", user, r.URL.Query())
		}
		calls++
		fmt.Fprint(w, `{"repositories":[{"slug":"my-org/Repo","installationKey":"my-org/Repo|42","linkedProjects":[]}]}`)
	})

	repo, err := c.Repository("my-org/repo")
	if err != nil || repo.InstallationKey != "my-org/Repo|42" {
		t.Fatalf("Repository() = %+v, %v", repo, err)
	}
	if _, err := c.Repository("my-org/missing"); err == nil {
		t.Error("expected an error for a repository the installation cannot see")
	}
	if calls != 1 {
		t.Errorf("list_repositories called %d times, want 1", calls)
	}
}

func TestV1InternalProvisionProject(t *testing.T) {
	c := newTestV1InternalClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Method != http.MethodPost || r.PostForm.Get("installationKeys") != "my-org/repo|42" || r.PostForm.Get("organization") != "my-org" {
			t.Errorf("unexpected request: %s %v", r.Method, r.PostForm)
		}
		fmt.Fprint(w, `{"projects":[{"projectKey":"my-org_repo","installationKey":"my-org/repo|42"}],"failures":[]}`)
	})

	key, err := c.ProvisionProject("my-org/repo|42")
	if err != nil || key != "my-org_repo" {
		t.Fatalf("ProvisionProject() = %q, %v", key, err)
	}
}

func TestV1InternalNavigation(t *testing.T) {
	c := newTestV1InternalClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("component") {
		case "bound":
			fmt.Fprint(w, `{"key":"bound","autoscanEnabled":true,"alm":{"key":"github","url":"https://github.com/my-org/repo"}}`)
		case "fail":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "denied")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	nav, err := c.Navigation("bound")
	if err != nil || !nav.AutoscanEnabled || githubRepositoryFromURL(nav.Alm.URL) != "my-org/repo" {
		t.Fatalf("Navigation() = %+v, %v", nav, err)
	}
	if _, err := c.Navigation("missing"); !errors.Is(err, errV1NotFound) {
		t.Errorf("expected errV1NotFound, got %v", err)
	}
	if _, err := c.Navigation("fail"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("expected status error, got %v", err)
	}
}
