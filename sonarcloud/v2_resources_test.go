package sonarcloud

import (
	"encoding/json"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestV2ListAllPagesAndMergePatch(t *testing.T) {
	c := newTestV2Client(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/items":
			if r.URL.Query().Get("filter") != "x" || r.URL.Query().Get("pageSize") != "100" {
				t.Errorf("unexpected query %v", r.URL.Query())
			}
			if r.URL.Query().Get("pageIndex") == "1" {
				_, _ = w.Write([]byte(`{"items":[{"id":"a"}],"page":{"pageIndex":1,"pageSize":1,"total":2}}`))
			} else {
				_, _ = w.Write([]byte(`{"items":[{"id":"b"}],"page":{"pageIndex":2,"pageSize":1,"total":2}}`))
			}
		case "/patch":
			if r.Method != http.MethodPatch || r.Header.Get("Content-Type") != "application/merge-patch+json" {
				t.Errorf("unexpected %s with %q", r.Method, r.Header.Get("Content-Type"))
			}
			_, _ = w.Write([]byte(`{}`))
		}
	})

	items, err := v2ListAll[struct{ ID string }](c, "/items", map[string][]string{"filter": {"x"}}, "items")
	if err != nil || len(items) != 2 || items[0].ID != "a" || items[1].ID != "b" {
		t.Fatalf("v2ListAll = %+v, %v", items, err)
	}
	if err := c.mergePatch("/patch", map[string]any{"description": nil}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestV2EnterpriseID(t *testing.T) {
	c := newTestV2Client(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/organizations/organizations":
			_, _ = w.Write([]byte(`[{"id":"legacy","key":"my-org","uuidV4":"org-uuid"}]`))
		case "/enterprises/enterprise-organizations":
			if r.URL.Query().Get("organizationId") != "legacy" {
				t.Errorf("unexpected query %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`[{"enterpriseId":"ent","organizationId":"legacy"}]`))
		}
	})
	if id, err := c.EnterpriseID(); err != nil || id != "ent" {
		t.Fatalf("EnterpriseID() = %q, %v", id, err)
	}
	if id, err := c.OrganizationUUID(); err != nil || id != "org-uuid" {
		t.Fatalf("OrganizationUUID() = %q, %v", id, err)
	}
}

var testMetrics = newMetricIndex([]metricInfo{
	{ID: 20, Key: "coverage", Direction: 1},
	{ID: 308, Key: "bugs", Direction: -1},
	{ID: 340, Key: "new_duplicated_lines_density", Direction: -1},
})

func TestQualityGateModel(t *testing.T) {
	gate := v2QualityGate{ID: "AXy", LegacyID: 42, Name: "gate"}
	conditions := []v2QualityGateCondition{
		{ID: "35", LegacyMetricID: 20, Operator: "LT", Threshold: "80"},
		{ID: "36", LegacyMetricID: 308, Operator: "GT", Threshold: "0"},
	}
	// coverage was configured without an operator, bugs with an explicit one.
	prev := map[string]Condition{
		"coverage": {Metric: types.StringValue("coverage"), Op: types.StringNull()},
		"bugs":     {Metric: types.StringValue("bugs"), Op: types.StringValue("GT")},
	}

	m := qualityGateModel(gate, conditions, "AXy", testMetrics, prev)
	if m.ID.ValueString() != "42" || m.GateId.ValueFloat64() != 42 || !m.IsDefault.ValueBool() {
		t.Errorf("unexpected gate %+v", m)
	}
	if len(m.Conditions) != 2 {
		t.Fatalf("expected 2 conditions, got %d", len(m.Conditions))
	}
	cov, bugs := m.Conditions[0], m.Conditions[1]
	if cov.ID.ValueFloat64() != 35 || cov.Metric.ValueString() != "coverage" || !cov.Op.IsNull() || cov.Error.ValueString() != "80" {
		t.Errorf("unexpected coverage condition %+v", cov)
	}
	if bugs.Metric.ValueString() != "bugs" || bugs.Op.ValueString() != "GT" {
		t.Errorf("unexpected bugs condition %+v", bugs)
	}

	// Without previous state (data sources and imports) the operator is always set.
	if m := qualityGateModel(gate, conditions, "other", testMetrics, nil); m.Conditions[0].Op.ValueString() != "LT" || m.IsDefault.ValueBool() {
		t.Errorf("unexpected model without state %+v", m)
	}
}

func TestDiffConditionsV2(t *testing.T) {
	current := []v2QualityGateCondition{
		{ID: "1", LegacyMetricID: 20, Operator: "LT", Threshold: "80"},
		{ID: "2", LegacyMetricID: 308, Operator: "GT", Threshold: "0"},
	}
	planned := []Condition{
		{Metric: types.StringValue("coverage"), Op: types.StringNull(), Error: types.StringValue("90")},
		{Metric: types.StringValue("new_duplicated_lines_density"), Op: types.StringNull(), Error: types.StringValue("3")},
	}

	create, update, remove, err := diffConditionsV2(current, planned, testMetrics)
	if err != nil {
		t.Fatal(err)
	}
	if len(create) != 1 || create[0] != (v2QualityGateCondition{LegacyMetricID: 340, Operator: "GT", Threshold: "3"}) {
		t.Errorf("create = %+v", create)
	}
	if len(update) != 1 || update[0] != (v2QualityGateCondition{ID: "1", LegacyMetricID: 20, Operator: "LT", Threshold: "90"}) {
		t.Errorf("update = %+v", update)
	}
	if len(remove) != 1 || remove[0].ID != "2" {
		t.Errorf("remove = %+v", remove)
	}

	if _, _, _, err := diffConditionsV2(nil, []Condition{{Metric: types.StringValue("nope")}}, testMetrics); err == nil {
		t.Error("expected an error for an unknown metric")
	}
}

func TestFindQualityGateByRef(t *testing.T) {
	gates := []v2QualityGate{{ID: "AXy", LegacyID: 42, Name: "gate"}}
	for _, ref := range []string{"42", "AXy"} {
		if g, ok := findQualityGateByRef(gates, ref); !ok || g.ID != "AXy" {
			t.Errorf("findQualityGateByRef(%q) = %+v, %v", ref, g, ok)
		}
	}
	if _, ok := findQualityGateByRef(gates, "43"); ok {
		t.Error("expected no match")
	}
}

func TestQualityGateSelectionSelectProjects(t *testing.T) {
	var deleted, created []string
	c := newTestV2Client(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/organizations/organizations":
			_, _ = w.Write([]byte(`[{"id":"legacy","key":"my-org","uuidV4":"org-uuid"}]`))
		case r.URL.Path == "/projects/projects":
			if r.URL.Query().Get("organizationIds") != "org-uuid" {
				t.Errorf("unexpected query %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"projects":[{"key":"a","legacyId":"1"},{"key":"b","legacyId":"2"},{"key":"c","legacyId":"3"}]}`))
		case r.URL.Path == "/quality-gates/project-associations" && r.Method == http.MethodGet:
			if r.URL.Query().Get("organizationId") != "legacy" || r.URL.Query().Get("projectIds") != "1,2,3" {
				t.Errorf("unexpected query %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"projectAssociations":[
				{"id":"x1","qualityGateId":"other","projectId":"1","defaultFallback":false},
				{"id":"x2","qualityGateId":"gate","projectId":"2","defaultFallback":false},
				{"id":"x3","qualityGateId":"default","projectId":"3","defaultFallback":true}]}`))
		case r.URL.Path == "/quality-gates/project-associations" && r.Method == http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["qualityGateId"] != "gate" {
				t.Errorf("unexpected body %v", body)
			}
			created = append(created, body["projectId"])
			_, _ = w.Write([]byte(`{}`))
		case strings.HasPrefix(r.URL.Path, "/quality-gates/project-associations/") && r.Method == http.MethodDelete:
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/quality-gates/project-associations/"))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	})

	r := &resourceQualityGateSelection{p: sonarcloudProvider{v2: c}}
	if err := r.selectProjects("gate", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(created)
	// a replaces its explicit association to another gate, b is already selected, c falls back to the default.
	if !reflect.DeepEqual(deleted, []string{"x1"}) || !reflect.DeepEqual(created, []string{"1", "3"}) {
		t.Errorf("deleted = %v, created = %v", deleted, created)
	}

	if err := r.selectProjects("gate", []string{"missing"}); err == nil {
		t.Error("expected an error for an unknown project")
	}
}

func TestSelectedKeys(t *testing.T) {
	ids := map[string]string{"a": "1", "b": "2", "c": "3"}
	associations := []v2ProjectAssociation{
		{QualityGateID: "gate", ProjectID: "1"},
		{QualityGateID: "other", ProjectID: "2"},
		{QualityGateID: "gate", ProjectID: "3", DefaultFallback: true},
	}
	got := selectedKeys([]string{"a", "b", "c", "gone"}, ids, associations, "gate")
	if !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Errorf("selectedKeys = %v", got)
	}
}

func TestJSONSemanticValue(t *testing.T) {
	prev := types.StringValue(`[ {"key": "a", "description": null, "groups": []} ]`)
	if got := jsonSemanticValue(json.RawMessage(`[{"groups":[],"key":"a"}]`), prev); !got.Equal(prev) {
		t.Errorf("expected the configured value to be kept, got %s", got)
	}
	api := json.RawMessage(`[{"key":"b"}]`)
	if got := jsonSemanticValue(api, prev); got.ValueString() != string(api) {
		t.Errorf("expected the API value on drift, got %s", got)
	}
}
