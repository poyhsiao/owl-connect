package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sendsparkTestCredentials = `{"apiKey":"spark-key","values":{"userApiSecret":"spark-secret"}}`

func newSendsparkTestExecutor(t *testing.T, handler http.HandlerFunc) *sendsparkExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendsparkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSendsparkActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sendspark.list_dynamic_campaigns", http.MethodGet, "/v1/workspaces/W1/dynamics?limit=10", map[string]any{"workspaceId": "W1", "limit": 10}, `{"response":{"data":[{"id":"D1"}],"pagination":{"limit":10,"offset":0,"total":1},"links":{}}}`},
		{"sendspark.get_dynamic_campaign", http.MethodGet, "/v1/workspaces/W1/dynamics/D1", map[string]any{"workspaceId": "W1", "dynamicId": "D1"}, `{"id":"D1"}`},
		{"sendspark.create_dynamic_campaign", http.MethodPost, "/v1/workspaces/W1/dynamics", map[string]any{"workspaceId": "W1", "name": "Promo"}, `{"response":{"data":[{"id":"D2"}]}}`},
		{"sendspark.add_prospect", http.MethodPost, "/v1/workspaces/W1/dynamics/D1/prospect", map[string]any{"workspaceId": "W1", "dynamicId": "D1", "prospect": map[string]any{"email": "a@example.com"}}, `{"prospectList":[{"id":"P1"}]}`},
		{"sendspark.get_prospect_by_email", http.MethodGet, "/v1/workspaces/W1/dynamics/D1/prospects/a%40example.com", map[string]any{"workspaceId": "W1", "dynamicId": "D1", "email": "a@example.com"}, `{"id":"P1"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSendsparkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if r.Header.Get("x-api-key") != "spark-key" || r.Header.Get("x-api-secret") != "spark-secret" {
					t.Errorf("headers = %v", r.Header)
				}
				if r.Method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sendsparkTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSendsparkValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSendsparkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"spark-key / spark-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendspark.list_dynamic_campaigns", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendspark.list_dynamic_campaigns", Credentials: sendsparkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendspark.list_dynamic_campaigns", Credentials: sendsparkTestCredentials, Input: map[string]any{"workspaceId": "W1"}})
	if err == nil || strings.Contains(err.Error(), "spark-key") || strings.Contains(err.Error(), "spark-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendspark.unknown", Credentials: sendsparkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendsparkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendspark.list_dynamic_campaigns", Credentials: sendsparkTestCredentials, Input: map[string]any{"workspaceId": "W1"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
