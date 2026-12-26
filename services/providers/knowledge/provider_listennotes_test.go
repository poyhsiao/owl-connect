package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const listennotesTestCredentials = `{"apiKey":"ln-secret"}`

func newListennotesTestExecutor(t *testing.T, handler http.HandlerFunc) *listennotesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewListennotesExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestListennotesActions(t *testing.T) {
	t.Parallel()

	executor := newListennotesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-ListenAPI-Key") != "ln-secret" {
			t.Errorf("header=%q", r.Header.Get("X-ListenAPI-Key"))
		}
		switch r.URL.Path {
		case "/search":
			if r.URL.Query().Get("q") != "tech" || r.URL.Query().Get("type") != "podcast" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"took":1,"count":1,"total":1,"results":[{"id":"p1","title":"Tech"}]}`)
		case "/typeahead":
			_, _ = io.WriteString(w, `{"terms":["tech"],"genres":[],"podcasts":[]}`)
		case "/podcasts/p1":
			_, _ = io.WriteString(w, `{"id":"p1","title":"Tech","episodes":[]}`)
		case "/podcasts/p1/recommendations":
			_, _ = io.WriteString(w, `{"recommendations":[{"id":"p2","title":"More"}]}`)
		case "/episodes/e1":
			_, _ = io.WriteString(w, `{"id":"e1","title":"Episode"}`)
		case "/best_podcasts":
			_, _ = io.WriteString(w, `{"total":1,"page_number":1,"has_next":false,"has_previous":false,"podcasts":[{"id":"p1"}]}`)
		case "/genres":
			_, _ = io.WriteString(w, `{"genres":[{"id":1,"name":"Tech"}]}`)
		case "/regions":
			_, _ = io.WriteString(w, `{"regions":[{"key":"us","name":"United States"}]}`)
		case "/languages":
			_, _ = io.WriteString(w, `{"languages":["English"]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, action := range []string{
		"listennotes.search", "listennotes.typeahead", "listennotes.get_podcast",
		"listennotes.get_episode", "listennotes.get_best_podcasts", "listennotes.get_genres",
		"listennotes.get_regions", "listennotes.get_languages", "listennotes.get_related_podcasts",
	} {
		input := map[string]any{}
		switch action {
		case "listennotes.search":
			input["q"] = "tech"
			input["type"] = "podcast"
		case "listennotes.typeahead":
			input["q"] = "tech"
		case "listennotes.get_podcast", "listennotes.get_related_podcasts":
			input["id"] = "p1"
		case "listennotes.get_episode":
			input["id"] = "e1"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: listennotesTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestListennotesInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newListennotesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"ln-secret leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "listennotes.search", Credentials: listennotesTestCredentials},
		{ActionID: "listennotes.search", Input: map[string]any{"q": "x", "type": "invalid"}, Credentials: listennotesTestCredentials},
		{ActionID: "listennotes.get_podcast", Credentials: listennotesTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listennotes.get_languages", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "listennotes.get_languages", Credentials: listennotesTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "ln-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
