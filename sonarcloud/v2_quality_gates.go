package sonarcloud

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/emisgroup/go-sonarcloud/sonarcloud"
	"github.com/emisgroup/go-sonarcloud/sonarcloud/metrics"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The v1 api/qualitygates endpoints are deprecated, so quality gates are managed with the v2 /quality-gates API.
// To keep existing state and configurations valid, resources and data sources still expose the numeric legacy gate ID
// (gate_id) and metric keys; this file maps between them and the v2 identifiers.

// sonarWayName is the name of the built-in quality gate that becomes the default when a managed default gate is unset or deleted.
const sonarWayName = "Sonar way"

type v2QualityGate struct {
	ID       string `json:"id"`
	LegacyID int64  `json:"legacyId"`
	Name     string `json:"name"`
	BuiltIn  bool   `json:"builtIn"`
}

type v2QualityGateCondition struct {
	ID             string `json:"id,omitempty"`
	QualityGateID  string `json:"qualityGateId,omitempty"`
	LegacyMetricID int64  `json:"legacyMetricId"`
	Operator       string `json:"operator"`
	Threshold      string `json:"threshold"`
}

type v2ProjectAssociation struct {
	ID              string `json:"id"`
	QualityGateID   string `json:"qualityGateId"`
	ProjectID       string `json:"projectId"`
	DefaultFallback bool   `json:"defaultFallback"`
}

type v2Project struct {
	ID       string `json:"id"`
	LegacyID string `json:"legacyId"`
	Key      string `json:"key"`
}

func (c *v2Client) listQualityGates() ([]v2QualityGate, error) {
	orgID, err := c.OrganizationID()
	if err != nil {
		return nil, err
	}
	return v2ListAll[v2QualityGate](c, "/quality-gates/quality-gates", url.Values{"organizationId": {orgID}}, "qualityGates")
}

// findQualityGateByRef returns the gate whose legacy ID or v2 ID equals ref.
func findQualityGateByRef(gates []v2QualityGate, ref string) (v2QualityGate, bool) {
	for _, g := range gates {
		if g.ID == ref || strconv.FormatInt(g.LegacyID, 10) == ref {
			return g, true
		}
	}
	return v2QualityGate{}, false
}

func findQualityGateByName(gates []v2QualityGate, name string) (v2QualityGate, bool) {
	for _, g := range gates {
		if g.Name == name {
			return g, true
		}
	}
	return v2QualityGate{}, false
}

// sonarWay returns the built-in Sonar way gate.
func sonarWay(gates []v2QualityGate) (v2QualityGate, bool) {
	for _, g := range gates {
		if g.BuiltIn && g.Name == sonarWayName {
			return g, true
		}
	}
	return v2QualityGate{}, false
}

func (c *v2Client) defaultQualityGateID() (string, error) {
	orgID, err := c.OrganizationID()
	if err != nil {
		return "", err
	}
	var out struct {
		QualityGateID string `json:"qualityGateId"`
	}
	err = c.do(http.MethodGet, "/quality-gates/quality-gates/defaults/"+url.PathEscape(orgID), nil, nil, &out)
	return out.QualityGateID, err
}

func (c *v2Client) setDefaultQualityGate(gateID string) error {
	orgID, err := c.OrganizationID()
	if err != nil {
		return err
	}
	body := map[string]string{"qualityGateId": gateID}
	return c.do(http.MethodPatch, "/quality-gates/quality-gates/defaults/"+url.PathEscape(orgID), nil, body, nil)
}

// resetDefaultQualityGate makes the built-in Sonar way gate the default of the organization.
func (c *v2Client) resetDefaultQualityGate() error {
	gates, err := c.listQualityGates()
	if err != nil {
		return err
	}
	g, ok := sonarWay(gates)
	if !ok {
		return fmt.Errorf("could not find the built-in %q quality gate", sonarWayName)
	}
	return c.setDefaultQualityGate(g.ID)
}

func (c *v2Client) qualityGateConditions(gateID string) ([]v2QualityGateCondition, error) {
	var out struct {
		Conditions []v2QualityGateCondition `json:"conditions"`
	}
	err := c.do(http.MethodGet, "/quality-gates/conditions", url.Values{"qualityGateId": {gateID}}, nil, &out)
	return out.Conditions, err
}

// chunks splits items into slices of at most size elements, for comma-separated query parameters.
func chunks(items []string, size int) [][]string {
	var out [][]string
	for len(items) > size {
		out = append(out, items[:size])
		items = items[size:]
	}
	if len(items) > 0 {
		out = append(out, items)
	}
	return out
}

// projectLegacyIDs maps project keys to the legacy project IDs used by quality gate project associations.
// Keys that do not exist are missing from the result.
func (c *v2Client) projectLegacyIDs(keys []string) (map[string]string, error) {
	orgUUID, err := c.OrganizationUUID()
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(keys))
	for _, chunk := range chunks(keys, 50) {
		q := url.Values{"keys": {strings.Join(chunk, ",")}, "organizationIds": {orgUUID}}
		projects, err := v2ListAll[v2Project](c, "/projects/projects", q, "projects")
		if err != nil && !errors.Is(err, errV2NotFound) {
			return nil, err
		}
		for _, p := range projects {
			result[p.Key] = p.LegacyID
		}
	}
	return result, nil
}

