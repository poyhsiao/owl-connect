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

const wereadTestCredentials = `{"apiKey":"weread-secret"}`

func newWereadTestExecutor(t *testing.T, handler http.HandlerFunc) *wereadExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWereadExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWereadActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth string
	var gotBody map[string]any
	executor := newWereadTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"errcode":0,"api_name":"` + providersString(gotBody["api_name"]) + `","books":[]}`))
	})

	inputs := map[string]map[string]any{
		"weread.search":                  {"keyword": "go", "scope": 1},
		"weread.get_book":                {"bookId": "b1"},
		"weread.list_chapters":           {"bookId": "b1"},
		"weread.get_reading_progress":    {"bookId": "b1"},
		"weread.get_shelf":               {},
		"weread.list_notebooks":          {"count": 10},
		"weread.list_highlights":         {"bookId": "b1"},
		"weread.list_my_reviews":         {"bookid": "b1"},
		"weread.get_underline_stats":     {"bookId": "b1", "chapterUid": 1},
		"weread.list_popular_highlights": {"bookId": "b1"},
		"weread.list_highlight_reviews":  {"bookId": "b1", "chapterUid": 1, "reviews": []any{}},
		"weread.get_review":              {"reviewId": "r1"},
		"weread.get_reading_stats":       {"mode": 1},
		"weread.list_book_reviews":       {"bookId": "b1"},
		"weread.list_recommendations":    {"count": 5},
		"weread.list_similar_books":      {"bookId": "b1"},
	}
	for action, input := range inputs {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: wereadTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if gotPath != "/api/agent/gateway" || gotAuth != "Bearer weread-secret" || gotBody["skill_version"] != wereadSkillVersion {
			t.Fatalf("%s: path=%s auth=%s body=%#v", action, gotPath, gotAuth, gotBody)
		}
		if out.(map[string]any)["api_name"] == "" {
			t.Fatalf("%s: missing api_name in %#v", action, out)
		}
		if action == "weread.list_similar_books" && (gotBody["count"] != float64(12) || gotBody["maxIdx"] != float64(0)) {
			t.Fatalf("list_similar_books defaults missing: %#v", gotBody)
		}
	}
}

func TestWereadValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWereadTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":20003,"errmsg":"invalid weread-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weread.get_shelf", Credentials: wereadTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "weread-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "weread.get_shelf", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "weread.unknown", Credentials: wereadTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func providersString(value any) string {
	text, _ := value.(string)
	return text
}
