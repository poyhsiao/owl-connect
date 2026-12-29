package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"app/database/factories"
	"app/services/runtime"
	"app/tests"
)

// BDD runtime-api-surface.feature scenarios 1-10

func TestRuntimeCatalogActionDetailAndSearch(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	auth := client.WithToken(plain)

	detail := auth.GetJSON("/v1/actions/trello.add_card_attachment_url")
	detail.AssertStatus(200)
	var action map[string]any
	if err := json.Unmarshal([]byte(detail.Body), &action); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if action["id"] != "trello.add_card_attachment_url" || action["service"] != "trello" {
		t.Fatalf("detail = %s, want trello action", detail.Body)
	}
	if _, ok := action["providerPermissions"]; !ok {
		t.Fatalf("detail missing providerPermissions: %s", detail.Body)
	}
	if _, ok := action["inputSchema"]; !ok {
		t.Fatalf("detail missing inputSchema: %s", detail.Body)
	}
	auth.GetJSON("/v1/actions/notready.action").AssertStatus(404)
	apiDetail := auth.GetJSON("/api/actions/trello.add_card_attachment_url")
	apiDetail.AssertStatus(200)
	if !strings.Contains(apiDetail.Body, `"id":"trello.add_card_attachment_url"`) || !strings.Contains(apiDetail.Body, `"providerPermissions":[]`) {
		t.Fatalf("api action detail = %s", apiDetail.Body)
	}

	search := auth.GetJSON("/v1/actions/search?q=card_attachment_url&limit=5")
	search.AssertStatus(200)
	var items []map[string]any
	if err := json.Unmarshal([]byte(search.Body), &items); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if len(items) == 0 || len(items) > 5 {
		t.Fatalf("search items = %d, want 1..5", len(items))
	}
	for _, item := range items {
		for _, key := range []string{"id", "service", "name", "description", "operationType", "authenticated", "inputSchema", "outputSchema"} {
			if _, ok := item[key]; !ok {
				t.Fatalf("search item missing %s: %v", key, item)
			}
		}
		if item["service"] != "trello" {
			t.Fatalf("search returned unrelated service %v for q=card", item["service"])
		}
	}

	auth.GetJSON("/v1/actions/search").AssertStatus(400)
	auth.GetJSON("/v1/actions/search?q=" + strings.Repeat("a", 257)).AssertStatus(400)
	auth.GetJSON("/v1/actions/search?q=card&limit=0").AssertStatus(400)
	auth.GetJSON("/v1/actions/search?q=card&limit=51").AssertStatus(400)
	auth.GetJSON("/v1/actions/search?q=card&service=trello").AssertStatus(200)

	apiSearch := auth.GetJSON("/api/actions/search?q=card_attachment_url&limit=5")
	apiSearch.AssertStatus(200)
	var apiItems []map[string]any
	if err := json.Unmarshal([]byte(apiSearch.Body), &apiItems); err != nil {
		t.Fatalf("decode api search: %v", err)
	}
	if len(apiItems) != len(items) || apiItems[0]["id"] != items[0]["id"] {
		t.Fatalf("api search = %s, want same results as /v1", apiSearch.Body)
	}

	client.GetJSON("/v1/actions/search?q=card").AssertStatus(401)
}

func TestRuntimeCatalogProviderSetupAndFiltering(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	auth := client.WithToken(plain)

	setup := auth.GetJSON("/v1/providers/trello/setup")
	setup.AssertStatus(200)
	var payload map[string]any
	if err := json.Unmarshal([]byte(setup.Body), &payload); err != nil {
		t.Fatalf("decode setup: %v", err)
	}
	if payload["service"] != "trello" {
		t.Fatalf("setup service = %v", payload["service"])
	}
	if !strings.Contains(setup.Body, "apiKey") || !strings.Contains(setup.Body, "apiToken") {
		t.Fatalf("setup missing credential fields: %s", setup.Body)
	}
	if !strings.Contains(setup.Body, "https://trello.com") {
		t.Fatalf("setup missing homepageUrl: %s", setup.Body)
	}

	oauthSetup := auth.GetJSON("/v1/providers/zoom/setup")
	oauthSetup.AssertStatus(200)
	if !strings.Contains(oauthSetup.Body, "oauthClient") || !strings.Contains(oauthSetup.Body, "clientId") {
		t.Fatalf("oauth setup = %s, want oauthClient summary", oauthSetup.Body)
	}

	auth.GetJSON("/v1/providers/notready/setup").AssertStatus(404)

	providers := auth.GetJSON("/v1/providers?q=trello")
	providers.AssertStatus(200)
	if !strings.Contains(providers.Body, `"service":"trello"`) || strings.Contains(providers.Body, `"service":"zoom"`) {
		t.Fatalf("providers filter = %s", providers.Body)
	}
	byService := auth.GetJSON("/v1/providers?service=trello&service=example")
	byService.AssertStatus(200)
	if !strings.Contains(byService.Body, `"service":"example"`) || !strings.Contains(byService.Body, `"service":"trello"`) || strings.Contains(byService.Body, `"service":"zoom"`) {
		t.Fatalf("providers service filter = %s", byService.Body)
	}
}
