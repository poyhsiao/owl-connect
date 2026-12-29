package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ploidTestCredentials = `{"apiKey":"ploid-secret"}`

func newPloidTestExecutor(t *testing.T, handler http.HandlerFunc) *ploidExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPloidExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPloidActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		check  func(t *testing.T, body map[string]any, headers http.Header)
	}{
		{
			"ploid.get_account_profile", map[string]any{}, http.MethodGet, "/v1/account/profile", "",
			func(t *testing.T, _ map[string]any, h http.Header) {
				if h.Get("Authorization") != "Bearer ploid-secret" {
					t.Fatalf("auth = %q", h.Get("Authorization"))
				}
			},
		},
		{
			"ploid.search_people_candidates",
			map[string]any{"body": map[string]any{"name": "Ada Lovelace"}, "idempotencyKey": "idem-1"},
			http.MethodPost, "/v1/search/candidates", "",
			func(t *testing.T, body map[string]any, h http.Header) {
				if body["name"] != "Ada Lovelace" || h.Get("Idempotency-Key") != "idem-1" {
					t.Fatalf("body=%#v key=%q", body, h.Get("Idempotency-Key"))
				}
			},
		},
		{
			"ploid.get_monitor_run",
			map[string]any{"id": "m1", "runId": "r1"},
			http.MethodGet, "/v1/monitors/m1/runs/r1", "",
			func(t *testing.T, body map[string]any, _ http.Header) {
				if len(body) != 0 {
					t.Fatalf("unexpected body: %#v", body)
				}
			},
		},
		{
			"ploid.list_monitor_items",
			map[string]any{"id": "m1", "cursor": "c1", "limit": float64(20)},
			http.MethodGet, "/v1/monitors/m1/items", "cursor=c1&limit=20", nil,
		},
		{
			"ploid.update_monitor",
			map[string]any{"id": "m1", "body": map[string]any{"query": "new"}},
			http.MethodPatch, "/v1/monitors/m1", "",
			func(t *testing.T, body map[string]any, _ http.Header) {
				if body["query"] != "new" {
					t.Fatalf("body=%#v", body)
				}
			},
		},
		{
			"ploid.cancel_person_run",
			map[string]any{"id": "r1"},
			http.MethodDelete, "/v1/person/runs/r1", "", nil,
		},
		{
			"ploid.export_set",
			map[string]any{"id": "s1"},
			http.MethodGet, "/v1/sets/s1/export", "format=json", nil,
		},
		{
			"ploid.start_dataset",
			map[string]any{"body": map[string]any{"entity": "person", "rows": []any{}, "columns": []any{}}},
			http.MethodPost, "/v1/datasets", "",
			func(t *testing.T, body map[string]any, _ http.Header) {
				if body["mode"] != "async" {
					t.Fatalf("body=%#v", body)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query string
			var body map[string]any
			var headers http.Header
			executor := newPloidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query, headers = r.Method, r.URL.Path, r.URL.RawQuery, r.Header
				if r.Body != nil {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: ploidTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || out == nil {
				t.Fatalf("%s %s?%s out=%#v", method, path, query, out)
			}
			if tc.check != nil {
				tc.check(t, body, headers)
			}
		})
	}
}

func TestPloidAllActionsRecognized(t *testing.T) {
	t.Parallel()
	executor := newPloidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true,"data":{"run_id":"r1","status":"pending"}}`)
	})
	raw, err := os.ReadFile("../../../services/catalog/ploid.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Actions []struct {
			ID          string `json:"id"`
			InputSchema struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Required []string `json:"required"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, action := range catalog.Actions {
		body := map[string]any{}
		for _, key := range action.InputSchema.Properties["body"].Required {
			body[key] = "x"
		}
		input := map[string]any{"id": "x", "runId": "r", "body": body}
		for _, key := range action.InputSchema.Required {
			if key == "body" {
				continue
			}
			if _, ok := input[key]; !ok {
				input[key] = "x"
			}
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action.ID, Input: input, Credentials: ploidTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action.ID, err)
		}
	}
}

func TestPloidValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPloidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal_error","message":"ploid-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"ploid.get_monitor", map[string]any{}},
		{"ploid.get_monitor_run", map[string]any{"id": "m1"}},
		{"ploid.get_monitor_run", map[string]any{"id": "..", "runId": "r1"}},
		{"ploid.search_people_candidates", map[string]any{}},
		{"ploid.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: ploidTestCredentials,
		})
		if tc.action == "ploid.unknown" {
			providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
		} else {
			providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
		}
	}

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ploid.get_account_profile", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ploid.get_account_profile", Credentials: ploidTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "ploid-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	invalidKey := newPloidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_api_key","message":"bad token"}}`)
	})
	_, err = invalidKey.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ploid.get_account_profile", Credentials: ploidTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	limited := newPloidTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"code":"rate_limited","message":"slow down"}}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ploid.get_account_profile", Credentials: ploidTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
