package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const creditRepairCloudTestCredentials = `{"apiKey":"crc-key","secretKey":"crc-secret"}`

func newCreditRepairCloudTestExecutor(t *testing.T, handler http.HandlerFunc) *creditRepairCloudExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCreditRepairCloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCreditRepairCloudActions(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newCreditRepairCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Method != http.MethodPost || r.URL.Query().Get("apiauthkey") != "crc-key" || r.URL.Query().Get("secretkey") != "crc-secret" {
			t.Errorf("request = %s %s", r.Method, r.URL.RawQuery)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		if !strings.Contains(r.Form.Get("xmlData"), "<crcloud>") {
			t.Errorf("xmlData = %q", r.Form.Get("xmlData"))
		}
		if strings.HasSuffix(r.URL.Path, "viewRecord") {
			_, _ = io.WriteString(w, `<?xml version="1.0"?><response><success>true</success><result><client><id>MQ==</id><name>Ada</name></client></result></response>`)
		} else {
			_, _ = io.WriteString(w, `<?xml version="1.0"?><response><success>true</success><id>MQ==</id></response>`)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"credit_repair_cloud.insert_lead_client", map[string]any{"record": map[string]any{"firstName": "Ada"}}, "id"},
		{"credit_repair_cloud.update_lead_client", map[string]any{"id": "MQ==", "record": map[string]any{"firstName": "Ada"}}, "id"},
		{"credit_repair_cloud.delete_lead_client", map[string]any{"id": "MQ=="}, "id"},
		{"credit_repair_cloud.view_lead_client", map[string]any{"id": "MQ=="}, "record"},
		{"credit_repair_cloud.insert_affiliate", map[string]any{"record": map[string]any{"name": "Aff"}}, "id"},
		{"credit_repair_cloud.update_affiliate", map[string]any{"id": "MQ==", "record": map[string]any{"name": "Aff"}}, "id"},
		{"credit_repair_cloud.delete_affiliate", map[string]any{"id": "MQ=="}, "id"},
		{"credit_repair_cloud.view_affiliate", map[string]any{"id": "MQ=="}, "record"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creditRepairCloudTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(paths) != 8 || paths[0] != "/lead/insertRecord" || paths[7] != "/affiliate/viewRecord" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestCreditRepairCloudValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCreditRepairCloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<response><success>false</success><code>4405</code><error_message>crc-secret bad crc-key</error_message></response>`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"credit_repair_cloud.insert_lead_client", map[string]any{}, creditRepairCloudTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"credit_repair_cloud.view_lead_client", nil, `{"apiKey":"crc-key"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"credit_repair_cloud.view_lead_client", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "credit_repair_cloud.view_lead_client", Input: map[string]any{"id": "MQ=="}, Credentials: creditRepairCloudTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "crc-secret") || strings.Contains(got, "crc-key") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
