package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wizaTestCredentials = `{"apiKey":"wiza-secret"}`

func newWizaTestExecutor(t *testing.T, handler http.HandlerFunc) *wizaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWizaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWizaActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotBody string
	executor := newWizaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		raw := make([]byte, r.ContentLength)
		if r.ContentLength > 0 {
			_, _ = r.Body.Read(raw)
		}
		gotBody = string(raw)
		w.Header().Set("content-type", "application/json")
		switch {
		case gotPath == "/api/meta/credits":
			_, _ = w.Write([]byte(`{"credits":42}`))
		case gotPath == "/api/individual_reveals/rev1":
			_, _ = w.Write([]byte(`{"id":"rev1"}`))
		case gotPath == "/api/lists/list1":
			_, _ = w.Write([]byte(`{"id":"list1"}`))
		case gotPath == "/api/prospects/search":
			_, _ = w.Write([]byte(`{"prospects":[]}`))
		case gotPath == "/api/individual_reveals" && gotMethod == http.MethodPost:
			_, _ = w.Write([]byte(`{"individual_reveal":{"id":"rev2"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.get_credits", Credentials: wizaTestCredentials,
	})
	if err != nil || gotAuth != "Bearer wiza-secret" || out.(map[string]any)["credits"] != float64(42) {
		t.Fatalf("get_credits: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.get_individual_reveal", Input: map[string]any{"id": "rev1"},
		Credentials: wizaTestCredentials,
	})
	if err != nil || out.(map[string]any)["id"] != "rev1" {
		t.Fatalf("get_individual_reveal: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.get_list", Input: map[string]any{"id": "list1"},
		Credentials: wizaTestCredentials,
	})
	if err != nil || out.(map[string]any)["id"] != "list1" {
		t.Fatalf("get_list: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.prospect_search", Input: map[string]any{"filters": map[string]any{"job_title": "CEO"}},
		Credentials: wizaTestCredentials,
	})
	if err != nil || gotMethod != http.MethodPost || !strings.Contains(gotBody, "CEO") {
		t.Fatalf("prospect_search: out=%#v err=%v body=%s", out, err, gotBody)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.start_individual_reveal",
		Input: map[string]any{
			"individual_reveal": map[string]any{"linkedin_profile_url": "https://linkedin.com/in/a"},
			"enrichment_level":  "full",
		},
		Credentials: wizaTestCredentials,
	})
	if err != nil || !strings.Contains(gotBody, `"profile_url":"https://linkedin.com/in/a"`) ||
		strings.Contains(gotBody, "linkedin_profile_url") {
		t.Fatalf("start_individual_reveal: out=%#v err=%v body=%s", out, err, gotBody)
	}
}

func TestWizaValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWizaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad wiza-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.get_credits", Credentials: wizaTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "wiza-secret") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.get_list", Credentials: wizaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "wiza.get_credits", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "wiza.unknown", Credentials: wizaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
