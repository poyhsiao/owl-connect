package marketing

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const airmeetTestCredentials = `{"apiKey":"secret","accessKey":"access"}`

func newAirmeetTestExecutor(t *testing.T, handler http.HandlerFunc) *AirmeetExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &AirmeetExecutor{Client: server.Client(), BaseURL: server.URL}
}

// airmeetHandler authenticates requests and delegates the action request.
func airmeetHandler(t *testing.T, action http.HandlerFunc) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" {
			if r.Method != http.MethodPost {
				t.Fatalf("auth method = %s", r.Method)
			}
			if r.Header.Get("x-airmeet-access-key") != "access" || r.Header.Get("x-airmeet-secret-key") != "secret" {
				t.Fatalf("auth headers = %#v", r.Header)
			}
			_, _ = w.Write([]byte(`{"data":{"token":"token-1","label":"Community"}}`))

			return
		}
		if got := r.Header.Get("x-airmeet-access-token"); got != "token-1" {
			t.Fatalf("access token = %q", got)
		}
		action(w, r)
	}
}

func TestAirmeetListAirmeets(t *testing.T) {
	t.Parallel()

	executor := newAirmeetTestExecutor(t, airmeetHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/airmeets" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("after") != "cursor" || query.Get("size") != "5" {
			t.Fatalf("query = %#v", query)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"event-1"}],"cursors":{"next":"n"}}`))
	}))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airmeet.list_airmeets",
		Credentials: airmeetTestCredentials,
		Input:       map[string]any{"after": "cursor", "size": 5},
	})
	if err != nil {
		t.Fatalf("list_airmeets: %v", err)
	}
	record := out.(map[string]any)
	if len(record["data"].([]any)) != 1 {
		t.Fatalf("data = %#v", record["data"])
	}
	if record["cursors"].(map[string]any)["next"] != "n" {
		t.Fatalf("cursors = %#v", record["cursors"])
	}
}

func TestAirmeetListSessions(t *testing.T) {
	t.Parallel()

	executor := newAirmeetTestExecutor(t, airmeetHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/airmeet/event-1/info" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"sessions":[{"id":"session-1"}]}`))
	}))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airmeet.list_sessions",
		Credentials: airmeetTestCredentials,
		Input:       map[string]any{"airmeetId": "event-1"},
	})
	if err != nil {
		t.Fatalf("list_sessions: %v", err)
	}
	if len(out.(map[string]any)["sessions"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
}

func TestAirmeetInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAirmeetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	cases := []struct {
		name        string
		credentials string
		actionID    string
		input       map[string]any
	}{
		{name: "missing airmeet id", credentials: airmeetTestCredentials, actionID: "airmeet.list_sessions"},
		{name: "missing access key", credentials: `{"apiKey":"secret"}`, actionID: "airmeet.list_airmeets"},
		{name: "invalid region", credentials: `{"apiKey":"secret","accessKey":"access","region":"asia"}`, actionID: "airmeet.list_airmeets"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.actionID,
				Credentials: tc.credentials,
				Input:       tc.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAirmeetCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAirmeetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  ","accessKey":"access"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "airmeet.list_airmeets",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAirmeetUpstreamErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{name: "auth unauthorized", status: http.StatusUnauthorized, body: `{"message":"bad keys"}`, code: "provider_error", want: http.StatusBadGateway},
		{name: "action rate limited", status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, code: "rate_limited", want: http.StatusTooManyRequests},
		{name: "action bad request", status: http.StatusBadRequest, body: `{"message":"bad"}`, code: "provider_error", want: http.StatusBadRequest},
		{name: "action server error", status: http.StatusInternalServerError, body: `{}`, code: "provider_error", want: http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newAirmeetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/auth" {
					if tc.name == "auth unauthorized" {
						w.WriteHeader(tc.status)
						_, _ = w.Write([]byte(tc.body))

						return
					}
					_, _ = w.Write([]byte(`{"data":{"token":"token-1"}}`))

					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "airmeet.list_airmeets",
				Credentials: airmeetTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
		})
	}
}

func TestAirmeetInvalidResponse(t *testing.T) {
	t.Parallel()

	executor := newAirmeetTestExecutor(t, airmeetHandler(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	}))

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airmeet.list_airmeets",
		Credentials: airmeetTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
