package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dropcontactTestCredentials = `{"apiKey":"test-key"}`

func newDropcontactTestExecutor(t *testing.T, handler http.HandlerFunc) *dropcontactExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDropcontactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDropcontactSubmitEnrichment(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotBody map[string]any
	executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-access-token")
		if r.Method != http.MethodPost || r.URL.Path != "/v1/enrich/all" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = io.WriteString(w, `{"success":true,"request_id":"req-1","credits_left":12}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dropcontact.submit_enrichment",
		Input: map[string]any{
			"data": []any{
				map[string]any{"email": " a@example.com ", "company": "Acme", "custom": "kept"},
				map[string]any{"first_name": "Ada", "last_name": "Lovelace", "website": "ada.dev"},
			},
			"siren":    true,
			"language": "en",
		},
		Credentials: dropcontactTestCredentials,
	})
	if err != nil {
		t.Fatalf("submit_enrichment: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-access-token = %q", gotKey)
	}
	if gotBody["siren"] != true || gotBody["language"] != "en" {
		t.Fatalf("body = %#v", gotBody)
	}
	contacts := gotBody["data"].([]any)
	first := contacts[0].(map[string]any)
	if first["email"] != "a@example.com" || first["custom"] != "kept" {
		t.Fatalf("first contact = %#v", first)
	}
	payload := out.(map[string]any)
	if payload["success"] != true || payload["request_id"] != "req-1" || payload["credits_left"] != 12 {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestDropcontactGetEnrichmentResult(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if r.URL.Path != "/v1/enrich/all/req-1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"success":false,"error":true,"reason":"bad data","credits_left":3,
			"data":[{"email":"a@example.com"},1,"x"]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "dropcontact.get_enrichment_result",
		Input:       map[string]any{"request_id": "req-1", "forceResults": true},
		Credentials: dropcontactTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_enrichment_result: %v", err)
	}
	if gotQuery.Get("forceResults") != "true" {
		t.Fatalf("query = %#v", gotQuery)
	}
	payload := out.(map[string]any)
	if payload["status"] != "failed" || payload["reason"] != "bad data" || payload["credits_left"] != 3 {
		t.Fatalf("payload = %#v", payload)
	}
	if data := payload["data"].([]any); len(data) != 1 {
		t.Fatalf("data = %#v", data)
	}
}

func TestDropcontactStatuses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		body   string
		status string
	}{
		{"running", `{}`, "running"},
		{"succeeded", `{"success":true}`, "succeeded"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "dropcontact.get_enrichment_result", Input: map[string]any{"request_id": "r"},
				Credentials: dropcontactTestCredentials,
			})
			if err != nil {
				t.Fatalf("get_enrichment_result: %v", err)
			}
			if status := out.(map[string]any)["status"]; status != test.status {
				t.Fatalf("status = %#v, want %q", status, test.status)
			}
		})
	}
}

func TestDropcontactInputValidation(t *testing.T) {
	t.Parallel()

	executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"data not array", "dropcontact.submit_enrichment", map[string]any{"data": "x"}},
		{"contact not object", "dropcontact.submit_enrichment", map[string]any{"data": []any{1}}},
		{"contact without identity", "dropcontact.submit_enrichment", map[string]any{"data": []any{map[string]any{"phone": "1"}}}},
		{"missing request id", "dropcontact.get_enrichment_result", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: dropcontactTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestDropcontactMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"invalid json", `nope`},
		{"not object", `[]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "dropcontact.get_enrichment_result", Input: map[string]any{"request_id": "r"},
				Credentials: dropcontactTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestDropcontactUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", 502},
		{"forbidden", http.StatusForbidden, ``, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"reason":"bad"}`, "invalid_input", 422},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "dropcontact.get_enrichment_result", Input: map[string]any{"request_id": "r"},
				Credentials: dropcontactTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestDropcontactCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newDropcontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dropcontact.get_enrichment_result", Input: map[string]any{"request_id": "r"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestDropcontactUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewDropcontactExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dropcontact.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
