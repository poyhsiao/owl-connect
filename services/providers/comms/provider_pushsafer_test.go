package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pushsaferTestCredentials = `{"apiKey":"pushsafer-secret","username":"alice@example.com"}`

func newPushsaferTestExecutor(t *testing.T, handler http.HandlerFunc) *pushsaferExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPushsaferExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPushsaferActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		wantPath string
		wantForm map[string]string
	}{
		{
			name:     "send message",
			action:   "pushsafer.send_message",
			input:    map[string]any{"message": "hello", "title": "alert", "sound": 2, "priority": 1},
			wantPath: "/api",
			wantForm: map[string]string{"k": "pushsafer-secret", "m": "hello", "t": "alert", "s": "2", "pr": "1"},
		},
		{
			name:     "list devices",
			action:   "pushsafer.list_devices",
			wantPath: "/api-d",
			wantForm: map[string]string{"k": "pushsafer-secret", "u": "alice@example.com"},
		},
		{
			name:     "list groups",
			action:   "pushsafer.list_groups",
			wantPath: "/api-g",
			wantForm: map[string]string{"k": "pushsafer-secret", "u": "alice@example.com"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPushsaferTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if err := r.ParseForm(); err != nil {
					t.Errorf("parse form: %v", err)
				}
				for key, want := range tc.wantForm {
					if got := r.Form.Get(key); got != want {
						t.Errorf("form[%s] = %q, want %q", key, got, want)
					}
				}
				switch tc.wantPath {
				case "/api":
					_, _ = w.Write([]byte(`{"status":1,"success":"ok","available":42,"message_ids":"11:7,12:8"}`))
				case "/api-d":
					_, _ = w.Write([]byte(`{"status":1,"devices":{"7":"phone","8":"tablet"}}`))
				default:
					_, _ = w.Write([]byte(`{"status":1,"groups":{"3":{"name":"family","devices":"7|8"}}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pushsaferTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			switch tc.wantPath {
			case "/api":
				if result["success"] != "ok" || result["availableCalls"] != 42 {
					t.Fatalf("unexpected send result: %v", result)
				}
				deliveries, ok := result["deliveries"].([]map[string]string)
				if !ok || len(deliveries) != 2 || deliveries[0]["deviceId"] != "7" {
					t.Fatalf("unexpected deliveries: %#v", result["deliveries"])
				}
			case "/api-d":
				devices, ok := result["devices"].([]map[string]string)
				if !ok || len(devices) != 2 || devices[1]["name"] != "tablet" {
					t.Fatalf("unexpected devices: %#v", result["devices"])
				}
			default:
				groups, ok := result["groups"].([]map[string]any)
				if !ok || len(groups) != 1 || groups[0]["name"] != "family" {
					t.Fatalf("unexpected groups: %#v", result["groups"])
				}
			}
		})
	}
}

func TestPushsaferValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPushsaferTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("k") == "pushsafer-secret" && r.URL.Path == "/api-d" {
			_, _ = w.Write([]byte(`{"status":0,"error":"pushsafer-secret rejected"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"too many requests"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pushsafer.list_devices", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pushsafer.list_devices", Credentials: `{"apiKey":"pushsafer-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushsafer.send_message", Credentials: pushsaferTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushsafer.list_devices", Credentials: pushsaferTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pushsafer-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushsafer.send_message", Credentials: pushsaferTestCredentials,
		Input: map[string]any{"message": "hi"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pushsafer.unknown", Credentials: pushsaferTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPushsaferTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushsafer.send_message", Credentials: pushsaferTestCredentials, Input: map[string]any{"message": "hi"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
