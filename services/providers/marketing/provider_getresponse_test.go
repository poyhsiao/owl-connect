package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func getresponseTestExecutor(t *testing.T, handler http.HandlerFunc) *getresponseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGetresponseExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGetresponseActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gr-secret"}`

	t.Run("list campaigns with pagination", func(t *testing.T) {
		t.Parallel()
		var gotQuery, gotAuth string
		executor := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotQuery, gotAuth = r.URL.RawQuery, r.Header.Get("X-Auth-Token")
			w.Header().Set("TotalCount", "1")
			w.Header().Set("CurrentPage", "1")
			w.Header().Set("TotalPages", "1")
			_, _ = w.Write([]byte(`[{"campaignId":"c1","name":"News","isDefault":"true"}]`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.list_campaigns", Credentials: credentials,
			Input: map[string]any{"name": "News", "page": float64(1), "perPage": float64(10)},
		})
		if err != nil {
			t.Fatalf("list_campaigns: %v", err)
		}
		if gotAuth != "api-key gr-secret" || !strings.Contains(gotQuery, "query%5Bname%5D=News") {
			t.Fatalf("upstream ?%s auth=%q", gotQuery, gotAuth)
		}
		result := out.(map[string]any)
		campaigns := result["campaigns"].([]any)
		if len(campaigns) != 1 || campaigns[0].(map[string]any)["isDefault"] != true {
			t.Fatalf("campaigns = %#v", campaigns)
		}
		if result["pagination"].(map[string]any)["totalCount"] != float64(1) {
			t.Fatalf("pagination = %#v", result["pagination"])
		}
	})

	t.Run("campaign CRUD", func(t *testing.T) {
		t.Parallel()
		seen := map[string]string{}
		executor := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.Method+" "+r.URL.EscapedPath()] = r.Method
			_, _ = w.Write([]byte(`{"campaignId":"c1","name":"News"}`))
		})
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"getresponse.get_campaign", map[string]any{"campaignId": "c/1"}},
			{"getresponse.create_campaign", map[string]any{"name": "News"}},
			{"getresponse.update_campaign", map[string]any{"campaignId": "c1", "name": "Updated"}},
		} {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if out.(map[string]any)["campaign"].(map[string]any)["campaignId"] != "c1" {
				t.Fatalf("%s: out = %#v", tc.action, out)
			}
		}
		if seen["GET /campaigns/c%2F1"] == "" || seen["POST /campaigns"] == "" || seen["POST /campaigns/c1"] == "" {
			t.Fatalf("requests = %v", seen)
		}
	})

	t.Run("contact create, update, delete", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotPath string
		executor := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath = r.Method, r.URL.Path
			w.WriteHeader(http.StatusAccepted)
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.create_contact", Credentials: credentials,
			Input: map[string]any{"email": "a@b.com", "campaignId": "c1"},
		})
		if err != nil {
			t.Fatalf("create_contact: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/contacts" || out.(map[string]any)["accepted"] != true {
			t.Fatalf("create_contact = %s %s %#v", gotMethod, gotPath, out)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.delete_contact", Credentials: credentials,
			Input: map[string]any{"contactId": "ct1"},
		})
		if err != nil {
			t.Fatalf("delete_contact: %v", err)
		}
		if gotMethod != http.MethodDelete || gotPath != "/contacts/ct1" {
			t.Fatalf("delete_contact = %s %s", gotMethod, gotPath)
		}
	})

	t.Run("newsletters redact secrets and statistics", func(t *testing.T) {
		t.Parallel()
		executor := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/statistics"):
				_, _ = w.Write([]byte(`[{"timeInterval":"2026-01-01","sent":10,"totalOpened":5}]`))
			default:
				_, _ = w.Write([]byte(`[{"newsletterId":"n1","name":"Welcome","sendSettings":{"externalLexpad":{"dataSourceToken":"secret-token"}}}]`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.list_newsletters", Credentials: credentials, Input: map[string]any{},
		})
		if err != nil {
			t.Fatalf("list_newsletters: %v", err)
		}
		raw := out.(map[string]any)["newsletters"].([]any)[0].(map[string]any)["raw"].(map[string]any)
		lexpad := raw["sendSettings"].(map[string]any)["externalLexpad"].(map[string]any)
		if _, found := lexpad["dataSourceToken"]; found {
			t.Fatalf("dataSourceToken leaked: %#v", lexpad)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.get_newsletter_statistics", Credentials: credentials,
			Input: map[string]any{"newsletterId": "n1"},
		})
		if err != nil {
			t.Fatalf("get_newsletter_statistics: %v", err)
		}
		stats := out.(map[string]any)["statistics"].([]any)
		if len(stats) != 1 || stats[0].(map[string]any)["sent"] != float64(10) {
			t.Fatalf("stats = %#v", stats)
		}
	})

	t.Run("custom fields and tags", func(t *testing.T) {
		t.Parallel()
		executor := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/custom-fields":
				_, _ = w.Write([]byte(`[{"customFieldId":"cf1","name":"Age"}]`))
			case "/tags":
				_, _ = w.Write([]byte(`[{"tagId":"t1","name":"VIP"}]`))
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.list_custom_fields", Credentials: credentials, Input: map[string]any{},
		})
		if err != nil || len(out.(map[string]any)["customFields"].([]any)) != 1 {
			t.Fatalf("list_custom_fields = %#v %v", out, err)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.list_tags", Credentials: credentials, Input: map[string]any{},
		})
		if err != nil || len(out.(map[string]any)["tags"].([]any)) != 1 {
			t.Fatalf("list_tags = %#v %v", out, err)
		}
	})
}

func TestGetresponseErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gr-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGetresponseExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"getresponse.create_campaign", map[string]any{}},
			{"getresponse.create_contact", map[string]any{"email": "a@b.com"}},
			{"getresponse.update_contact", map[string]any{}},
			{"getresponse.get_newsletter_statistics", map[string]any{}},
			{"getresponse.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "getresponse.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGetresponseExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "getresponse.list_tags", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down gr-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.list_tags", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gr-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := getresponseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getresponse.list_tags", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
