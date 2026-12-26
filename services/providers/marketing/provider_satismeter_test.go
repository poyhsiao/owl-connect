package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const satismeterTestCredentials = `{"apiKey":"sm-secret"}`

func newSatismeterTestExecutor(t *testing.T, handler http.HandlerFunc) *satismeterExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSatismeterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSatismeterActions(t *testing.T) {
	t.Parallel()

	executor := newSatismeterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sm-secret" {
			t.Errorf("authorization = %s", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/projects/p1":
			_, _ = w.Write([]byte(`{"data":{"id":"p1"}}`))
		case "/projects/p1/campaigns":
			_, _ = w.Write([]byte(`{"data":[{"id":"c1"}]}`))
		case "/projects/p1/campaigns/c1":
			_, _ = w.Write([]byte(`{"data":{"id":"c1"}}`))
		case "/projects/p1/responses":
			if r.URL.Query().Get("pageSize") != "10" || r.URL.Query().Get("startDate") != "2026-01-01" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"r1"}],"page":{"next":"c2"}}`))
		case "/projects/p1/campaigns/c1/responses":
			_, _ = w.Write([]byte(`{"data":[{"id":"r2"}],"page":{}}`))
		case "/projects/p1/campaigns/c1/statistics":
			_, _ = w.Write([]byte(`{"data":{"score":9}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"satismeter.get_project", map[string]any{"projectId": "p1"}, "project"},
		{"satismeter.list_surveys", map[string]any{"projectId": "p1"}, "surveys"},
		{"satismeter.get_survey", map[string]any{"projectId": "p1", "campaignId": "c1"}, "survey"},
		{"satismeter.list_project_responses", map[string]any{"projectId": "p1", "startDate": "2026-01-01", "pageSize": 10}, "responses"},
		{"satismeter.list_survey_responses", map[string]any{"projectId": "p1", "campaignId": "c1"}, "responses"},
		{"satismeter.get_survey_statistics", map[string]any{"projectId": "p1", "campaignId": "c1"}, "statistics"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: satismeterTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)[tc.key] == nil {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestSatismeterValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSatismeterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"title":"bad sm-secret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "satismeter.get_project", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "satismeter.get_project", Credentials: satismeterTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "satismeter.list_survey_responses", Credentials: satismeterTestCredentials,
		Input: map[string]any{"projectId": "p1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "satismeter.get_project", Credentials: satismeterTestCredentials,
		Input: map[string]any{"projectId": "p1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "satismeter.unknown", Credentials: satismeterTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
