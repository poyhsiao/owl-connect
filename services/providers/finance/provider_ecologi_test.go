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

func newEcologiTestExecutor(t *testing.T, handler http.HandlerFunc) *ecologiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEcologiExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEcologiActions(t *testing.T) {
	t.Parallel()

	var authorization, idempotency string
	var purchasePaths []string
	executor := newEcologiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			authorization = r.Header.Get("authorization")
			if key := r.Header.Get("Idempotency-Key"); key != "" {
				idempotency = key
			}
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/impact/"):
			purchasePaths = append(purchasePaths, r.Method+" "+r.URL.Path)
			_, _ = io.WriteString(w, `{"amount":10,"currency":"GBP"}`)
		case strings.HasPrefix(r.URL.Path, "/users/"):
			_, _ = io.WriteString(w, `{"trees":42}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	actions := []struct {
		action string
		input  map[string]any
	}{
		{"ecologi.purchase_trees", map[string]any{"number": 5, "name": "Team", "test": true, "idempotencyKey": "idem-1"}},
		{"ecologi.purchase_local_trees", map[string]any{"number": 5, "country": "GB"}},
		{"ecologi.purchase_carbon_avoidance", map[string]any{"number": 0.5, "units": "Tonnes"}},
		{"ecologi.purchase_carbon_removal", map[string]any{"number": 1}},
		{"ecologi.purchase_habitat_restoration", map[string]any{"number": 1.5}},
		{"ecologi.get_tree_totals", map[string]any{"username": "alice"}},
		{"ecologi.get_carbon_offset_totals", map[string]any{"username": "alice"}},
		{"ecologi.get_carbon_removal_totals", map[string]any{"username": "alice"}},
		{"ecologi.get_habitat_restoration_totals", map[string]any{"username": "alice"}},
		{"ecologi.get_total_impact", map[string]any{"username": "alice"}},
	}
	for _, tc := range actions {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if len(purchasePaths) != 5 || purchasePaths[0] != "POST /impact/trees" || purchasePaths[4] != "POST /impact/habitat-restoration" {
		t.Fatalf("purchase paths = %v", purchasePaths)
	}
	if authorization != "Bearer s3cr3t-key" || idempotency != "idem-1" {
		t.Fatalf("authorization=%q idempotency=%q", authorization, idempotency)
	}
}

func TestEcologiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEcologiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"s3cr3t-key denied"}`)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"ecologi.purchase_trees", map[string]any{}},
		{"ecologi.purchase_trees", map[string]any{"number": 1, "name": ""}},
		{"ecologi.purchase_local_trees", map[string]any{"number": 1}},
		{"ecologi.purchase_carbon_avoidance", map[string]any{"number": 0.0001, "units": "Tonnes"}},
		{"ecologi.purchase_habitat_restoration", map[string]any{"number": 1.25}},
		{"ecologi.get_tree_totals", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ecologi.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ecologi.purchase_trees", Credentials: invalid, Input: map[string]any{"number": 1},
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ecologi.purchase_trees", Credentials: credentials, Input: map[string]any{"number": 1},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ecologi.get_total_impact", Credentials: credentials, Input: map[string]any{"username": "alice"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)
}

func TestEcologiProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"token":"s3cr3t-key"}`)
	})
	proxy := NewEcologiProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/impact/trees",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
