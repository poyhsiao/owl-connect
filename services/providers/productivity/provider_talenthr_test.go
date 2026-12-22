package productivity

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const talentHRTestCredentials = `{"apiKey":"secret"}`

func newTalentHRTestExecutor(t *testing.T, handler http.HandlerFunc) *TalentHRExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &TalentHRExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestTalentHRChangeEmployeeRole(t *testing.T) {
	t.Parallel()

	tests := []struct {
		role     string
		endpoint string
	}{
		{"employee", "/employees/42/make-employee"},
		{"hr_manager", "/employees/42/make-hr-manager"},
	}
	for _, test := range tests {
		t.Run(test.role, func(t *testing.T) {
			t.Parallel()

			executor := newTalentHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != test.endpoint {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				_, _ = io.WriteString(w, `{"data":{"success":true,"employee_id":42}}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "talenthr.change_employee_role",
				Credentials: talentHRTestCredentials,
				Input:       map[string]any{"employeeId": 42, "role": test.role},
			})
			if err != nil {
				t.Fatalf("change_employee_role: %v", err)
			}
			record := out.(map[string]any)
			if record["success"] != true || record["employeeId"] != 42 || record["role"] != test.role {
				t.Fatalf("output = %#v", record)
			}
			if _, ok := record["raw"].(map[string]any); !ok {
				t.Fatalf("raw = %#v", record["raw"])
			}
		})
	}
}

func TestTalentHRInputValidation(t *testing.T) {
	t.Parallel()

	executor := newTalentHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling TalentHR")
	})

	tests := []struct {
		name  string
		input map[string]any
	}{
		{"missing employeeId", map[string]any{"role": "employee"}},
		{"zero employeeId", map[string]any{"employeeId": 0, "role": "employee"}},
		{"fractional employeeId", map[string]any{"employeeId": 1.5, "role": "employee"}},
		{"missing role", map[string]any{"employeeId": 1}},
		{"unknown role", map[string]any{"employeeId": 1, "role": "admin"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "talenthr.change_employee_role",
				Credentials: talentHRTestCredentials,
				Input:       test.input,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestTalentHRMalformedResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload string
	}{
		{"missing success", `{"data":{"employee_id":1}}`},
		{"invalid success", `{"data":{"success":"yes","employee_id":1}}`},
		{"missing employee id", `{"data":{"success":true}}`},
		{"non-object", `[]`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newTalentHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "talenthr.change_employee_role",
				Credentials: talentHRTestCredentials,
				Input:       map[string]any{"employeeId": 1, "role": "employee"},
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestTalentHRUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"not found", http.StatusNotFound, "provider_error", http.StatusNotFound},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"conflict", http.StatusConflict, "provider_error", http.StatusConflict},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newTalentHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"error":{"message":"upstream failure"}}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "talenthr.change_employee_role",
				Credentials: talentHRTestCredentials,
				Input:       map[string]any{"employeeId": 1, "role": "employee"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestTalentHRCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newTalentHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling TalentHR")
	})
	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "talenthr.change_employee_role",
			Credentials: credentials,
			Input:       map[string]any{"employeeId": 1, "role": "employee"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestTalentHRUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newTalentHRTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach TalentHR")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "talenthr.list_employees",
		Credentials: talentHRTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
