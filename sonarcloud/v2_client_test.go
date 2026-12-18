package sonarcloud

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newTestV2Client(t *testing.T, h http.HandlerFunc) *v2Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := newV2Client("my-org", "secret")
	c.baseURL = srv.URL
	return c
}

func TestV2ClientDo(t *testing.T) {
	c := newTestV2Client(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/echo":
			if r.Header.Get("Content-Type") != "application/json" || r.URL.Query().Get("q") != "1" {
				t.Errorf("unexpected request: %s %v", r.Header.Get("Content-Type"), r.URL.Query())
			}
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			_ = json.NewEncoder(w).Encode(map[string]string{"echo": in["name"]})
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("bad input"))
		}
	})

	var out map[string]string
	if err := c.do(http.MethodPost, "/echo", url.Values{"q": {"1"}}, map[string]string{"name": "x"}, &out); err != nil {
		t.Fatal(err)
	}
	if out["echo"] != "x" {
		t.Errorf("echo = %q", out["echo"])
	}

	if err := c.do(http.MethodGet, "/missing", nil, nil, nil); !errors.Is(err, errV2NotFound) {
		t.Errorf("expected errV2NotFound, got %v", err)
	}

	err := c.do(http.MethodDelete, "/fail", nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "bad input") {
		t.Errorf("expected status error, got %v", err)
	}
}

func TestV2OrganizationIDCached(t *testing.T) {
	calls := 0
	c := newTestV2Client(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/organizations/organizations" || r.URL.Query().Get("organizationKey") != "my-org" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`[{"id":"other-id","key":"other"},{"id":"org-uuid","key":"my-org"}]`))
	})

	for i := 0; i < 2; i++ {
		id, err := c.OrganizationID()
		if err != nil || id != "org-uuid" {
			t.Fatalf("OrganizationID() = %q, %v", id, err)
		}
	}
	if calls != 1 {
		t.Errorf("expected 1 request, got %d", calls)
	}
}
