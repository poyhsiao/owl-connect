package marketing

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newBrazeTestExecutor(t *testing.T, handler http.HandlerFunc) (*brazeExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrazeExecutor()
	executor.baseURL = server.URL

	return executor, `{"apiKey":"test-key","restEndpoint":"https://rest.iad-01.braze.com"}`
}

func TestBrazeListCampaigns(t *testing.T) {
	t.Parallel()

	var gotAuth, gotPage, gotArchived, gotSort, gotEdited string
	executor, credentials := newBrazeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("authorization")
		query := r.URL.Query()
		gotPage, gotArchived, gotSort, gotEdited = query.Get("page"), query.Get("include_archived"), query.Get("sort_direction"), query.Get("last_edit.time[gt]")
		if r.URL.Path != "/campaigns/list" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"message":"ok","campaigns":[{"id":"c1","name":"Launch","last_edited":"2026-01-01","is_api_campaign":true,"tags":["a"]}]}`)
	})

	out, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "braze.list_campaigns",
		Input: map[string]any{
			"page": float64(2), "includeArchived": true, "sortDirection": "desc", "lastEditedAfter": "2026-01-01T00:00:00",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_campaigns: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotPage != "2" || gotArchived != "true" || gotSort != "desc" || gotEdited != "2026-01-01T00:00:00" {
		t.Fatalf("request = auth %q, page %q, archived %q, sort %q, edited %q", gotAuth, gotPage, gotArchived, gotSort, gotEdited)
	}
	payload := out.(map[string]any)
	if payload["message"] != "ok" {
		t.Fatalf("message = %#v", payload["message"])
	}
	campaigns := payload["campaigns"].([]any)
	item := campaigns[0].(map[string]any)
	if item["id"] != "c1" || item["name"] != "Launch" || item["isApiCampaign"] != true {
		t.Fatalf("campaign = %#v", item)
	}
	if tags := item["tags"].([]any); len(tags) != 1 || tags[0] != "a" {
		t.Fatalf("tags = %#v", tags)
	}
}

func TestBrazeDetails(t *testing.T) {
	t.Parallel()

	executor, credentials := newBrazeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch r.URL.Path {
		case "/campaigns/details":
			if query.Get("campaign_id") != "c9" || query.Get("post_launch_draft_version") != "true" {
				t.Errorf("campaign query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"message":"ok","name":"Launch","description":null,"channels":["email"],"messages":{"1":{}}}`)
		case "/canvas/details":
			if query.Get("canvas_id") != "v9" || query.Get("include_has_translatable_content") != "true" {
				t.Errorf("canvas query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"message":"ok","name":"Journey","first_entry":null,"variants":[{"id":1}],"steps":[{"id":2}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID:    "braze.get_campaign_details",
		Input:       map[string]any{"campaignId": "c9", "postLaunchDraftVersion": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_campaign_details: %v", err)
	}
	campaign := out.(map[string]any)["campaign"].(map[string]any)
	if campaign["id"] != "c9" || campaign["name"] != "Launch" {
		t.Fatalf("campaign = %#v", campaign)
	}
	if description, present := campaign["description"]; !present || description != nil {
		t.Fatalf("description = %#v, present %v", description, present)
	}
	if channels := campaign["channels"].([]any); len(channels) != 1 || channels[0] != "email" {
		t.Fatalf("channels = %#v", channels)
	}

	out, err = executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID:    "braze.get_canvas_details",
		Input:       map[string]any{"canvasId": "v9", "includeHasTranslatableContent": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_canvas_details: %v", err)
	}
	canvas := out.(map[string]any)["canvas"].(map[string]any)
	if canvas["id"] != "v9" || canvas["name"] != "Journey" {
		t.Fatalf("canvas = %#v", canvas)
	}
	if firstEntry, present := canvas["firstEntry"]; !present || firstEntry != nil {
		t.Fatalf("firstEntry = %#v, present %v", firstEntry, present)
	}
	if variants := canvas["variants"].([]any); len(variants) != 1 {
		t.Fatalf("variants = %#v", variants)
	}
}

func TestBrazeInvalidInput(t *testing.T) {
	t.Parallel()

	executor, credentials := newBrazeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing campaign id", "braze.get_campaign_details", map[string]any{}},
		{"missing canvas id", "braze.get_canvas_details", map[string]any{}},
		{"non-integer page", "braze.list_campaigns", map[string]any{"page": "two"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBrazeUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, credentials := newBrazeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
				ActionID: "braze.list_campaigns", Input: map[string]any{}, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBrazeRedirectClientRechecksTargets(t *testing.T) {
	t.Parallel()

	executor := NewBrazeExecutor()
	client := executor.redirectClient(context.Background())
	private := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	if err := client.CheckRedirect(private, nil); err == nil {
		t.Fatal("redirect to private address was allowed")
	}
	public := httptest.NewRequest(http.MethodGet, "http://93.184.216.34/campaigns/list", nil)
	if err := client.CheckRedirect(public, nil); err != nil {
		t.Fatalf("redirect to public address failed: %v", err)
	}
	if err := executor.redirectClient(marketingPrivateTestContext()).CheckRedirect(private, nil); err != nil {
		t.Fatalf("private network redirect should be allowed: %v", err)
	}
}

func TestBrazeUpstreamErrorsRedactSecret(t *testing.T) {
	t.Parallel()

	executor, credentials := newBrazeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid test-key"}`)
	})
	_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
		ActionID: "braze.list_campaigns", Input: map[string]any{}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "test-key") {
		t.Fatalf("upstream error leaked credential: %v", err)
	}
}

func TestBrazeCredentialErrors(t *testing.T) {
	t.Parallel()

	executor, _ := newBrazeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{
		"",
		"not json",
		`{"apiKey":" "}`,
		`{"apiKey":"key"}`,
		`{"apiKey":"key","restEndpoint":"http://rest.iad-01.braze.com"}`,
		`{"apiKey":"key","restEndpoint":"https://rest.iad-01.braze.com/api"}`,
	} {
		_, err := executor.Execute(marketingPrivateTestContext(), contract.ExecuteRequest{
			ActionID: "braze.list_campaigns", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
