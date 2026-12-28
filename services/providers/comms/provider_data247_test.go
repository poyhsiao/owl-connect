package comms

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const data247TestCredentials = `{"apiKey":"data247-secret"}`

func newData247TestExecutor(t *testing.T, handler http.HandlerFunc) *data247Executor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewData247Executor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestData247Actions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, api string
		input       map[string]any
		wantQuery   map[string]string
		response    string
		wantResults []any
		wantPhone   string
		wantDNC     string
	}{
		{
			action: "data247.check_balance", api: "B",
			response:    `{"response":{"status":"OK","results":[{"balance":"12.5"}]}}`,
			wantResults: []any{map[string]any{"balance": "12.5"}},
		},
		{
			action: "data247.get_carrier_type", api: "CT", input: map[string]any{"phone": "15551234567"},
			wantQuery:   map[string]string{"phone": "15551234567"},
			response:    `{"response":{"status":"OK","results":[{"phone":"15551234567","type":"M"}]}}`,
			wantResults: []any{map[string]any{"phone": "15551234567", "type": "M"}},
		},
		{
			action: "data247.verify_phone", api: "VP", input: map[string]any{"phone": "15551234567"},
			wantQuery:   map[string]string{"phone": "15551234567"},
			response:    `{"response":{"status":"OK","results":[{"phone":"15551234567","active":"true","confidence":"high"}]}}`,
			wantResults: []any{map[string]any{"phone": "15551234567", "active": "true", "confidence": "high"}},
		},
		{
			action: "data247.check_dnc", api: "DC", input: map[string]any{"phone": "15551234567"},
			wantQuery: map[string]string{"phone": "15551234567"}, response: `{"response":{"status":"OK","phone":"15551234567","dnc":"false"}}`,
			wantPhone: "15551234567", wantDNC: "false",
		},
		{
			action: "data247.append_gender", api: "AG", input: map[string]any{"fname": "Ada"},
			wantQuery:   map[string]string{"fname": "Ada"},
			response:    `{"response":{"status":"OK","results":[{"fname":"Ada","gender":"F","gender_pct":"0.95"}]}}`,
			wantResults: []any{map[string]any{"fname": "Ada", "gender": "F", "gender_pct": "0.95"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotQuery url.Values
			executor := newData247TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.Query()
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: data247TestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotQuery.Get("key") != "data247-secret" || gotQuery.Get("api") != tc.api {
				t.Errorf("query = %v", gotQuery)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			payload := out.(map[string]any)
			if payload["status"] != "OK" {
				t.Errorf("payload = %#v", payload)
			}
			if _, present := payload["message"]; present {
				t.Errorf("message should be omitted when upstream has none: %#v", payload)
			}
			if tc.wantResults != nil && !reflect.DeepEqual(payload["results"], tc.wantResults) {
				t.Errorf("results = %#v, want %#v", payload["results"], tc.wantResults)
			}
			if tc.wantDNC != "" && (payload["phone"] != tc.wantPhone || payload["dnc"] != tc.wantDNC) {
				t.Errorf("payload = %#v", payload)
			}
		})
	}
}

func TestData247ErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newData247TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"response":{"status":"D247_INVALID_API_KEY","message":"bad key data247-secret"}}`)
	})

	_, keyErr := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "data247.verify_phone", Input: map[string]any{"phone": "15551234567"}, Credentials: data247TestCredentials,
	})
	providertest.RequireRuntimeStatus(t, keyErr, "provider_error", http.StatusBadRequest)
	if !strings.Contains(keyErr.Error(), "[REDACTED]") || strings.Contains(keyErr.Error(), "data247-secret") {
		t.Fatalf("secret leaked: %v", keyErr)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "data247.check_balance", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "data247.unknown", Credentials: data247TestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
