package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const bingWebmasterTestCredentials = `{"apiKey":"test-key"}`

func newBingWebmasterTestExecutor(t *testing.T, handler http.HandlerFunc) *bingWebmasterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &bingWebmasterExecutor{client: server.Client(), baseURL: server.URL}
}

func TestBingWebmasterListSites(t *testing.T) {
	t.Parallel()

	executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/GetUserSites" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("apikey"); got != "test-key" {
			t.Errorf("apikey = %q", got)
		}
		_, _ = io.WriteString(w, `{"d":[{"Url":"https://example.com","IsVerified":true}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bing_webmaster.list_sites", Credentials: bingWebmasterTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_sites: %v", err)
	}
	sites := out.(map[string]any)["sites"].([]any)
	if len(sites) != 1 || sites[0].(map[string]any)["Url"] != "https://example.com" {
		t.Fatalf("sites = %#v", sites)
	}
}

func TestBingWebmasterJSONQueryFields(t *testing.T) {
	t.Parallel()

	executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/GetPageQueryStats" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("siteUrl"); got != "https://example.com" {
			t.Errorf("siteUrl = %q", got)
		}
		if got := r.URL.Query().Get("page"); got != `"https://example.com/a"` {
			t.Errorf("page = %q", got)
		}
		_, _ = io.WriteString(w, `{"d":[{"Query":"go","Clicks":2}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bing_webmaster.get_page_query_stats", Credentials: bingWebmasterTestCredentials,
		Input: map[string]any{"siteUrl": "https://example.com", "page": "https://example.com/a"},
	})
	if err != nil {
		t.Fatalf("get_page_query_stats: %v", err)
	}
	if len(out.(map[string]any)["stats"].([]any)) != 1 {
		t.Fatalf("out = %#v", out)
	}
}

func TestBingWebmasterPostActions(t *testing.T) {
	t.Parallel()

	var bodies []map[string]any
	executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if got := r.URL.Query().Get("apikey"); got != "test-key" {
			t.Errorf("apikey = %q", got)
		}
		var body map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		switch r.URL.Path {
		case "/AddSite":
			// No payload: a POST action reports success.
		case "/SubmitUrl":
			_, _ = io.WriteString(w, `{"d":true}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	added, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bing_webmaster.add_site", Credentials: bingWebmasterTestCredentials,
		Input: map[string]any{"siteUrl": "https://example.com"},
	})
	if err != nil {
		t.Fatalf("add_site: %v", err)
	}
	if added.(map[string]any)["success"] != true {
		t.Fatalf("added = %#v", added)
	}

	submitted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bing_webmaster.submit_url", Credentials: bingWebmasterTestCredentials,
		Input: map[string]any{"siteUrl": "https://example.com", "url": "https://example.com/a"},
	})
	if err != nil {
		t.Fatalf("submit_url: %v", err)
	}
	if submitted.(map[string]any)["submitted"] != true {
		t.Fatalf("submitted = %#v", submitted)
	}
	if bodies[0]["siteUrl"] != "https://example.com" || bodies[1]["url"] != "https://example.com/a" {
		t.Fatalf("bodies = %#v", bodies)
	}
}

func TestBingWebmasterInvalidResponse(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		body string
	}{
		{"missing d", `{"ok":true}`},
		{"array instead of object", `[]`},
		{"wrong kind", `{"d":{"unexpected":true}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bing_webmaster.list_sites", Credentials: bingWebmasterTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestBingWebmasterInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "bing_webmaster.add_site", Credentials: bingWebmasterTestCredentials,
		Input: map[string]any{"siteUrl": make(chan int)},
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestBingWebmasterUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"Message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"Message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"Message":"bad site"}`, "provider_error", http.StatusBadRequest},
		{"error envelope", http.StatusOK, `{"ErrorCode":7,"Message":"invalid api key"}`, "provider_error", http.StatusBadGateway},
		{"server error", http.StatusInternalServerError, `oops`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "bing_webmaster.list_sites", Credentials: bingWebmasterTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBingWebmasterCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newBingWebmasterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bing_webmaster.list_sites", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBingWebmasterUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBingWebmasterExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bing_webmaster.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
