package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sunoapiTestCredentials = `{"apiKey":"suno-secret"}`

func newSunoapiTestExecutor(t *testing.T, handler http.HandlerFunc) *sunoapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSunoapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSunoapiActions(t *testing.T) {
	t.Parallel()

	for action, route := range sunoapiRoutes {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			input := map[string]any{}
			wantMethod := http.MethodGet
			wantPath := route.path
			switch route.kind {
			case "record":
				input["taskId"] = "task-1"
				wantPath += "?taskId=task-1"
			case "task", "object":
				input["prompt"] = "A melody"
				wantMethod = http.MethodPost
			}
			executor := newSunoapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != wantMethod || r.URL.Path != route.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, wantMethod, route.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer suno-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if route.kind == "record" && r.URL.Query().Get("taskId") != "task-1" {
					t.Errorf("taskId query = %q", r.URL.Query().Get("taskId"))
				}
				switch route.kind {
				case "credits":
					_, _ = w.Write([]byte(`{"code":200,"data":100}`))
				case "task":
					_, _ = w.Write([]byte(`{"code":200,"data":{"taskId":"task-1"}}`))
				default:
					_, _ = w.Write([]byte(`{"code":200,"data":{"id":"task-1","status":"SUCCESS"}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: sunoapiTestCredentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			switch route.kind {
			case "credits":
				if credits, ok := sunoapiInteger(record["credits"]); !ok || credits != 100 {
					t.Fatalf("credits = %v", record["credits"])
				}
			case "task":
				if record["taskId"] != "task-1" {
					t.Fatalf("taskId = %v", record["taskId"])
				}
			default:
				if record["status"] != "SUCCESS" {
					t.Fatalf("output = %v", record)
				}
			}
		})
	}
}

func TestSunoapiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSunoapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"suno-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.get_remaining_credits", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.get_music_generation_details", Credentials: sunoapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.generate_music", Credentials: sunoapiTestCredentials, Input: map[string]any{"callBackUrl": ""}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.get_remaining_credits", Credentials: sunoapiTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "suno-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.unknown", Credentials: sunoapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	codeError := newSunoapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":402,"msg":"insufficient credits"}`))
	})
	_, err = codeError.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.get_remaining_credits", Credentials: sunoapiTestCredentials})
	if err == nil || !strings.Contains(err.Error(), "insufficient credits") {
		t.Fatalf("expected code error, got %v", err)
	}

	limited := newSunoapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"msg":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sunoapi.get_remaining_credits", Credentials: sunoapiTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
