package marketing

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appcuesTestCredentials = `{"apiKey":"key","apiSecret":"secret","accountId":"acct","region":"eu"}`

func appcuesTestExecutor(t *testing.T, handler http.HandlerFunc) *appcuesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppcuesExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func appcuesExecute(t *testing.T, executor *appcuesExecutor, action string, input map[string]any, credentials string) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAppcuesActions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   string
	}{
		{"appcues.list_flows", nil, http.MethodGet, "/v2/accounts/acct/flows-v2", `[{"id":"f1"}]`},
		{"appcues.get_flow", map[string]any{"flow_id": "f1"}, http.MethodGet, "/v2/accounts/acct/flows-v2/f1", `{"id":"f1"}`},
		{"appcues.publish_flow", map[string]any{"flow_id": "f1"}, http.MethodPost, "/v2/accounts/acct/flows-v2/f1/publish", `{"status":200,"title":"published"}`},
		{"appcues.unpublish_flow", map[string]any{"flow_id": "f1"}, http.MethodPost, "/v2/accounts/acct/flows-v2/f1/unpublish", `{"status":200,"title":"unpublished"}`},
		{"appcues.list_tags", nil, http.MethodGet, "/v2/accounts/acct/tags", `[{"id":"t1"}]`},
		{"appcues.get_tag", map[string]any{"tag_id": "t1"}, http.MethodGet, "/v2/accounts/acct/tags/t1", `{"id":"t1"}`},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()
			executor := appcuesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("key:secret"))
				if got := r.Header.Get("authorization"); got != want {
					t.Errorf("authorization = %q, want %q", got, want)
				}
				_, _ = io.WriteString(w, test.body)
			})

			out, err := appcuesExecute(t, executor, test.action, test.input, appcuesTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			record, _ := out.(map[string]any)
			switch test.action {
			case "appcues.list_flows":
				if flows, _ := record["flows"].([]any); len(flows) != 1 {
					t.Fatalf("output = %#v", out)
				}
			case "appcues.list_tags":
				if tags, _ := record["tags"].([]any); len(tags) != 1 {
					t.Fatalf("output = %#v", out)
				}
			case "appcues.publish_flow", "appcues.unpublish_flow":
				if record["status"] != float64(200) || record["title"] == "" {
					t.Fatalf("output = %#v", out)
				}
			default:
				if record["id"] == nil {
					t.Fatalf("output = %#v", out)
				}
			}
		})
	}
}

func TestAppcuesInputErrors(t *testing.T) {
	t.Parallel()
	executor := appcuesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"appcues.get_flow", map[string]any{}},
		{"appcues.publish_flow", map[string]any{"flow_id": " "}},
		{"appcues.get_tag", map[string]any{}},
	} {
		_, err := appcuesExecute(t, executor, test.action, test.input, appcuesTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "appcues.unknown", Credentials: appcuesTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAppcuesUpstreamErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status int
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, "provider_error"},
		{"not found", http.StatusNotFound, "provider_error"},
		{"server error", http.StatusInternalServerError, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := appcuesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"failed"}`)
			})

			_, err := appcuesExecute(t, executor, "appcues.list_flows", nil, appcuesTestCredentials)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAppcuesCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := appcuesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{"apiKey":"key"}`,
		`{"apiKey":"key","apiSecret":"secret"}`,
		`{"apiKey":"key","apiSecret":"secret","accountId":"acct","region":"apac"}`,
		`{"apiKey":" ","apiSecret":"secret","accountId":"acct"}`,
	} {
		_, err := appcuesExecute(t, executor, "appcues.list_flows", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
