package devtools

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/providers/providertest"
)

func newBlazeMeterServiceVirtualizationTestExecutor(t *testing.T, handler http.HandlerFunc) *blazeMeterServiceVirtualizationExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBlazeMeterServiceVirtualizationExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBlazeMeterServiceVirtualizationActions(t *testing.T) {
	t.Parallel()

	t.Run("list_service_mock_templates", func(t *testing.T) {
		t.Parallel()
		executor := newBlazeMeterServiceVirtualizationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/workspaces/7/service-mock-templates" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if authorization := r.Header.Get("authorization"); authorization != blazeMeterTestAuthorization {
				t.Errorf("authorization = %q", authorization)
			}
			_, _ = io.WriteString(w, `{"api_version":4,"result":[{"id":1}]}`)
		})

		out, err := blazeMeterExecute(executor, "blaze_meter_service_virtualization.list_service_mock_templates", map[string]any{"workspaceId": float64(7)}, blazeMeterTestCredentials)
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if payload, ok := out.(map[string]any); !ok || payload["apiVersion"] != int64(4) {
			t.Fatalf("output = %#v", out)
		}
	})

	t.Run("get_service_mock_template", func(t *testing.T) {
		t.Parallel()
		executor := newBlazeMeterServiceVirtualizationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/workspaces/7/service-mock-templates/3" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"api_version":4,"result":{"id":3}}`)
		})

		if _, err := blazeMeterExecute(executor, "blaze_meter_service_virtualization.get_service_mock_template", map[string]any{"workspaceId": float64(7), "templateId": float64(3)}, blazeMeterTestCredentials); err != nil {
			t.Fatalf("execute: %v", err)
		}
	})

	t.Run("update_service_mock_template", func(t *testing.T) {
		t.Parallel()
		var body map[string]any
		executor := newBlazeMeterServiceVirtualizationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut || r.URL.Path != "/workspaces/7/service-mock-templates/3" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			if contentType := r.Header.Get("content-type"); contentType != "application/json" {
				t.Errorf("content-type = %q", contentType)
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"api_version":4,"result":{"id":3}}`)
		})

		_, err := blazeMeterExecute(executor, "blaze_meter_service_virtualization.update_service_mock_template", map[string]any{
			"workspaceId":                 float64(7),
			"templateId":                  float64(3),
			"name":                        "renamed",
			"thinkTime":                   float64(250),
			"liveSystemHost":              "https://live.example.com",
			"liveSystemPort":              float64(8443),
			"endpointPreference":          "HTTPS",
			"noMatchingRequestPreference": "bypasslive",
		}, blazeMeterTestCredentials)
		if err != nil {
			t.Fatalf("execute: %v", err)
		}
		if body["name"] != "renamed" || body["thinkTime"] != float64(250) || body["liveSystemHost"] != "https://live.example.com" {
			t.Fatalf("body = %#v", body)
		}
		if body["liveSystemPort"] != float64(8443) || body["endpointPreference"] != "HTTPS" || body["noMatchingRequestPreference"] != "bypasslive" {
			t.Fatalf("body = %#v", body)
		}
	})
}

func TestBlazeMeterServiceVirtualizationInvalidInput(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterServiceVirtualizationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"list_service_mock_templates", map[string]any{}},
		{"list_service_mock_templates", map[string]any{"workspaceId": float64(0)}},
		{"get_service_mock_template", map[string]any{"workspaceId": float64(1)}},
		{"get_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(-1)}},
		{"update_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(2)}},
		{"update_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(2), "liveSystemHost": "ftp://example.com"}},
		{"update_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(2), "thinkTime": float64(-1)}},
		{"update_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(2), "endpointPreference": "FTP"}},
		{"update_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(2), "noMatchingRequestPreference": "drop"}},
		{"update_service_mock_template", map[string]any{"workspaceId": float64(1), "templateId": float64(2), "name": "  "}},
	} {
		_, err := blazeMeterExecute(executor, "blaze_meter_service_virtualization."+test.action, test.input, blazeMeterTestCredentials)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBlazeMeterServiceVirtualizationUpstreamError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterServiceVirtualizationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"workspace unavailable"}}`)
	})

	_, err := blazeMeterExecute(executor, "blaze_meter_service_virtualization.list_service_mock_templates", map[string]any{"workspaceId": float64(7)}, blazeMeterTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBlazeMeterServiceVirtualizationCredentialError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterServiceVirtualizationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{"apiKey":"secret"}`, `{"apiKeyId":"key-id"}`} {
		_, err := blazeMeterExecute(executor, "blaze_meter_service_virtualization.list_service_mock_templates", map[string]any{"workspaceId": float64(7)}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
