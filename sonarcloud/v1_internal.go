package sonarcloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// v1API is the base URL of the SonarCloud Web API v1.
const v1API = "https://sonarcloud.io/api"

// errV1NotFound is returned when the v1 API responds with 404.
var errV1NotFound = errors.New("not found")

// v1InternalClient calls the v1 endpoints the SonarCloud UI uses to import projects from GitHub. They are not listed
// in api/webservices/list, so go-sonarcloud cannot generate them, and SonarSource may change them without notice.
type v1InternalClient struct {
	http         *http.Client
	baseURL      string
	token        string
	organization string

	mu           sync.Mutex
	repositories map[string]almRepository
}

type almRepository struct {
	Slug            string `json:"slug"`
	InstallationKey string `json:"installationKey"`
	LinkedProjects  []struct {
		Key string `json:"key"`
	} `json:"linkedProjects"`
}

// componentNavigation is the subset of api/navigation/component used by the provider.
type componentNavigation struct {
	Key             string `json:"key"`
	AutoscanEnabled bool   `json:"autoscanEnabled"`
	Alm             *struct {
		Key string `json:"key"`
		URL string `json:"url"`
	} `json:"alm"`
}

func newV1InternalClient(organization, token string) *v1InternalClient {
	return &v1InternalClient{http: &http.Client{}, baseURL: v1API, token: token, organization: organization}
}

func (c *v1InternalClient) do(method, path string, params url.Values, out any) error {
	u := c.baseURL + path
	var body io.Reader
	if method == http.MethodGet {
		u += "?" + params.Encode()
	} else {
		body = strings.NewReader(params.Encode())
	}

	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return fmt.Errorf("could not create request: %w", err)
	}
	req.SetBasicAuth(c.token, "")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("error trying to execute request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return errV1NotFound
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s %s returned status %d: %s", method, path, resp.StatusCode, msg)
	}

	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("could not decode response: %w", err)
		}
	}
	return nil
}

// Navigation returns the GitHub binding and Automatic Analysis state of a project.
func (c *v1InternalClient) Navigation(projectKey string) (*componentNavigation, error) {
	var out componentNavigation
	if err := c.do(http.MethodGet, "/navigation/component", url.Values{"component": {projectKey}}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Repository looks up a repository visible to the organization's GitHub App installation by its owner/name slug.
// The list is fetched once per provider run because the endpoint ignores filters and is slow for large installations.
func (c *v1InternalClient) Repository(slug string) (*almRepository, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.repositories == nil {
		var out struct {
			Repositories []almRepository `json:"repositories"`
		}
		err := c.do(http.MethodGet, "/alm_integration/list_repositories", url.Values{"organization": {c.organization}}, &out)
		if err != nil {
			return nil, fmt.Errorf("could not list GitHub repositories: %w", err)
		}
		c.repositories = make(map[string]almRepository, len(out.Repositories))
		for _, r := range out.Repositories {
			c.repositories[strings.ToLower(r.Slug)] = r
		}
	}

	r, ok := c.repositories[strings.ToLower(slug)]
	if !ok {
		return nil, fmt.Errorf("repository %q is not visible to the SonarCloud GitHub App installation of organization %q", slug, c.organization)
	}
	return &r, nil
}

// ProvisionProject imports a GitHub repository as a new project bound to it and returns the key SonarCloud assigned.
func (c *v1InternalClient) ProvisionProject(installationKey string) (string, error) {
	var out struct {
		Projects []struct {
			ProjectKey      string `json:"projectKey"`
			InstallationKey string `json:"installationKey"`
		} `json:"projects"`
	}
	params := url.Values{"organization": {c.organization}, "installationKeys": {installationKey}}
	if err := c.do(http.MethodPost, "/alm_integration/provision_projects", params, &out); err != nil {
		return "", err
	}
	for _, p := range out.Projects {
		if p.InstallationKey == installationKey {
			return p.ProjectKey, nil
		}
	}
	return "", fmt.Errorf("SonarCloud did not provision a project for %q", installationKey)
}

// githubRepositoryFromURL converts a binding URL such as https://github.com/owner/name to owner/name.
func githubRepositoryFromURL(u string) string {
	return strings.TrimSuffix(strings.TrimPrefix(u, "https://github.com/"), "/")
}
