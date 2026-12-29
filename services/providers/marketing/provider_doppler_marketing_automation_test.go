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

const dopplerMarketingCredentials = `{"apiKey":"dma-secret","accountEmail":"user@example.com"}`

func newDopplerMarketingTestExecutor(t *testing.T, handler http.HandlerFunc) *DopplerMarketingAutomationExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DopplerMarketingAutomationExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDopplerMarketingAutomationActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		body    string
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name: "list lists", action: "doppler_marketing_automation.list_lists",
			input:  map[string]any{"page": 1, "perPage": 10},
			method: http.MethodGet, path: "/accounts/user%40example.com/lists", query: "page=1&per_page=10",
			payload: `{"items":[{"listId":5,"name":"News","subscribersCount":12}],"pageSize":10,"itemsCount":1,"currentPage":1}`,
			check: func(t *testing.T, out map[string]any) {
				lists := out["lists"].([]any)
				if len(lists) != 1 || lists[0].(map[string]any)["listId"] != float64(5) {
					t.Fatalf("lists = %#v", lists)
				}
				if out["itemsCount"] != 1 {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "get list", action: "doppler_marketing_automation.get_list", input: map[string]any{"listId": 5},
			method: http.MethodGet, path: "/accounts/user%40example.com/lists/5",
			payload: `{"listId":5,"name":"News"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["list"].(map[string]any)["name"] != "News" {
					t.Fatalf("list = %#v", out["list"])
				}
			},
		},
		{
			name: "create list", action: "doppler_marketing_automation.create_list", input: map[string]any{"name": "Promo"},
			method: http.MethodPost, path: "/accounts/user%40example.com/lists", body: `{"name":"Promo"}`,
			payload: `{"createdResourceId":9,"message":"created"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["createdResourceId"] != "9" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "update list", action: "doppler_marketing_automation.update_list",
			input:  map[string]any{"listId": 5, "name": "Renamed"},
			method: http.MethodPut, path: "/accounts/user%40example.com/lists/5", body: `{"name":"Renamed"}`,
			payload: `{"message":"updated"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["message"] != "updated" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "delete list", action: "doppler_marketing_automation.delete_list", input: map[string]any{"listId": 5},
			method: http.MethodDelete, path: "/accounts/user%40example.com/lists/5", payload: `{"message":"deleted"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["message"] != "deleted" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "list subscribers", action: "doppler_marketing_automation.list_subscribers",
			method: http.MethodGet, path: "/accounts/user%40example.com/subscribers",
			payload: `{"items":[{"email":"a@example.com","fields":[{"name":"FIRSTNAME","value":"A"}]}]}`,
			check: func(t *testing.T, out map[string]any) {
				subscribers := out["subscribers"].([]any)
				if len(subscribers) != 1 || subscribers[0].(map[string]any)["email"] != "a@example.com" {
					t.Fatalf("subscribers = %#v", subscribers)
				}
			},
		},
		{
			name: "list list subscribers", action: "doppler_marketing_automation.list_list_subscribers",
			input:  map[string]any{"listId": 5},
			method: http.MethodGet, path: "/accounts/user%40example.com/lists/5/subscribers",
			payload: `{"items":[{"email":"a@example.com"}]}`,
			check: func(t *testing.T, out map[string]any) {
				if len(out["subscribers"].([]any)) != 1 {
					t.Fatalf("subscribers = %#v", out["subscribers"])
				}
			},
		},
		{
			name: "get subscriber", action: "doppler_marketing_automation.get_subscriber",
			input:  map[string]any{"email": "a@example.com"},
			method: http.MethodGet, path: "/accounts/user%40example.com/subscribers/a%40example.com",
			payload: `{"email":"a@example.com","status":"active"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["subscriber"].(map[string]any)["status"] != "active" {
					t.Fatalf("subscriber = %#v", out["subscriber"])
				}
			},
		},
		{
			name: "add subscriber to list", action: "doppler_marketing_automation.add_subscriber_to_list",
			input:  map[string]any{"listId": 5, "email": "a@example.com", "fields": []any{map[string]any{"name": "FIRSTNAME", "value": "A"}}},
			method: http.MethodPost, path: "/accounts/user%40example.com/lists/5/subscribers",
			body:    `{"email":"a@example.com","fields":[{"name":"FIRSTNAME","value":"A"}]}`,
			payload: `{"message":"added"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["message"] != "added" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
		{
			name: "remove subscriber from list", action: "doppler_marketing_automation.remove_subscriber_from_list",
			input:  map[string]any{"listId": 5, "email": "a@example.com"},
			method: http.MethodDelete, path: "/accounts/user%40example.com/lists/5/subscribers/a%40example.com",
			payload: `{"message":"removed"}`,
			check: func(t *testing.T, out map[string]any) {
				if out["message"] != "removed" {
					t.Fatalf("out = %#v", out)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDopplerMarketingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "token dma-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				if tc.body != "" {
					var got, want any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode: %v", err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					gotJSON, _ := json.Marshal(got)
					wantJSON, _ := json.Marshal(want)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: dopplerMarketingCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDopplerMarketingValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDopplerMarketingTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow dma-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"doppler_marketing_automation.get_list", nil},
		{"doppler_marketing_automation.create_list", nil},
		{"doppler_marketing_automation.get_subscriber", nil},
		{"doppler_marketing_automation.list_lists", map[string]any{"page": "1"}},
		{"doppler_marketing_automation.add_subscriber_to_list", map[string]any{"listId": 5, "email": "a@example.com", "fields": "bad"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dopplerMarketingCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`, `{"apiKey":"dma-secret"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "doppler_marketing_automation.list_lists", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "doppler_marketing_automation.list_lists", Credentials: dopplerMarketingCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dma-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad dma-secret"}`))
	})
	errorExecutor := &DopplerMarketingAutomationExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "doppler_marketing_automation.list_lists", Credentials: dopplerMarketingCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dma-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "doppler_marketing_automation.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
