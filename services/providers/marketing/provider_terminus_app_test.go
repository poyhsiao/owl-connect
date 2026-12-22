package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const terminusAppTestCredentials = `{"apiKey":"secret"}`

func newTerminusAppTestExecutor(t *testing.T, handler http.HandlerFunc) *TerminusAppExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &TerminusAppExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestTerminusAppActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   map[string]string
		payload string
		output  string
		check   func(t *testing.T, body map[string]any)
	}{
		{
			name:    "list projects",
			action:  "terminus_app.list_projects",
			input:   map[string]any{"page": 1, "items": 10},
			method:  http.MethodGet,
			path:    "/v1/projects/",
			query:   map[string]string{"page": "1", "items": "10"},
			payload: `{"data":[{"id":"prj_1"}],"meta":{"page":1,"has_more":false}}`,
			output:  "projects",
		},
		{
			name:    "list conventions",
			action:  "terminus_app.list_conventions",
			input:   map[string]any{"projectId": "prj_1"},
			method:  http.MethodGet,
			path:    "/v1/projects/prj_1/conventions",
			payload: `{"data":[{"id":1}],"meta":{"page":1}}`,
			output:  "conventions",
		},
		{
			name:    "get convention",
			action:  "terminus_app.get_convention",
			input:   map[string]any{"projectId": "prj_1", "conventionId": 2},
			method:  http.MethodGet,
			path:    "/v1/projects/prj_1/conventions/2",
			payload: `{"id":2,"name":"UTM"}`,
			output:  "convention",
		},
		{
			name:    "list links",
			action:  "terminus_app.list_links",
			input:   map[string]any{"projectId": "prj_1", "createdAfter": 100, "updatedAfter": 200, "page": 2},
			method:  http.MethodGet,
			path:    "/v1/projects/prj_1/links",
			query:   map[string]string{"created_at[gt]": "100", "updated_at[gt]": "200", "page": "2"},
			payload: `{"data":[{"id":1}],"meta":{"page":2}}`,
			output:  "links",
		},
		{
			name:    "create link",
			action:  "terminus_app.create_link",
			input:   map[string]any{"projectId": "prj_1", "url": "https://example.com", "convention": map[string]any{"id": 1, "inputFields": []any{map[string]any{"fieldId": 2, "inputValue": "v"}}}, "utm": map[string]any{"campaign": map[string]any{"tag": "c"}}, "labelNames": []any{"label"}, "skipMonitoring": true},
			method:  http.MethodPost,
			path:    "/v1/projects/prj_1/links",
			payload: `{"id":1,"url":"https://example.com"}`,
			output:  "link",
			check: func(t *testing.T, body map[string]any) {
				convention := body["convention"].(map[string]any)
				fields := convention["input_fields"].([]any)
				field := fields[0].(map[string]any)
				if field["field_id"] != float64(2) || field["input_value"] != "v" {
					t.Errorf("input_fields = %#v", fields)
				}
				if body["skip_monitoring"] != true {
					t.Errorf("skip_monitoring = %#v", body["skip_monitoring"])
				}
				if _, ok := body["label_names"].([]any); !ok {
					t.Errorf("label_names = %#v", body["label_names"])
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var request map[string]any
			executor := newTerminusAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got, want := r.Header.Get("Authorization"), "Basic "+base64.StdEncoding.EncodeToString([]byte("secret:")); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				raw, _ := io.ReadAll(r.Body)
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &request)
				}
				_, _ = io.WriteString(w, test.payload)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: terminusAppTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.output]; !ok {
				t.Errorf("output = %#v, want %s", out, test.output)
			}
			if test.check != nil {
				test.check(t, request)
			}
		})
	}
}

func TestTerminusAppInputValidation(t *testing.T) {
	t.Parallel()

	executor := newTerminusAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must validate input before calling Terminus App")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"terminus_app.list_conventions", map[string]any{}},
		{"terminus_app.get_convention", map[string]any{"projectId": "prj_1"}},
		{"terminus_app.create_link", map[string]any{"projectId": "prj_1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Credentials: terminusAppTestCredentials,
			Input:       test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestTerminusAppMalformedResponse(t *testing.T) {
	t.Parallel()

	executor := newTerminusAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":"nope","meta":{}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "terminus_app.list_projects",
		Credentials: terminusAppTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestTerminusAppUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newTerminusAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"upstream failure"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "terminus_app.list_projects",
				Credentials: terminusAppTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestTerminusAppCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newTerminusAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("the executor must reject credentials before calling Terminus App")
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "terminus_app.list_projects",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestTerminusAppUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newTerminusAppTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unknown actions must not reach Terminus App")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "terminus_app.delete_link",
		Credentials: terminusAppTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
