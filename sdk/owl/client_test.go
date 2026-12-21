// BDD legacy-and-clients.feature scenario 4.
package owl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func runtimeServer(t *testing.T, token string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errorCode":"unauthorized","error":"bad token"}`))

			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/providers":
			_, _ = w.Write([]byte(`[{"service":"example","displayName":"範例","authTypes":["no_auth"]}]`))
		case "/v1/providers/example":
			_, _ = w.Write([]byte(`{"service":"example","displayName":"範例","authTypes":["no_auth"]}`))
		case "/v1/actions":
			_, _ = w.Write([]byte(`[{"id":"example.echo","service":"example","name":"echo"}]`))
		case "/v1/actions/example.echo":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode execute body: %v", err)
			}
			if payload["connection"] != "default" {
				t.Errorf("connection = %v, want default", payload["connection"])
			}
			_, _ = w.Write([]byte(`{"echo":{"hello":"world"}}`))
		case "/v1/actions/denied.action":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errorCode":"policy_denied","error":"Connection is not allowed."}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	return server
}

func TestClientListsProvidersActionsAndExecutes(t *testing.T) {
	ctx := context.Background()
	client := New(runtimeServer(t, "runtime-token").URL, "runtime-token")

	providers, err := client.Providers(ctx)
	if err != nil {
		t.Fatalf("providers: %v", err)
	}
	if len(providers) != 1 || providers[0].Service != "example" || providers[0].DisplayName != "範例" {
		t.Fatalf("providers = %+v", providers)
	}
	if provider, err := client.Provider(ctx, "example"); err != nil || provider.Service != "example" {
		t.Fatalf("provider = %+v, err = %v", provider, err)
	}
	actions, err := client.Actions(ctx)
	if err != nil {
		t.Fatalf("actions: %v", err)
	}
	if len(actions) != 1 || actions[0].ID != "example.echo" {
		t.Fatalf("actions = %+v", actions)
	}

	execution, err := client.Execute(ctx, "example.echo", "default", map[string]any{"hello": "world"})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if execution.Status != http.StatusOK || string(execution.Body) != `{"echo":{"hello":"world"}}` {
		t.Fatalf("execution = %d %s", execution.Status, execution.Body)
	}
}

func TestClientReturnsAPIError(t *testing.T) {
	_, err := New(runtimeServer(t, "").URL, "runtime-token").Execute(context.Background(), "denied.action", "", nil)

	var apiError *Error
	if !errors.As(err, &apiError) {
		t.Fatalf("err = %v, want *Error", err)
	}
	if apiError.StatusCode != http.StatusForbidden || apiError.Code != "policy_denied" || apiError.Message != "Connection is not allowed." {
		t.Fatalf("error = %+v", apiError)
	}
}
