package geo

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func dadataRUTestExecutor(t *testing.T, handler http.HandlerFunc) *dadataRUExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDadataRUExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func dadataRUExecute(executor *dadataRUExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestDadataRUExecutorSuggestions(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization, body string
	executor := dadataRUTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		authorization = r.Header.Get("Authorization")
		requests = append(requests, r.Method+" "+r.URL.Path)
		_, _ = io.WriteString(w, `{"suggestions":[{"value":"Moscow"}]}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := dadataRUExecute(executor, "dadata_ru.suggest_address", map[string]any{
		"query": "Москва", "count": float64(1), "language": "ru",
	}, credentials)
	if err != nil {
		t.Fatalf("address: %v", err)
	}
	if body != `{"count":1,"language":"ru","query":"Москва"}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["suggestions"].([]any)[0].(map[string]any)["value"] != "Moscow" {
		t.Fatalf("output = %#v", out)
	}
	for _, action := range []string{
		"dadata_ru.suggest_party", "dadata_ru.suggest_bank", "dadata_ru.suggest_fio", "dadata_ru.suggest_email",
	} {
		if _, err := dadataRUExecute(executor, action, map[string]any{"query": "abc"}, credentials); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if authorization != "Token secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	want := "POST /suggest/address,POST /suggest/party,POST /suggest/bank,POST /suggest/fio,POST /suggest/email"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestDadataRUExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := dadataRUTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"dadata_ru.suggest_address", map[string]any{}},
		{"dadata_ru.suggest_address", map[string]any{"query": "a", "language": "fr"}},
		{"dadata_ru.suggest_party", map[string]any{"query": "a", "count": "1"}},
		{"dadata_ru.unknown", nil},
	} {
		_, err := dadataRUExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "dadata_ru.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestDadataRUExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := dadataRUTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := dadataRUExecute(executor, "dadata_ru.suggest_address", map[string]any{"query": "a"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDadataRUExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow secret"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"reason":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"invalid"}`, "provider_error"},
		{http.StatusInternalServerError, `{}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := dadataRUTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := dadataRUExecute(executor, "dadata_ru.suggest_address", map[string]any{"query": "a"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
