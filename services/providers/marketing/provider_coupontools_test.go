package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const coupontoolsTestCredentials = `{"apiKey":"client-id","clientSecret":"client-secret"}`

func newCoupontoolsTestExecutor(t *testing.T, handler http.HandlerFunc) *coupontoolsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCoupontoolsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCoupontoolsActions(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newCoupontoolsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Method != http.MethodPost || r.Header.Get("x-client-id") != "client-id" || r.Header.Get("x-client-secret") != "client-secret" {
			t.Errorf("request = %s %v", r.Method, r.Header)
		}
		switch r.URL.Path {
		case "/v3/coupon/list":
			_, _ = io.WriteString(w, `{"status":{"status":"OK"},"coupon_info":[{"id":"c1"}]}`)
		case "/v3/coupon/info":
			_, _ = io.WriteString(w, `{"status":{"status":"OK"},"coupon_info":{"id":"c1"}}`)
		case "/v3/singleuse/create":
			_, _ = io.WriteString(w, `{"status":{"status":"OK"},"single_use_url":"https://example.com/su","single_use_code":"SU1"}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coupontools.list_coupons", Input: map[string]any{"only_active": true}, Credentials: coupontoolsTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_coupons: %v", err)
	}
	if len(out.(map[string]any)["coupons"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coupontools.get_coupon", Input: map[string]any{"campaign": "c1"}, Credentials: coupontoolsTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_coupon: %v", err)
	}
	if out.(map[string]any)["coupon"].(map[string]any)["id"] != "c1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coupontools.create_single_use_url", Input: map[string]any{"campaign": "c1"}, Credentials: coupontoolsTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_single_use_url: %v", err)
	}
	if out.(map[string]any)["single_use_code"] != "SU1" {
		t.Fatalf("out = %#v", out)
	}
	if len(paths) != 3 {
		t.Fatalf("paths = %v", paths)
	}
}

func TestCoupontoolsValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCoupontoolsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":{"status":"ERROR","message":"client-secret rejected"}}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"coupontools.get_coupon", nil, coupontoolsTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"coupontools.create_single_use_url", map[string]any{"campaign": "c1", "customvalcode": "a", "autovalcode": true}, coupontoolsTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"coupontools.list_coupons", nil, `{"apiKey":"client-id"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"coupontools.list_coupons", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "coupontools.list_coupons", Credentials: coupontoolsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "client-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
