package marketing

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const poperTestCredentials = `{"apiKey":"secret"}`

func newPoperTestExecutor(t *testing.T, handler http.HandlerFunc) *PoperExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &PoperExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestPoperListPopups(t *testing.T) {
	t.Parallel()

	executor := newPoperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/popup/list" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("content-type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("content-type = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		if got := r.PostForm.Get("api_key"); got != "secret" {
			t.Errorf("api_key = %q", got)
		}
		if _, ok := r.PostForm["popup_id"]; ok {
			t.Errorf("unexpected popup_id in %v", r.PostForm)
		}

		_, _ = io.WriteString(w, `{"popups":[{"id":"p1","name":"Welcome"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "poper.list_popups",
		Credentials: poperTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_popups: %v", err)
	}

	record := out.(map[string]any)
	popups, ok := record["popups"].([]any)
	if !ok || len(popups) != 1 {
		t.Fatalf("popups = %#v", record)
	}
}

func TestPoperListPopupResponses(t *testing.T) {
	t.Parallel()

	executor := newPoperTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/popup/responses" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = r.ParseForm()
		if got := r.PostForm.Get("api_key"); got != "secret" {
			t.Errorf("api_key = %q", got)
		}
		if got := r.PostForm.Get("popup_id"); got != "p1" {
			t.Errorf("popup_id = %q", got)
		}

		_, _ = io.WriteString(w, `{"responses":[{"id":"r1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "poper.list_popup_responses",
		Credentials: poperTestCredentials,
		Input:       map[string]any{"popup_id": "p1"},
	})
	if err != nil {
		t.Fatalf("list_popup_responses: %v", err)
	}
	if _, ok := out.(map[string]any)["responses"].([]any); !ok {
		t.Fatalf("responses = %#v", out)
	}
}

func TestPoperInputValidation(t *testing.T) {
	t.Parallel()

	executor := newPoperTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "poper.list_popup_responses",
		Credentials: poperTestCredentials,
		Input:       map[string]any{},
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, contract.ErrInvalidInput.Status)
}

func TestPoperCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newPoperTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "poper.list_popups",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestPoperUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{name: "rate limited", status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"message":"bad key"}`, code: "provider_error", want: http.StatusBadGateway},
		{name: "server error", status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newPoperTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "poper.list_popups",
				Credentials: poperTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestPoperMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newPoperTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "poper.list_popups",
		Credentials: poperTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrProviderRequest.Code, contract.ErrProviderRequest.Status)
}

func TestPoperUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newPoperTestExecutor(t, func(http.ResponseWriter, *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "poper.nope"})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, contract.ErrActionNotFound.Status)
}
