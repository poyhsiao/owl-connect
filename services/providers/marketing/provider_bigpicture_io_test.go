package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bigpictureTestCredentials = `{"apiKey":"secret"}`

func newBigPictureTestExecutor(t *testing.T, handler http.HandlerFunc) *BigPictureIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &BigPictureIOExecutor{Client: server.Client(), CompanyBaseURL: server.URL, IPBaseURL: server.URL}
}

func TestBigPictureFindCompanyByDomain(t *testing.T) {
	t.Parallel()

	executor := newBigPictureTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/companies/find" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("domain"); got != "example.com" {
			t.Errorf("domain = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "secret" {
			t.Errorf("Authorization = %q, want %q", got, "secret")
		}
		_, _ = w.Write([]byte(`{"id":"c1","name":"Example"}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bigpicture_io.find_company_by_domain",
		Credentials: bigpictureTestCredentials,
		Input:       map[string]any{"domain": "  example.com  "},
	})
	if err != nil {
		t.Fatalf("find_company_by_domain: %v", err)
	}
	company := out.(map[string]any)["company"].(map[string]any)
	if company["id"] != "c1" || company["name"] != "Example" {
		t.Errorf("company = %#v", company)
	}
}

func TestBigPictureFindCompanyByIP(t *testing.T) {
	t.Parallel()

	executor := newBigPictureTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/companies/ip" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("ip"); got != "204.4.143.118" {
			t.Errorf("ip = %q", got)
		}
		_, _ = w.Write([]byte(`{"ip":"204.4.143.118","confidence":0.9,"company":{"name":"BigPicture"}}`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "bigpicture_io.find_company_by_ip",
		Credentials: bigpictureTestCredentials,
		Input:       map[string]any{"ip": "204.4.143.118"},
	})
	if err != nil {
		t.Fatalf("find_company_by_ip: %v", err)
	}
	record := out.(map[string]any)
	if record["ip"] != "204.4.143.118" || record["confidence"] != 0.9 {
		t.Errorf("output = %#v", record)
	}
}

func TestBigPictureErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"payment required", http.StatusPaymentRequired, `{"message":"upgrade"}`, "rate_limited", http.StatusTooManyRequests},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"forbidden", http.StatusForbidden, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"detail":"bad domain"}`, "provider_error", http.StatusBadRequest},
		{"not found", http.StatusNotFound, ``, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"accepted", http.StatusAccepted, `{}`, "provider_error", http.StatusConflict},
		{"non-object success", http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newBigPictureTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "bigpicture_io.find_company_by_domain",
				Credentials: bigpictureTestCredentials,
				Input:       map[string]any{"domain": "example.com"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestBigPictureInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBigPictureTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"bigpicture_io.find_company_by_domain", map[string]any{"domain": "  "}},
		{"bigpicture_io.find_company_by_ip", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: bigpictureTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "bigpicture_io.find_company_by_domain",
			Credentials: credentials,
			Input:       map[string]any{"domain": "example.com"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBigPictureUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newBigPictureTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigpicture_io.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
