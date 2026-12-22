package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const linguapopTestCredentials = `{"apiKey":"secret"}`

func newLinguapopTestExecutor(t *testing.T, handler http.HandlerFunc) *LinguapopExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &LinguapopExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestLinguapopListAvailableLanguages(t *testing.T) {
	t.Parallel()

	executor := newLinguapopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/actions/getLanguages" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("query = %q, want none", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `[{"name":"English","code":"eng"},{"name":"Italian","code":"ita"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "linguapop.list_available_languages",
		Credentials: linguapopTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_available_languages: %v", err)
	}

	languages, ok := out.(map[string]any)["languages"].([]map[string]any)
	if !ok || len(languages) != 2 {
		t.Fatalf("languages = %#v", out)
	}
	if languages[0]["name"] != "English" || languages[0]["code"] != "eng" {
		t.Fatalf("languages[0] = %#v", languages[0])
	}
}

func TestLinguapopSendInvitation(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newLinguapopTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/actions/sendInvitation" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("content-type"); got != "application/json" {
			t.Errorf("content-type = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)

		_, _ = io.WriteString(w, `{"invitationId":42,"externalIdentifier":"crm-1","url":"https://app.linguapop.eu/t/42","emailSent":true,"kioskCode":null}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "linguapop.send_invitation",
		Credentials: linguapopTestCredentials,
		Input: map[string]any{
			"email":              "candidate@example.test",
			"languageCode":       "eng",
			"sendEmail":          true,
			"externalIdentifier": "crm-1",
			"testReading":        true,
		},
	})
	if err != nil {
		t.Fatalf("send_invitation: %v", err)
	}

	if request["apiKey"] != "secret" || request["email"] != "candidate@example.test" || request["languageCode"] != "eng" {
		t.Fatalf("request = %#v", request)
	}
	if request["sendEmail"] != true || request["testReading"] != true || request["externalIdentifier"] != "crm-1" {
		t.Fatalf("request = %#v", request)
	}
	for _, omitted := range []string{"name", "generateKioskCode", "testListening", "callbackUrl", "returnUrl"} {
		if _, ok := request[omitted]; ok {
			t.Errorf("request includes omitted %q: %#v", omitted, request)
		}
	}

	invitation := out.(map[string]any)
	if invitation["invitationId"] != 42 || invitation["url"] != "https://app.linguapop.eu/t/42" {
		t.Fatalf("invitation = %#v", invitation)
	}
	if invitation["externalIdentifier"] != "crm-1" || invitation["emailSent"] != true || invitation["kioskCode"] != nil {
		t.Fatalf("invitation = %#v", invitation)
	}
}

func TestLinguapopInputValidation(t *testing.T) {
	t.Parallel()

	executor := newLinguapopTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{name: "missing email", input: map[string]any{"languageCode": "eng", "sendEmail": true}},
		{name: "missing language code", input: map[string]any{"email": "a@example.test", "sendEmail": true}},
		{name: "missing send email", input: map[string]any{"email": "a@example.test", "languageCode": "eng"}},
		{name: "send email must be boolean", input: map[string]any{"email": "a@example.test", "languageCode": "eng", "sendEmail": "yes"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "linguapop.send_invitation",
				Credentials: linguapopTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, contract.ErrInvalidInput.Status)
		})
	}
}

func TestLinguapopCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newLinguapopTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "linguapop.list_available_languages",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestLinguapopUpstreamErrors(t *testing.T) {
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
		{name: "bad request", status: http.StatusBadRequest, body: `{"message":"bad language"}`, code: "provider_error", want: http.StatusBadRequest},
		{name: "server error", status: http.StatusInternalServerError, body: `oops`, code: "provider_error", want: http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newLinguapopTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "linguapop.list_available_languages",
				Credentials: linguapopTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestLinguapopMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{name: "not json", body: `not json`},
		{name: "not an array", body: `{"languages":[]}`},
		{name: "language is not an object", body: `["eng"]`},
		{name: "language code missing", body: `[{"name":"English"}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newLinguapopTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "linguapop.list_available_languages",
				Credentials: linguapopTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, contract.ErrProviderRequest.Code, contract.ErrProviderRequest.Status)
		})
	}
}

func TestLinguapopUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newLinguapopTestExecutor(t, func(http.ResponseWriter, *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "linguapop.nope"})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, contract.ErrActionNotFound.Status)
}
