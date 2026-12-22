package productivity

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const documensoTestCredentials = `{"apiKey":"secret"}`

const documensoEnvelopeJSON = `{"id":"env_1","type":"DOCUMENT","status":"PENDING","source":"DOCUMENT","title":"Contract","externalId":null,"createdAt":"2026-01-01","updatedAt":"2026-01-02","completedAt":null,"deletedAt":null,"templateId":null,"teamId":1,"userId":2,"folderId":"f1","recipients":[{"id":1},{"id":2}]}`

const documensoPaginationJSON = `"count":1,"currentPage":1,"perPage":10,"totalPages":1`

const documensoTemplateJSON = `{"id":5,"envelopeId":"env_2","title":"Template","type":"PRIVATE","visibility":"EVERYONE","externalId":null,"createdAt":"2026-01-01","updatedAt":"2026-01-02","folderId":null,"teamId":1,"userId":2,"recipients":[{"id":1}],"fields":[{},{}],"directLink":{"enabled":true}}`

func newDocumensoTestExecutor(t *testing.T, handler http.HandlerFunc) *DocumensoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DocumensoExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDocumensoActions(t *testing.T) {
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
			name:    "list envelopes",
			action:  "documenso.list_envelopes",
			input:   map[string]any{"query": "contract", "page": 1, "perPage": 10, "type": "DOCUMENT", "templateId": 3, "orderByDirection": "desc"},
			path:    "/envelope",
			query:   "orderByDirection=desc&page=1&perPage=10&query=contract&templateId=3&type=DOCUMENT",
			payload: `{"data":[` + documensoEnvelopeJSON + `],` + documensoPaginationJSON + `}`,
			check: func(t *testing.T, out map[string]any) {
				envelope := out["envelopes"].([]any)[0].(map[string]any)
				if envelope["recipientCount"] != 2 || envelope["templateId"] != nil {
					t.Errorf("envelope = %#v", envelope)
				}
				if pagination := out["pagination"].(map[string]any); pagination["totalPages"] != 1 {
					t.Errorf("pagination = %#v", pagination)
				}
				if _, ok := out["raw"].(map[string]any); !ok {
					t.Errorf("raw = %#v", out["raw"])
				}
			},
		},
		{
			name:    "get envelope",
			action:  "documenso.get_envelope",
			input:   map[string]any{"envelopeId": "env/1"},
			path:    "/envelope/env/1",
			payload: documensoEnvelopeJSON,
			check: func(t *testing.T, out map[string]any) {
				if envelope := out["envelope"].(map[string]any); envelope["id"] != "env_1" {
					t.Errorf("envelope = %#v", envelope)
				}
			},
		},
		{
			name:    "list templates",
			action:  "documenso.list_templates",
			input:   map[string]any{"type": "PRIVATE", "folderId": "f1"},
			path:    "/template",
			query:   "folderId=f1&type=PRIVATE",
			payload: `{"data":[` + documensoTemplateJSON + `],` + documensoPaginationJSON + `}`,
			check: func(t *testing.T, out map[string]any) {
				template := out["templates"].([]any)[0].(map[string]any)
				if template["fieldCount"] != 2 || template["directLinkEnabled"] != true {
					t.Errorf("template = %#v", template)
				}
			},
		},
		{
			name:    "get template",
			action:  "documenso.get_template",
			input:   map[string]any{"templateId": 5},
			path:    "/template/5",
			payload: documensoTemplateJSON,
			check: func(t *testing.T, out map[string]any) {
				if template := out["template"].(map[string]any); template["envelopeId"] != "env_2" {
					t.Errorf("template = %#v", template)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocumensoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if r.URL.RawQuery != test.query {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, test.query)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = w.Write([]byte(test.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: documensoTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			test.check(t, out.(map[string]any))
		})
	}
}

func TestDocumensoErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusNotFound, `{"error":"missing"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{"data":[]}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newDocumensoTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			action := "documenso.list_envelopes"
			if test.payload == `{"data":[]}` {
				action = "documenso.get_envelope"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    action,
				Credentials: documensoTestCredentials,
				Input:       map[string]any{"envelopeId": "env_1"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestDocumensoInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDocumensoTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, action := range []string{"documenso.get_envelope", "documenso.get_template"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Credentials: documensoTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "documenso.list_envelopes",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDocumensoUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newDocumensoTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "documenso.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