// projectAssociations lists the quality gate associations of the given legacy project IDs.
func (c *v2Client) projectAssociations(projectIDs []string) ([]v2ProjectAssociation, error) {
	orgID, err := c.OrganizationID()
	if err != nil {
		return nil, err
	}
	var all []v2ProjectAssociation
	for _, chunk := range chunks(projectIDs, 50) {
		q := url.Values{"organizationId": {orgID}, "projectIds": {strings.Join(chunk, ",")}}
		items, err := v2ListAll[v2ProjectAssociation](c, "/quality-gates/project-associations", q, "projectAssociations")
		if err != nil && !errors.Is(err, errV2NotFound) {
			return nil, err
		}
		all = append(all, items...)
	}
	return all, nil
}

// metricInfo is the subset of a v1 metric needed to map quality gate conditions.
type metricInfo struct {
	ID        int64
	Key       string
	Direction int
}

// metricIndex maps metric keys to the legacy metric IDs used by v2 quality gate conditions and back.
type metricIndex struct {
	byKey map[string]metricInfo
	byID  map[int64]metricInfo
}

func newMetricIndex(items []metricInfo) metricIndex {
	idx := metricIndex{byKey: map[string]metricInfo{}, byID: map[int64]metricInfo{}}
	for _, m := range items {
		idx.byKey[m.Key] = m
		idx.byID[m.ID] = m
	}
	return idx
}

// loadMetricIndex reads all metrics with the (non-deprecated) v1 api/metrics/search endpoint, the only API that maps
// metric keys to the legacy metric IDs.
func loadMetricIndex(client *sonarcloud.Client) (metricIndex, error) {
	res, err := client.Metrics.SearchAll(metrics.SearchRequest{})
	if err != nil {
		return metricIndex{}, fmt.Errorf("could not list metrics: %w", err)
	}
	items := make([]metricInfo, 0, len(res.Metrics))
	for _, m := range res.Metrics {
		id, err := strconv.ParseInt(m.Id, 10, 64)
		if err != nil {
			continue
		}
		items = append(items, metricInfo{ID: id, Key: m.Key, Direction: int(m.Direction)})
	}
	return newMetricIndex(items), nil
}

func (idx metricIndex) key(id int64) string {
	if m, ok := idx.byID[id]; ok {
		return m.Key
	}
	return strconv.FormatInt(id, 10)
}

// defaultOperator returns the operator used when a condition does not configure one: conditions fail when a metric
// whose higher values are better (direction 1, such as coverage) is lower than the threshold, and when any other
// metric is greater than the threshold.
func (idx metricIndex) defaultOperator(key string) string {
	if m, ok := idx.byKey[key]; ok && m.Direction == 1 {
		return "LT"
	}
	return "GT"
}

// conditionRequest builds the v2 request for a condition of the resource model.
func (idx metricIndex) conditionRequest(c Condition) (v2QualityGateCondition, error) {
	key := c.Metric.ValueString()
	m, ok := idx.byKey[key]
	if !ok {
		return v2QualityGateCondition{}, fmt.Errorf("unknown metric %q", key)
	}
	op := c.Op.ValueString()
	if c.Op.IsNull() || c.Op.IsUnknown() || op == "" {
		op = idx.defaultOperator(key)
	}
	return v2QualityGateCondition{LegacyMetricID: m.ID, Operator: op, Threshold: c.Error.ValueString()}, nil
}

// conditionID converts a v2 condition ID, which is numeric for all existing conditions, to the Float64 ID of the schema.
func conditionID(id string) types.Float64 {
	f, err := strconv.ParseFloat(id, 64)
	if err != nil {
		return types.Float64Null()
	}
	return types.Float64Value(f)
}

// qualityGateModel converts a v2 gate and its conditions to the model shared by the quality gate resource and data sources.
// prev holds previously known conditions by metric key: when a condition did not configure an operator and the API returns the
// default operator, the operator stays null so the configuration does not show a difference.
func qualityGateModel(g v2QualityGate, conditions []v2QualityGateCondition, defaultID string, idx metricIndex, prev map[string]Condition) QualityGate {
	result := QualityGate{
		ID:        types.StringValue(strconv.FormatInt(g.LegacyID, 10)),
		GateId:    types.Float64Value(float64(g.LegacyID)),
		Name:      types.StringValue(g.Name),
		IsBuiltIn: types.BoolValue(g.BuiltIn),
		IsDefault: types.BoolValue(g.ID == defaultID),
	}
	for _, c := range conditions {
		key := idx.key(c.LegacyMetricID)
		op := types.StringValue(c.Operator)
		if p, ok := prev[key]; ok && p.Op.IsNull() && c.Operator == idx.defaultOperator(key) {
			op = types.StringNull()
		}
		result.Conditions = append(result.Conditions, Condition{
			ID:     conditionID(c.ID),
			Metric: types.StringValue(key),
			Op:     op,
			Error:  types.StringValue(c.Threshold),
		})
	}
	return result
}

func conditionsByMetric(conditions []Condition) map[string]Condition {
	m := make(map[string]Condition, len(conditions))
	for _, c := range conditions {
		m[c.Metric.ValueString()] = c
	}
	return m
}

// readQualityGate reads a gate with its conditions and default status.
func readQualityGate(c *v2Client, g v2QualityGate, idx metricIndex, prev map[string]Condition) (QualityGate, error) {
	conditions, err := c.qualityGateConditions(g.ID)
	if err != nil {
		return QualityGate{}, err
	}
	defaultID, err := c.defaultQualityGateID()
	if err != nil {
		return QualityGate{}, err
	}
	return qualityGateModel(g, conditions, defaultID, idx, prev), nil
}
