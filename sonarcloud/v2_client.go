package sonarcloud

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
)

// v2API is the base URL of the SonarCloud Web API v2, which go-sonarcloud does not cover.
const v2API = "https://api.sonarcloud.io"

// errV2NotFound is returned when the v2 API responds with 404.
var errV2NotFound = errors.New("not found")

type v2Client struct {
	http         *http.Client
	baseURL      string
	token        string
	organization string

	mu             sync.Mutex
	organizationID string
}

func newV2Client(organization, token string) *v2Client {
	return &v2Client{http: &http.Client{}, baseURL: v2API, token: token, organization: organization}
}

// do sends a request to the v2 API. body is JSON-encoded when not nil, and the response is decoded into out when not nil.
func (c *v2Client) do(method, path string, query url.Values, body, out any) error {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}

	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("could not encode request body: %w", err)
		}
		reader = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, u, reader)
	if err != nil {
		return fmt.Errorf("could not create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("error trying to execute request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return errV2NotFound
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

// OrganizationID resolves the UUID of the configured organization, which v2 endpoints use instead of its key.
func (c *v2Client) OrganizationID() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.organizationID != "" {
		return c.organizationID, nil
	}

	var orgs []struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	err := c.do(http.MethodGet, "/organizations/organizations", url.Values{"organizationKey": {c.organization}}, nil, &orgs)
	if err != nil {
		return "", fmt.Errorf("could not look up organization %q: %w", c.organization, err)
	}
	for _, o := range orgs {
		if o.Key == c.organization {
			c.organizationID = o.ID
			return o.ID, nil
		}
	}
	return "", fmt.Errorf("organization %q not found", c.organization)
}
