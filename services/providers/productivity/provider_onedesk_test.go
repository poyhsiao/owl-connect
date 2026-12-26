package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const onedeskTestCredentials = `{"apiKey":"onedesk-secret"}`

func newOnedeskTestExecutor(t *testing.T, handler http.HandlerFunc) *onedeskExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOnedeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOnedeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		body   any
		reply  string
	}{
		{"onedesk.get_organization_profile", nil, http.MethodGet, "/rest/public/organization/profileAndPolicy", nil, `{"code":"OK","data":{"organizationName":"Acme"}}`},
		{"onedesk.filter_projects", map[string]any{"limit": 5, "isAsc": true}, http.MethodPost, "/rest/public/projects/filter", map[string]any{"limit": float64(5), "isAsc": true}, `{"code":"OK","data":["p1"],"totalNum":1}`},
		{"onedesk.get_project", map[string]any{"id": 12}, http.MethodGet, "/rest/public/projects/id/12", nil, `{"code":"OK","data":{"id":12}}`},
		{"onedesk.filter_items", map[string]any{"itemTypes": []any{"ticket"}, "customFields": []any{map[string]any{"name": "priority", "value": "high"}}}, http.MethodPost, "/rest/public/items/filter", map[string]any{"itemType": []any{"ticket"}, "customFields": []any{map[string]any{"property": "priority", "value": "high"}}}, `{"code":"OK","data":["i1"]}`},
		{"onedesk.get_item", map[string]any{"externalId": "EXT-1"}, http.MethodGet, "/rest/public/items/externalId/EXT-1", nil, `{"code":"OK","data":{"id":1}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOnedeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("got %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if r.Header.Get("OD-Public-API-Key") != "onedesk-secret" {
					t.Errorf("OD-Public-API-Key = %q", r.Header.Get("OD-Public-API-Key"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.reply))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: onedeskTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOnedeskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOnedeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"onedesk-secret throttled"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"onedesk.filter_items", nil},
		{"onedesk.filter_items", map[string]any{"itemTypes": []any{"ticket"}, "limit": 0}},
		{"onedesk.filter_items", map[string]any{"itemTypes": []any{"ticket"}, "limit": 201}},
		{"onedesk.filter_projects", map[string]any{"offset": -1}},
		{"onedesk.get_item", nil},
		{"onedesk.get_project", nil},
		{"onedesk.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: onedeskTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "onedesk.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onedesk.get_organization_profile",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "onedesk.get_organization_profile",
		Credentials: onedeskTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "onedesk-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
