package comms

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestVeriphoneExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var verifyQuery string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v2/credits":
			_, _ = io.WriteString(w, `{"email":"a@example.com","credits":10,"active":true}`)
		case "/v2/verify":
			verifyQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"status":"success","phone_valid":true,"phone":"+14155552671"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewVeriphoneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "veriphone.get_credits",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("get_credits: %v", err)
	}
	if authorization != "Bearer secret" || out.(map[string]any)["credits"] != float64(10) {
		t.Fatalf("authorization = %q, out = %#v", authorization, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "veriphone.verify_phone_number",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"phone": "+14155552671", "default_country": "US"},
	})
	if err != nil {
		t.Fatalf("verify_phone_number: %v", err)
	}
	if out.(map[string]any)["phone_valid"] != true {
		t.Fatalf("out = %#v", out)
	}
	if verifyQuery != "default_country=US&phone=%2B14155552671" {
		t.Fatalf("query = %q", verifyQuery)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veriphone.get_credits"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veriphone.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for name, tc := range map[string]struct {
		status  int
		body    string
		wantErr string
	}{
		"payment":     {status: http.StatusPaymentRequired, body: `{"message":"no credits"}`, wantErr: "rate_limited"},
		"bad request": {status: http.StatusBadRequest, body: `{"message":"bad phone"}`, wantErr: "invalid_input"},
		"auth":        {status: http.StatusUnauthorized, body: `{"message":"bad key"}`, wantErr: "provider_error"},
		"server":      {status: http.StatusInternalServerError, body: `{"message":"boom"}`, wantErr: "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			executor := NewVeriphoneExecutor()
			executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "veriphone.get_credits",
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, tc.wantErr)
		})
	}
}
