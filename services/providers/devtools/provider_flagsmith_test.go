package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func flagsmithTestExecutor(t *testing.T, handler http.HandlerFunc) *flagsmithExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &flagsmithExecutor{client: server.Client(), baseURL: server.URL}
}

func flagsmithExecute(e *flagsmithExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fs-secret"}`,
	})
}

func TestFlagsmithExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, query, key string
	var body map[string]any
	e := flagsmithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, key = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Environment-Key")
		if method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"identifier":"user-1","flags":[{"feature":{"name":"dark"},"enabled":true}],"traits":[{"trait_key":"plan","trait_value":"pro"}]}`))
			return
		}
		if path == "/identities/" {
			_, _ = w.Write([]byte(`{"identifier":"user-1","flags":[],"traits":[]}`))
			return
		}
		_, _ = w.Write([]byte(`[{"feature":{"name":"dark"},"enabled":true,"feature_state_value":"on"}]`))
	})

	out, err := flagsmithExecute(e, "flagsmith.list_flags", nil)
	if err != nil || path != "/flags/" || key != "fs-secret" || out.(map[string]any)["flags"].([]any)[0].(map[string]any)["enabled"] != true {
		t.Fatalf("list_flags: %v %s %s %#v", err, path, key, out)
	}

	_, err = flagsmithExecute(e, "flagsmith.get_feature_flag", map[string]any{"feature": "dark"})
	if err != nil || query != "feature=dark" {
		t.Fatalf("get_feature_flag: %v %s", err, query)
	}

	out, err = flagsmithExecute(e, "flagsmith.get_identity_flags", map[string]any{"identifier": "user-1"})
	if err != nil || path != "/identities/" || query != "identifier=user-1" || out.(map[string]any)["identity"].(map[string]any)["identifier"] != "user-1" {
		t.Fatalf("get_identity_flags: %v %s %s %#v", err, path, query, out)
	}

	out, err = flagsmithExecute(e, "flagsmith.identify_identity", map[string]any{
		"identifier": "user-1", "traits": []any{map[string]any{"trait_key": "plan", "trait_value": "pro"}},
	})
	if err != nil || method != http.MethodPost || body["identifier"] != "user-1" || out.(map[string]any)["identity"] == nil {
		t.Fatalf("identify_identity: %v %s %#v %#v", err, method, body, out)
	}
}

func TestFlagsmithExecutorValidation(t *testing.T) {
	t.Parallel()
	e := flagsmithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := flagsmithExecute(e, "flagsmith.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"flagsmith.get_feature_flag", map[string]any{}},
		{"flagsmith.get_identity_flags", map[string]any{"identifier": ""}},
		{"flagsmith.identify_identity", map[string]any{"identifier": "u", "traits": "not-array"}},
		{"flagsmith.identify_identity", map[string]any{"identifier": "u", "traits": []any{map[string]any{"trait_value": 1}}}},
	} {
		_, err = flagsmithExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFlagsmithExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := flagsmithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"invalid fs-secret"}`))
	})
	_, err := flagsmithExecute(e, "flagsmith.list_flags", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fs-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := flagsmithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = flagsmithExecute(e429, "flagsmith.list_flags", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := flagsmithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "flagsmith.identify_identity", Input: map[string]any{"identifier": "u"}, Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFlagsmithExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := flagsmithTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "flagsmith.list_flags", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
