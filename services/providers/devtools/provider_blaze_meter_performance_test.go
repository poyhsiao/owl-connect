package devtools

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

const blazeMeterTestCredentials = `{"apiKey":"secret","apiKeyId":"key-id"}`

var blazeMeterTestAuthorization = "Basic " + base64.StdEncoding.EncodeToString([]byte("key-id:secret"))

func newBlazeMeterPerformanceTestExecutor(t *testing.T, handler http.HandlerFunc) *blazeMeterPerformanceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBlazeMeterPerformanceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func blazeMeterExecute(executor interface {
	Execute(context.Context, contract.ExecuteRequest) (any, error)
}, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBlazeMeterPerformanceActions(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		input map[string]any
		path  string
		query string
	}{
		{"get_user", nil, "/user", ""},
		{"list_accounts", map[string]any{"skip": float64(0), "limit": float64(2), "sort": []any{"name"}}, "/accounts", "limit=2&skip=0&sort=name"},
		{"list_workspaces", map[string]any{"accountId": float64(7), "enabled": false, "textFilter": "prod"}, "/workspaces", "accountId=7&enabled=false&textFilter=prod"},
		{"list_projects", map[string]any{"workspaceId": float64(9), "sort": []any{"name", "-created"}}, "/projects", "sort=name&sort=-created&workspaceId=9"},
		{"list_tests", map[string]any{"projectId": float64(3)}, "/tests", "projectId=3"},
		{"get_test", map[string]any{"testId": float64(4)}, "/tests/4", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBlazeMeterPerformanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, test.path)
				}
				if r.URL.RawQuery != test.query {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, test.query)
				}
				if authorization := r.Header.Get("authorization"); authorization != blazeMeterTestAuthorization {
					t.Errorf("authorization = %q", authorization)
				}
				w.Header().Set("content-type", "application/json")
				_, _ = io.WriteString(w, `{"api_version":4,"request_id":"req-1","error":null,"result":{"items":[]},"total":1,"limit":10,"skip":0,"hidden":0}`)
			})

			out, err := blazeMeterExecute(executor, "blaze_meter_performance."+test.name, test.input, blazeMeterTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %#v", out)
			}
			if payload["apiVersion"] != int64(4) || payload["requestId"] != "req-1" || payload["error"] != nil {
				t.Fatalf("envelope = %#v", payload)
			}
			if payload["total"] != int64(1) || payload["limit"] != int64(10) || payload["skip"] != int64(0) || payload["hidden"] != int64(0) {
				t.Fatalf("envelope = %#v", payload)
			}
			result, _ := payload["result"].(map[string]any)
			if result == nil || payload["raw"] == nil {
				t.Fatalf("envelope = %#v", payload)
			}
		})
	}
}

func TestBlazeMeterPerformanceInvalidInput(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterPerformanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"list_workspaces", map[string]any{}},
		{"list_workspaces", map[string]any{"accountId": float64(0)}},
		{"list_workspaces", map[string]any{"accountId": float64(1), "enabled": "yes"}},
		{"list_tests", map[string]any{}},
		{"list_tests", map[string]any{"workspaceId": float64(-1)}},
		{"get_test", map[string]any{}},
		{"list_accounts", map[string]any{"limit": float64(0)}},
		{"list_accounts", map[string]any{"skip": float64(-1)}},
		{"list_accounts", map[string]any{"sort": "name"}},
		{"list_accounts", map[string]any{"sort": []any{""}}},
	} {
		_, err := blazeMeterExecute(executor, "blaze_meter_performance."+test.action, test.input, blazeMeterTestCredentials)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := blazeMeterExecute(executor, "blaze_meter_performance.unknown", nil, blazeMeterTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestBlazeMeterPerformanceUpstreamError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterPerformanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"backend failed for secret"}}`)
	})

	_, err := blazeMeterExecute(executor, "blaze_meter_performance.get_user", nil, blazeMeterTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if message := err.Error(); strings.Contains(message, "secret") || !strings.Contains(message, "[REDACTED]") {
		t.Fatalf("error = %q", message)
	}
}

func TestBlazeMeterPerformanceUpstreamCredentialError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterPerformanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad credentials"}`)
	})

	_, err := blazeMeterExecute(executor, "blaze_meter_performance.get_user", nil, blazeMeterTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}

func TestBlazeMeterPerformanceCredentialError(t *testing.T) {
	t.Parallel()
	executor := newBlazeMeterPerformanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{"apiKey":"secret"}`, `{"apiKeyId":"key-id"}`} {
		_, err := blazeMeterExecute(executor, "blaze_meter_performance.get_user", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBlazeMeterPerformanceProxyCredentialValidation(t *testing.T) {
	t.Parallel()
	for _, credentials := range []string{"", "not-json", `{"apiKey":"secret"}`, `{"apiKeyId":"key-id"}`} {
		_, err := NewBlazeMeterPerformanceProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/accounts", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBlazeMeterProxyRedactsBasicCredentials(t *testing.T) {
	t.Parallel()
	encoded := base64.StdEncoding.EncodeToString([]byte("key-id:secret"))
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"echo":["`+blazeMeterTestAuthorization+`","`+encoded+`","key-id:secret","secret"]}`)
	})
	proxy := NewBlazeMeterPerformanceProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()
	response, err := proxy.Proxy(ctx, contract.ProxyRequest{
		Method:      http.MethodGet,
		Path:        "/user",
		Credentials: blazeMeterTestCredentials,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	body := string(response.Body)
	for _, secret := range []string{blazeMeterTestAuthorization, encoded, "key-id:secret", "secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("proxy response leaked %q: %s", secret, body)
		}
	}
}

func TestBlazeMeterEnvelopeNormalization(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		payload any
		want    map[string]any
	}{
		{"object", map[string]any{"api_version": "4", "request_id": 7, "result": []any{}}, map[string]any{"apiVersion": int64(4), "requestId": "7"}},
		{"scalar", "plain text", map[string]any{"apiVersion": nil, "requestId": nil, "result": "plain text"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := blazeMeterEnvelope(test.payload)
			for key, want := range test.want {
				if !reflect.DeepEqual(got[key], want) {
					t.Errorf("%s = %#v, want %#v", key, got[key], want)
				}
			}
			if test.name == "object" {
				errorValue, _ := got["error"]
				if errorValue != nil {
					t.Errorf("error = %#v", errorValue)
				}
			}
		})
	}
}
