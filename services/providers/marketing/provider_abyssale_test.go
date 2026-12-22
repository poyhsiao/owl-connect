package marketing

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func abyssaleTestExecutor(t *testing.T, handler http.HandlerFunc) *abyssaleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAbyssaleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func abyssaleExecute(executor *abyssaleExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAbyssaleExecutorGetDesign(t *testing.T) {
	t.Parallel()
	executor := abyssaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/designs/design-1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "secret" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		_, _ = io.WriteString(w, `{
			"id":"design-1","name":"Launch","type":"static","preview_url":"https://cdn.example/p.png",
			"created_at_ts":1700000000,"formats":[{"id":"f1","width":1080}],
			"elements":[{"name":"title"}],"variables":{"title":"Hello"}
		}`)
	})

	out, err := abyssaleExecute(executor, "abyssale.get_design", map[string]any{"designId": "design-1"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	design, _ := result["design"].(map[string]any)
	if design["id"] != "design-1" || design["type"] != "static" || design["previewUrl"] != "https://cdn.example/p.png" {
		t.Fatalf("design = %#v", design)
	}
	if design["createdAt"] != 1700000000 {
		t.Fatalf("createdAt = %#v", design["createdAt"])
	}
	formats, _ := result["formats"].([]map[string]any)
	if len(formats) != 1 {
		t.Fatalf("formats = %#v", result["formats"])
	}
	variables, _ := result["variables"].(map[string]any)
	if variables["title"] != "Hello" {
		t.Fatalf("variables = %#v", variables)
	}
}

func TestAbyssaleExecutorListDesignsRejectsMalformedPayload(t *testing.T) {
	t.Parallel()
	executor := abyssaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"not":"an array"}`)
	})

	_, err := abyssaleExecute(executor, "abyssale.list_designs", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestAbyssaleExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := abyssaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		actionID string
		input    map[string]any
	}{
		{"abyssale.get_design", map[string]any{}},
		{"abyssale.get_design_format", map[string]any{"designId": "d"}},
		{"abyssale.create_project", map[string]any{}},
		{"abyssale.generate_banner", map[string]any{}},
		{"abyssale.get_banner", map[string]any{}},
		{"abyssale.create_dynamic_image_url", map[string]any{}},
	}
	for _, test := range cases {
		_, err := abyssaleExecute(executor, test.actionID, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "abyssale.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAbyssaleExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad id"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := abyssaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := abyssaleExecute(executor, "abyssale.list_projects", nil, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAbyssaleExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := abyssaleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := abyssaleExecute(executor, "abyssale.list_projects", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
