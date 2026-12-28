package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wiseTestCredentials = `{"apiKey":"wise-secret"}`

func newWiseTestExecutor(t *testing.T, handler http.HandlerFunc) *wiseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWiseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWiseActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newWiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		w.Header().Set("content-type", "application/json")
		switch gotPath {
		case "/v2/profiles":
			_, _ = w.Write([]byte(`{"profiles":[{"id":1,"type":"business"}]}`))
		case "/v1/currencies":
			_, _ = w.Write([]byte(`{"currencies":[{"code":"USD"}]}`))
		case "/v1/rates":
			_, _ = w.Write([]byte(`{"rates":[{"source":"USD","target":"EUR","rate":0.9}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wise.list_profiles", Credentials: wiseTestCredentials,
	})
	if err != nil || gotAuth != "Bearer wise-secret" || len(out.(map[string]any)["profiles"].([]any)) != 1 {
		t.Fatalf("list_profiles: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wise.list_currencies", Credentials: wiseTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["currencies"].([]any)) != 1 {
		t.Fatalf("list_currencies: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wise.get_rates", Input: map[string]any{"source": "USD", "target": "EUR", "group": "day"},
		Credentials: wiseTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "source=USD") || !strings.Contains(gotQuery, "group=day") ||
		len(out.(map[string]any)["rates"].([]any)) != 1 {
		t.Fatalf("get_rates: out=%#v err=%v query=%s", out, err, gotQuery)
	}
}

func TestWiseValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad wise-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wise.list_profiles", Credentials: wiseTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "wise-secret") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wise.list_profiles", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wise.unknown", Credentials: wiseTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
