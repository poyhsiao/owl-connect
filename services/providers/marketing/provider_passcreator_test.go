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

const passcreatorTestCredentials = `{"apiKey":"secret"}`

func newPasscreatorTestExecutor(t *testing.T, handler http.HandlerFunc) *PasscreatorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &PasscreatorExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestPasscreatorActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   map[string]string
		body    string
		payload string
		check   func(*testing.T, any)
	}{
		{
			name:    "list templates",
			action:  "passcreator.list_pass_templates",
			method:  http.MethodGet,
			path:    "/api/pass-template",
			payload: `[{"identifier":"t1","name":"Template"}]`,
			check: func(t *testing.T, out any) {
				if items := out.([]any); len(items) != 1 {
					t.Errorf("templates = %#v", items)
				}
			},
		},
		{
			name:    "template fields",
			action:  "passcreator.get_pass_template_fields",
			input:   map[string]any{"templateId": "t1"},
			method:  http.MethodGet,
			path:    "/api/pass-template/t1",
			query:   map[string]string{"zapierStyle": "true"},
			payload: `[{"key":"name","label":"Name","type":"text","required":true}]`,
			check: func(t *testing.T, out any) {
				if items := out.([]any); len(items) != 1 {
					t.Errorf("fields = %#v", items)
				}
			},
		},
		{
			name:    "create pass",
			action:  "passcreator.create_pass",
			input:   map[string]any{"data": map[string]any{"templateId": "t1", "name": "Alice"}},
			method:  http.MethodPost,
			path:    "/api/v3/pass",
			query:   map[string]string{"async": "false"},
			body:    `{"data":{"name":"Alice","templateId":"t1"}}`,
			payload: `{"success":true,"statusCode":201,"data":{"identifier":"p1","downloadPage":"https://example.test/d","iPhoneUri":"https://example.test/i"}}`,
			check: func(t *testing.T, out any) {
				if record := out.(map[string]any); record["success"] != true {
					t.Errorf("output = %#v", record)
				}
			},
		},
		{
			name:   "list passes",
			action: "passcreator.list_passes",
			input: map[string]any{
				"pageSize": 20, "formatKeyAdditionalProperties": "name",
				"query": map[string]any{"templateId": "t1"}, "fields": []any{"name", "email"},
			},
			method:  http.MethodGet,
			path:    "/api/v3/pass",
			payload: `{"success":true,"statusCode":200,"count":0,"data":[],"page":{"next":null},"responseMetaData":null}`,
			check: func(t *testing.T, out any) {
				if record := out.(map[string]any); record["success"] != true {
					t.Errorf("output = %#v", record)
				}
			},
		},
		{
			name:    "list passes next page",
			action:  "passcreator.list_passes",
			input:   map[string]any{"nextPage": ""},
			method:  http.MethodGet,
			path:    "/api/v3/pass",
			payload: `{"success":true,"statusCode":200,"data":[]}`,
			check:   func(*testing.T, any) {},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var body []byte
			executor := newPasscreatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q", got)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				if test.name == "list passes" {
					raw := r.URL.Query().Get("query")
					decoded, err := base64.RawURLEncoding.DecodeString(raw)
					if err != nil {
						t.Errorf("query is not base64url: %v", err)
					}
					var object map[string]any
					_ = json.Unmarshal(decoded, &object)
					if object["templateId"] != "t1" {
						t.Errorf("decoded query = %#v", object)
					}
					if got := r.URL.Query().Get("fields"); got != "name,email" {
						t.Errorf("fields = %q", got)
					}
				}
				body, _ = io.ReadAll(r.Body)
				_, _ = w.Write([]byte(test.payload))
			})

			input := test.input
			if test.name == "list passes next page" {
				input = map[string]any{"nextPage": executor.BaseURL + "/api/v3/pass?cursor=abc"}
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: passcreatorTestCredentials,
				Input:       input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.body != "" && string(body) != test.body {
				t.Errorf("body = %s, want %s", body, test.body)
			}
			test.check(t, out)
		})
	}
}

func TestPasscreatorNextPageQuery(t *testing.T) {
	t.Parallel()

	executor := newPasscreatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("cursor"); got != "abc" {
			t.Errorf("cursor = %q", got)
		}
		_, _ = w.Write([]byte(`{"success":true,"data":[]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "passcreator.list_passes",
		Credentials: passcreatorTestCredentials,
		Input:       map[string]any{"nextPage": executor.BaseURL + "/api/v3/pass?cursor=abc"},
	})
	if err != nil {
		t.Fatalf("list_passes: %v", err)
	}
}

func TestPasscreatorInputErrors(t *testing.T) {
	t.Parallel()

	executor := newPasscreatorTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid input must not reach the upstream")
	})

	for _, input := range []map[string]any{
		{"nextPage": "https://evil.test/api/v3/pass"},
		{"nextPage": "https://app.passcreator.com/other"},
		{"nextPage": "https://app.passcreator.com/api/v3/pass", "pageSize": 1},
		{"pageSize": 0},
		{"segmentId": "seg", "query": map[string]any{}},
		{"fields": []any{" "}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "passcreator.list_passes",
			Credentials: passcreatorTestCredentials,
			Input:       input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "passcreator.create_pass",
		Credentials: passcreatorTestCredentials,
		Input:       map[string]any{},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestPasscreatorErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"description":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"description":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"errors":[{"description":"bad"}, "worse"]}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"success":false,"statusCode":400,"description":"failed"}`, "provider_error", http.StatusBadRequest},
		{http.StatusOK, `{"ok":true}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newPasscreatorTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "passcreator.list_pass_templates",
				Credentials: passcreatorTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestPasscreatorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newPasscreatorTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "passcreator.list_pass_templates",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestPasscreatorUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newPasscreatorTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "passcreator.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
