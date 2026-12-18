package sonarcloud

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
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

	mu               sync.Mutex
	organizationID   string
	organizationUUID string
	enterpriseID     string
}

func newV2Client(organization, token string) *v2Client {
	return &v2Client{http: &http.Client{}, baseURL: v2API, token: token, organization: organization}
}

// do sends a request to the v2 API. body is JSON-encoded when not nil, and the response is decoded into out when not nil.
func (c *v2Client) do(method, path string, query url.Values, body, out any) error {
	return c.send(method, path, query, "application/json", body, out)
}

// mergePatch sends a PATCH request with an RFC 7396 merge-patch body, for endpoints that only accept application/merge-patch+json.
func (c *v2Client) mergePatch(path string, body, out any) error {
	return c.send(http.MethodPatch, path, nil, "application/merge-patch+json", body, out)
}

func (c *v2Client) send(method, path string, query url.Values, contentType string, body, out any) error {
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
		req.Header.Set("Content-Type", contentType)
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

// OrganizationID resolves the ID of the configured organization, which v2 endpoints use instead of its key.
// Some v2 endpoints require the organization's UUID instead, see OrganizationUUID.
func (c *v2Client) OrganizationID() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.lookupOrganization(); err != nil {
		return "", err
	}
	return c.organizationID, nil
}

// OrganizationUUID resolves the UUID (uuidV4) of the configured organization.
func (c *v2Client) OrganizationUUID() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.lookupOrganization(); err != nil {
		return "", err
	}
	if c.organizationUUID == "" {
		return "", fmt.Errorf("organization %q has no UUID", c.organization)
	}
	return c.organizationUUID, nil
}

// EnterpriseID resolves the UUID of the enterprise the configured organization belongs to.
func (c *v2Client) EnterpriseID() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.enterpriseID != "" {
		return c.enterpriseID, nil
	}
	if err := c.lookupOrganization(); err != nil {
		return "", err
	}

	var links []struct {
		EnterpriseID   string `json:"enterpriseId"`
		OrganizationID string `json:"organizationId"`
	}
	err := c.do(http.MethodGet, "/enterprises/enterprise-organizations", url.Values{"organizationId": {c.organizationID}}, nil, &links)
	if err != nil {
		return "", fmt.Errorf("could not look up the enterprise of organization %q: %w", c.organization, err)
	}
	for _, l := range links {
		if l.OrganizationID == c.organizationID {
			c.enterpriseID = l.EnterpriseID
			return l.EnterpriseID, nil
		}
	}
	return "", fmt.Errorf("organization %q does not belong to an enterprise", c.organization)
}

// lookupOrganization caches the ID and UUID of the configured organization. c.mu must be held.
func (c *v2Client) lookupOrganization() error {
	if c.organizationID != "" {
		return nil
	}

	var orgs []struct {
		ID     string `json:"id"`
		Key    string `json:"key"`
		UUIDV4 string `json:"uuidV4"`
	}
	err := c.do(http.MethodGet, "/organizations/organizations", url.Values{"organizationKey": {c.organization}}, nil, &orgs)
	if err != nil {
		return fmt.Errorf("could not look up organization %q: %w", c.organization, err)
	}
	for _, o := range orgs {
		if o.Key == c.organization {
			c.organizationID = o.ID
			c.organizationUUID = o.UUIDV4
			return nil
		}
	}
	return fmt.Errorf("organization %q not found", c.organization)
}

// v2Page is the pagination block returned by paginated v2 list endpoints.
type v2Page struct {
	PageIndex int   `json:"pageIndex"`
	PageSize  int   `json:"pageSize"`
	Total     int64 `json:"total"`
}

// v2ListAll pages through a paginated v2 list endpoint and returns the items in the itemsKey field of every page.
// A 404 is returned as errV2NotFound.
func v2ListAll[T any](c *v2Client, path string, query url.Values, itemsKey string) ([]T, error) {
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("pageSize", "100")

	var all []T
	for page := 1; ; page++ {
		q.Set("pageIndex", strconv.Itoa(page))
		var raw map[string]json.RawMessage
		if err := c.do(http.MethodGet, path, q, nil, &raw); err != nil {
			return nil, err
		}
		var items []T
		if b, ok := raw[itemsKey]; ok {
			if err := json.Unmarshal(b, &items); err != nil {
				return nil, fmt.Errorf("could not decode %s: %w", itemsKey, err)
			}
		}
		all = append(all, items...)

		var p v2Page
		if b, ok := raw["page"]; ok {
			if err := json.Unmarshal(b, &p); err != nil {
				return nil, fmt.Errorf("could not decode page: %w", err)
			}
		}
		if len(items) == 0 || p.PageSize <= 0 || int64(page*p.PageSize) >= p.Total {
			return all, nil
		}
	}
}
