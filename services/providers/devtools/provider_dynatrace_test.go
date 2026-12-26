package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dynatraceCredentials = `{"apiKey":"dt-secret","environmentUrl":"https://abc.live.dynatrace.com"}`

func newDynatraceTestExecutor(t *testing.T, handler http.HandlerFunc) *DynatraceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DynatraceExecutor{Client: server.Client(), EnvironmentURL: server.URL}
}

func TestDynatraceActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		path    string
		query   string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "list problems", action: "dynatrace.list_problems",
			input: map[string]any{"problemSelector": "status(\"OPEN\")", "pageSize": 10, "fields": "title"},
			path:  "/api/v2/problems", query: "fields=title&pageSize=10&problemSelector=status%28%22OPEN%22%29",
			payload: `{"problems":[{"problemId":"p1","title":"Latency"}],"totalCount":1,"pageSize":10}`,
			check: func(t *testing.T, out map[string]any) {
				problems := out["problems"].([]any)
				if len(problems) != 1 || problems[0].(map[string]any)["problemId"] != "p1" || out["totalCount"] != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list entities", action: "dynatrace.list_entities",
			input: map[string]any{"entitySelector": "type(\"HOST\")", "pageSize": 5},
			path:  "/api/v2/entities", query: "entitySelector=type%28%22HOST%22%29&pageSize=5",
			payload: `{"entities":[{"entityId":"HOST-1","displayName":"web"}],"totalCount":1}`,
			check: func(t *testing.T, out map[string]any) {
				entities := out["entities"].([]any)
				if len(entities) != 1 || entities[0].(map[string]any)["entityId"] != "HOST-1" {
					t.Fatalf("entities = %#v", entities)
				}
			},
		},
		{
			name: "get entity", action: "dynatrace.get_entity",
			input: map[string]any{"entityId": "HOST/1", "fields": "properties"},
			path:  "/api/v2/entities/HOST%2F1", query: "fields=properties",
			payload: `{"entityId":"HOST/1","displayName":"web","type":"HOST"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["entity"].(map[string]any)["displayName"] != "web" {
					t.Fatalf("entity = %#v", out["entity"])
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDynatraceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Api-Token dt-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: dynatraceCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDynatraceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDynatraceTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow dt-secret"}}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dynatrace.get_entity", nil},
		{"dynatrace.list_problems", map[string]any{"pageSize": "10"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dynatraceCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{
		"", "not json", `{"apiKey":""}`, `{"apiKey":"dt-secret"}`,
		`{"apiKey":"dt-secret","environmentUrl":"http://insecure.example.com"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dynatrace.list_problems", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dynatrace.list_problems", Credentials: dynatraceCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad dt-secret"}}`))
	})
	errorExecutor := &DynatraceExecutor{Client: errorServer.Client(), EnvironmentURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dynatrace.list_problems", Credentials: dynatraceCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dynatrace.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
