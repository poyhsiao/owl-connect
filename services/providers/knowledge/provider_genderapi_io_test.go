package knowledge

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

const genderapiIOPrediction = `{"status":true,"q":"alice","name":"Alice","gender":"female","country":"US","probability":98,"total_names":1200,"used_credits":1,"remaining_credits":99,"expires":1800000000,"duration":"12ms"}`

func genderapiIOTestExecutor(t *testing.T, handler http.HandlerFunc) *genderapiIOExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGenderapiIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGenderapiIOExecutorFirstNameSendsQuery(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := genderapiIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, genderapiIOPrediction)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "genderapi_io.get_gender_by_first_name",
		Input:       map[string]any{"firstName": "alice", "country": "us", "askToAI": true},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/api" {
		t.Fatalf("path = %q", lastPath)
	}
	for name, value := range map[string]string{"key": "secret", "name": "alice", "country": "US", "askToAI": "true"} {
		if got := lastQuery.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
	result := out.(map[string]any)
	if result["gender"] != "female" || result["probability"] != 98 || result["status"] != true {
		t.Fatalf("output = %#v", result)
	}
}

func TestGenderapiIOExecutorEmailAndUsernamePaths(t *testing.T) {
	t.Parallel()
	paths := make(map[string]bool)
	executor := genderapiIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = true
		_, _ = io.WriteString(w, genderapiIOPrediction)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "genderapi_io.get_gender_by_email_address",
		Input:       map[string]any{"emailAddress": "alice@example.com"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("email: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "genderapi_io.get_gender_by_username",
		Input:       map[string]any{"username": "alice"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("username: %v", err)
	}
	if !paths["/api/email"] || !paths["/api/username"] {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestGenderapiIOExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := genderapiIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"genderapi_io.get_gender_by_first_name", map[string]any{}},
		{"genderapi_io.get_gender_by_email_address", map[string]any{}},
		{"genderapi_io.get_gender_by_username", map[string]any{}},
		{"genderapi_io.get_gender_by_first_name", map[string]any{"firstName": "a", "country": "USA"}},
	}
	for _, test := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "genderapi_io.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestGenderapiIOExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"invalid key", http.StatusUnauthorized, `{"status":false,"errno":94,"errmsg":"Invalid key"}`, "provider_error"},
		{"credits", http.StatusPaymentRequired, `{"status":false,"errmsg":"No credits left"}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"status":false,"errmsg":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := genderapiIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "genderapi_io.get_gender_by_first_name",
				Input:       map[string]any{"firstName": "alice"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestGenderapiIOExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := genderapiIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "genderapi_io.get_gender_by_first_name",
			Input:       map[string]any{"firstName": "alice"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
