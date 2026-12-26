package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cronfreeTestExecutor(t *testing.T, handler http.HandlerFunc) *cronfreeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCronfreeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cronfreeExecute(executor *cronfreeExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func cronfreeValidSchedule() map[string]any {
	return map[string]any{
		"hookUrl":  "https://example.com/hook",
		"weekdays": []any{"-1"},
		"months":   []any{"1", "2"},
		"monthDays": []any{
			"-1", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15",
			"16", "17", "18", "19", "20", "21", "22", "23", "24", "25", "26", "27", "28", "29", "30", "31",
		},
		"hours":    []any{"-1", "0", "23"},
		"minutes":  []any{"-1", "0", "59"},
		"timezone": "UTC",
	}
}

func TestCronfreeExecutorCreateSchedule(t *testing.T) {
	t.Parallel()
	var method, path string
	var body map[string]any
	executor := cronfreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	out, err := cronfreeExecute(executor, "cronfree.create_schedule", cronfreeValidSchedule(), `{"apiKey":"license-key"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/schedule" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["license_key"] != "license-key" || body["hookUrl"] != "https://example.com/hook" {
		t.Fatalf("body = %#v", body)
	}
	if len(body["wdays"].([]any)) != 1 || body["timezone"].([]any)[0] != "UTC" {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["result"].(map[string]any)["ok"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestCronfreeExecutorDeleteSchedule(t *testing.T) {
	t.Parallel()
	var body string
	executor := cronfreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = io.WriteString(w, `{"deleted":true}`)
	})

	out, err := cronfreeExecute(executor, "cronfree.delete_schedule", map[string]any{
		"hookUrl": "https://example.com/hook",
	}, `{"apiKey":"license-key"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if body != `{"hookUrl":"https://example.com/hook","license_key":"license-key"}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["result"].(map[string]any)["deleted"] != true {
		t.Fatalf("output = %#v", out)
	}
}

func TestCronfreeExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cronfreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"license-key"}`
	valid := cronfreeValidSchedule()

	invalid := []map[string]any{
		{},
		{"hookUrl": "http://example.com/hook", "weekdays": []any{"-1"}, "months": []any{"-1"}, "monthDays": []any{"-1"}, "hours": []any{"-1"}, "minutes": []any{"-1"}, "timezone": "UTC"},
	}
	for key, bad := range map[string]any{
		"weekdays":  []any{"7"},
		"months":    []any{"13"},
		"monthDays": []any{"32"},
		"hours":     []any{"24"},
		"minutes":   []any{"60"},
		"timezone":  "",
	} {
		input := map[string]any{}
		for k, v := range valid {
			input[k] = v
		}
		input[key] = bad
		invalid = append(invalid, input)
	}
	for _, input := range invalid {
		_, err := cronfreeExecute(executor, "cronfree.create_schedule", input, credentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := cronfreeExecute(executor, "cronfree.delete_schedule", map[string]any{}, credentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = cronfreeExecute(executor, "cronfree.unknown", nil, credentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCronfreeExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cronfreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := cronfreeExecute(executor, "cronfree.delete_schedule", map[string]any{"hookUrl": "https://example.com/hook"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCronfreeExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		executor := cronfreeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, `{"message":"rejected license-key"}`)
		})
		_, err := cronfreeExecute(executor, "cronfree.delete_schedule", map[string]any{"hookUrl": "https://example.com/hook"}, `{"apiKey":"license-key"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "license-key") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
