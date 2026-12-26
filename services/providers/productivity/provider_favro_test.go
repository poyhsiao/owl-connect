package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const favroTestCredentials = `{"apiKey":"secret","email":"user@example.com","organizationId":"org1"}`

func favroTestExecutor(t *testing.T, handler http.HandlerFunc) *favroExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFavroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1"

	return executor
}

func favroExecute(executor *favroExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFavroExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		body   map[string]any
		header map[string]string
		bodyIn string
	}{
		{"favro.list_organizations", map[string]any{"page": 1, "backendIdentifier": "be1"}, http.MethodGet, "/api/v1/organizations", map[string]string{"page": "1"}, nil, map[string]string{"x-favro-backend-identifier": "be1"}, `{"entities":[{"organizationId":"org1"}],"page":1,"pages":2,"limit":10,"requestId":"req1"}`},
		{"favro.get_organization", nil, http.MethodGet, "/api/v1/organizations/org1", nil, nil, nil, `{"organizationId":"org1","name":"Acme"}`},
		{"favro.list_collections", map[string]any{"archived": true}, http.MethodGet, "/api/v1/collections", map[string]string{"archived": "true"}, nil, nil, `{"entities":[{"collectionId":"c1"}]}`},
		{"favro.list_widgets", map[string]any{"collectionId": "c1"}, http.MethodGet, "/api/v1/widgets", map[string]string{"collectionId": "c1"}, nil, nil, `{"entities":[{"widgetCommonId":"w1"}]}`},
		{"favro.get_widget", map[string]any{"widgetCommonId": "w/1"}, http.MethodGet, "/api/v1/widgets/w%2F1", nil, nil, nil, `{"widgetCommonId":"w/1"}`},
		{"favro.list_cards", map[string]any{"widgetCommonId": "w1", "descriptionFormat": "markdown"}, http.MethodGet, "/api/v1/cards", map[string]string{"widgetCommonId": "w1", "descriptionFormat": "markdown"}, nil, nil, `{"entities":[{"cardId":"1"}]}`},
		{"favro.get_card", map[string]any{"cardId": "c/1", "descriptionFormat": "plaintext"}, http.MethodGet, "/api/v1/cards/c%2F1", map[string]string{"descriptionFormat": "plaintext"}, nil, nil, `{"cardId":"c/1"}`},
		{"favro.create_card", map[string]any{"name": "Task", "widgetCommonId": "w1", "tags": []any{"a", "b"}}, http.MethodPost, "/api/v1/cards", nil, map[string]any{"name": "Task", "widgetCommonId": "w1", "tags": []any{"a", "b"}}, nil, `{"cardId":"new"}`},
		{"favro.update_card", map[string]any{"cardId": "c1", "name": "Renamed"}, http.MethodPut, "/api/v1/cards/c1", nil, map[string]any{"name": "Renamed"}, nil, `{"cardId":"c1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth, orgID string
			var query url.Values
			var body map[string]any
			var headers http.Header
			executor := favroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, orgID = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), r.Header.Get("organizationId")
				query, headers = r.URL.Query(), r.Header.Clone()
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.bodyIn))
			})

			out, err := favroExecute(executor, tc.action, tc.input, favroTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user@example.com:secret"))
			if method != tc.method || path != tc.path || auth != wantAuth || orgID != "org1" {
				t.Fatalf("request = %s %s auth=%q org=%q", method, path, auth, orgID)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.header {
				if got := headers.Get(key); got != want {
					t.Fatalf("header %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.body {
				got, ok := body[key]
				if !ok {
					t.Fatalf("body missing %s: %#v", key, body)
				}
				if wantList, isList := want.([]any); isList {
					list, ok := got.([]any)
					if !ok || len(list) != len(wantList) {
						t.Fatalf("body %s = %#v, want %#v", key, got, want)
					}
					for i := range wantList {
						if list[i] != wantList[i] {
							t.Fatalf("body %s[%d] = %#v, want %#v", key, i, list[i], wantList[i])
						}
					}
				} else if got != want {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok || len(record) == 0 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFavroExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := favroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"favro.unknown", nil, contract.ErrActionNotFound.Code},
		{"favro.get_widget", nil, contract.ErrInvalidInput.Code},
		{"favro.get_card", nil, contract.ErrInvalidInput.Code},
		{"favro.get_card", map[string]any{"cardId": "c1", "descriptionFormat": "html"}, contract.ErrInvalidInput.Code},
		{"favro.list_cards", map[string]any{"unique": true}, contract.ErrInvalidInput.Code},
		{"favro.create_card", nil, contract.ErrInvalidInput.Code},
		{"favro.update_card", map[string]any{"cardId": "c1"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := favroExecute(executor, tc.action, tc.input, favroTestCredentials)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFavroExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := favroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad secret or dXNlckBleGFtcGxlLmNvbTpzZWNyZXQ="}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":"secret","email":"user@example.com"}`, `{"apiKey":"secret","organizationId":"org1"}`} {
		_, err := favroExecute(executor, "favro.get_organization", nil, credentials)
		if err == nil || !strings.Contains(err.Error(), "credential") {
			t.Fatalf("credentials %s => err %v, want credential error", credentials, err)
		}
	}
	_, err := favroExecute(executor, "favro.get_organization", nil, favroTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "dXNlckBleGFtcGxlLmNvbTpzZWNyZXQ=") {
		t.Fatalf("secret leaked in error: %v", err)
	}

	rateLimited := favroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = favroExecute(rateLimited, "favro.get_organization", nil, favroTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
