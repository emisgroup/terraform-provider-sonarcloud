package sonarcloud

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// checkConfigured adds an error and returns false when the provider has not been configured yet.
func checkConfigured(p sonarcloudProvider, diags *diag.Diagnostics) bool {
	if !p.configured {
		diags.AddError(
			"Provider not configured",
			"The provider hasn't been configured before apply, likely because it depends on an unknown value from another resource.",
		)
		return false
	}
	return true
}

// joinID builds a composite resource ID.
func joinID(parts ...string) string {
	return strings.Join(parts, ",")
}

// splitID splits a composite resource ID created with joinID into exactly n parts.
func splitID(id string, n int, format string) ([]string, error) {
	parts := strings.SplitN(id, ",", n)
	if len(parts) != n {
		return nil, fmt.Errorf("invalid ID %q, expected format %q", id, format)
	}
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("invalid ID %q, expected format %q", id, format)
		}
	}
	return parts, nil
}

// isAPINotFound reports whether err is a SonarCloud API error with status 404.
func isAPINotFound(err error) bool {
	var errResp *sonarcloud.ErrorResponse
	return errors.As(err, &errResp) && errResp.StatusCode == http.StatusNotFound
}
