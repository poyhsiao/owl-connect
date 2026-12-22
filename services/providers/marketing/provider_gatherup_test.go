package marketing

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestGatherupListsBusinesses(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/businesses/get" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("authorization"); got != "Bearer key" {
			t.Errorf("authorization = %q", got)
		}
		query := r.URL.Query()
		for name, want := range map[string]string{
			"clientId":                 "cid",
			"agent":                    "7",
			"includeDeletedBusinesses": "1",
			"page":                     "2",
			"limit":                    "50",
		} {
			if got := query.Get(name); got != want {
				t.Errorf("query %s = %q, want %q", name, got, want)
			}
		}
		_, _ = io.WriteString(w, `{"page":2,"data":[]}`)
	})
	executor := &gatherupExecutor{client: server.Client(), baseURL: server.URL + "/api/v2"}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gatherup.list_businesses",
		Input: map[string]any{
			"agent":                    float64(7),
			"includeDeletedBusinesses": true,
			"page":                     float64(2),
			"limit":                    float64(50),
		},
		Credentials: `{"apiKey":"key","clientId":"cid"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	record, _ := out.(map[string]any)
	if record["page"] != float64(2) {
		t.Fatalf("out = %#v", out)
	}
}

func TestGatherupErrorsAndIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusUnauthorized
	payload := `{"errorMessage":"bad token"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/test" && status == http.StatusOK {
			_, _ = io.WriteString(w, `{"ok":true}`)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
	})
	executor := &gatherupExecutor{client: server.Client(), baseURL: server.URL + "/api/v2"}
	credentials := `{"apiKey":"key","clientId":"cid"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gatherup.list_businesses",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err == nil || err.Error() == "" {
		t.Fatal("want the upstream message")
	}

	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	status = http.StatusTooManyRequests
	payload = `{"message":"slow down"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gatherup.list_businesses",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusOK
	payload = `plain text`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gatherup.list_businesses",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("non-JSON payload: %v", err)
	}

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
}

func TestGatherupValidatesInput(t *testing.T) {
	t.Parallel()
	executor := NewGatherupExecutor()
	credentials := `{"apiKey":"key","clientId":"cid"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gatherup.get_business",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gatherup.list_businesses",
		Input:       map[string]any{"page": float64(0)},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gatherup.list_businesses",
		Input:       map[string]any{},
		Credentials: `{"apiKey":"key"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
