package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHrmosKintaiCatalogActionsAreSupported(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../services/catalog/hrmos_kintai.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Actions []struct{ Name string } `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Actions) != 43 {
		t.Fatalf("catalog actions = %d, want 43", len(catalog.Actions))
	}
	for _, action := range catalog.Actions {
		if _, ok := hrmosOperations[action.Name]; !ok {
			t.Errorf("action %s has no Go handler", action.Name)
		}
	}
	for name := range hrmosOperations {
		found := false
		for _, action := range catalog.Actions {
			if action.Name == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("operation %s is not in the catalog", name)
		}
	}
}

func TestHrmosKintaiActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hrmos-secret"
	seen := map[string]string{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authentication/token" {
			if got := r.Header.Get("Authorization"); got != "Basic "+base64.StdEncoding.EncodeToString([]byte(secret)) {
				t.Errorf("basic auth = %q", got)
			}
			_, _ = w.Write([]byte(`{"token":"tok-1","expired_at":"2099-01-01T00:00:00Z"}`))
			return
		}
		if got := r.Header.Get("Authorization"); got != "Token tok-1" {
			t.Errorf("authorization = %q", got)
		}
		seen[r.Method+" "+r.URL.Path] = "ok"
		w.Header().Set("X-Total-Count", "1")
		w.Header().Set("X-Total-Page", "2")
		if strings.Contains(r.URL.Path, "work_report_definitions") {
			_, _ = w.Write([]byte(`{"items":[]}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "_csv") {
			_, _ = w.Write([]byte("id,name\n1,Alice\n"))
			return
		}
		if r.Method == "GET" && !strings.Contains(r.URL.Path, "deal_contracts") && !strings.Contains(r.URL.Path, "business_partners") {
			_, _ = w.Write([]byte(`[{"id":"1"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"1"}`))
	})
	upload := func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, mime string) (*models.FileRecord, error) {
		if !strings.HasSuffix(name, ".csv") || len(body) == 0 {
			t.Fatalf("upload = %q %q", name, body)
		}
		return &models.FileRecord{ID: 7, Filename: name}, nil
	}
	executor := NewHrmosKintaiExecutor(upload)
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `","values":{"companyUrl":"acme"}}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hrmos_kintai.list_employees", Credentials: creds,
		Input: map[string]any{"page": 1},
	})
	if err != nil {
		t.Fatalf("list_employees: %v", err)
	}
	if out.(map[string]any)["nextPage"] != 2 || out.(map[string]any)["totalCount"] != 1 {
		t.Fatalf("out = %#v", out)
	}
	for _, tc := range []struct {
		action, key string
		input       map[string]any
	}{
		{"list_daily_attendance", "GET /work_outputs/daily/2026-01-01", map[string]any{"day": "2026-01-01"}},
		{"get_monthly_report_definitions", "GET /work_output_months/work_report_definitions", map[string]any{}},
		{"create_stamp", "POST /stamp_logs", map[string]any{"data": map[string]any{"user_id": "u1"}}},
		{"export_dependent_declaration", "GET /nnc/reports/2026/fuyo_shinkoku_csv", map[string]any{"year": 2026}},
		{"update_contract", "PUT /deal_contracts/c1", map[string]any{"contractId": "c1", "data": map[string]any{"name": "x"}}},
		{"delete_partner_contact", "DELETE /business_partners/p1/business_partner_users/u1", map[string]any{"partnerId": "p1", "contactId": "u1"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hrmos_kintai." + tc.action, Credentials: creds, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := seen[tc.key]; !ok {
			t.Errorf("%s did not hit %s", tc.action, tc.key)
		}
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hrmos_kintai.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hrmos_kintai.list_employees"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hrmos_kintai.list_employees", Credentials: `{"apiKey":"k","values":{"companyUrl":"../evil"}}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestHrmosKintaiErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hrmos-echo-secret"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authentication/token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad ` + secret + `"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	executor := NewHrmosKintaiExecutor(nil)
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "hrmos_kintai.list_employees",
		Credentials: `{"apiKey":"` + secret + `","values":{"companyUrl":"acme"}}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
