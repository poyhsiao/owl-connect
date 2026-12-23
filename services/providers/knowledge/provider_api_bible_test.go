package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiBibleTestCredentials = `{"apiKey":"test-key"}`

func newApiBibleTestExecutor(t *testing.T, handler http.HandlerFunc) *apiBibleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApiBibleExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestApiBibleListAndContentActions(t *testing.T) {
	t.Parallel()

	requests := map[string]map[string]string{}
	executor := newApiBibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query := map[string]string{}
		for key := range r.URL.Query() {
			query[key] = r.URL.Query().Get(key)
		}
		requests[r.URL.Path] = query
		if r.Header.Get("api-key") != "test-key" {
			t.Errorf("api-key = %q", r.Header.Get("api-key"))
		}
		switch r.URL.Path {
		case "/v1/bibles", "/v1/bibles/B1/books", "/v1/bibles/B1/books/BK1/chapters",
			"/v1/bibles/B1/chapters/CH1/verses":
			_, _ = io.WriteString(w, `{"data":[{"id":"one"},{"id":"two"}]}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"id":"one","content":"text"},"meta":{"fums":"x"}}`)
		}
	})

	ctx := context.Background()
	cases := []struct {
		action string
		input  map[string]any
		field  string
		path   string
	}{
		{"api_bible.list_bibles", map[string]any{"language": "eng", "abbreviation": "KJV", "name": "King"}, "bibles", "/v1/bibles"},
		{"api_bible.list_books", map[string]any{"bibleId": "B1"}, "books", "/v1/bibles/B1/books"},
		{"api_bible.list_chapters", map[string]any{"bibleId": "B1", "bookId": "BK1"}, "chapters", "/v1/bibles/B1/books/BK1/chapters"},
		{"api_bible.list_verses", map[string]any{"bibleId": "B1", "chapterId": "CH1"}, "verses", "/v1/bibles/B1/chapters/CH1/verses"},
	}
	for _, testCase := range cases {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    testCase.action,
			Credentials: apiBibleTestCredentials,
			Input:       testCase.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", testCase.action, err)
		}
		items := out.(map[string]any)[testCase.field].([]any)
		if len(items) != 2 || items[0].(map[string]any)["id"] != "one" {
			t.Fatalf("%s items = %#v", testCase.action, items)
		}
		if _, ok := requests[testCase.path]; !ok {
			t.Fatalf("%s did not request %s", testCase.action, testCase.path)
		}
	}
	if requests["/v1/bibles"]["language"] != "eng" || requests["/v1/bibles"]["abbreviation"] != "KJV" ||
		requests["/v1/bibles"]["name"] != "King" {
		t.Fatalf("list_bibles query = %v", requests["/v1/bibles"])
	}

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "api_bible.get_chapter",
		Credentials: apiBibleTestCredentials,
		Input: map[string]any{
			"bibleId": "B1", "chapterId": "CH1",
			"parallels": "B2", "contentType": "html", "includeNotes": true,
			"includeTitles": false, "includeVerseNumbers": true, "useOrgId": true,
		},
	})
	if err != nil {
		t.Fatalf("get_chapter: %v", err)
	}
	chapter := out.(map[string]any)["chapter"].(map[string]any)
	if chapter["id"] != "one" || out.(map[string]any)["meta"].(map[string]any)["fums"] != "x" {
		t.Fatalf("chapter = %#v", out)
	}
	display := requests["/v1/bibles/B1/chapters/CH1"]
	for key, want := range map[string]string{
		"parallels": "B2", "content-type": "html", "include-notes": "true",
		"include-titles": "false", "include-verse-numbers": "true", "use-org-id": "true",
	} {
		if display[key] != want {
			t.Fatalf("display %s = %q, want %q (%v)", key, display[key], want, display)
		}
	}
	if _, ok := display["include-verse-spans"]; ok {
		t.Fatalf("unexpected include-verse-spans in %v", display)
	}

	for _, action := range []string{"api_bible.get_verse", "api_bible.get_passage"} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID:    action,
			Credentials: apiBibleTestCredentials,
			Input:       map[string]any{"bibleId": "B1", "verseId": "V1", "passageId": "P1"},
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		field := "verse"
		if action == "api_bible.get_passage" {
			field = "passage"
		}
		if out.(map[string]any)[field].(map[string]any)["id"] != "one" {
			t.Fatalf("%s output = %#v", action, out)
		}
	}
}

func TestApiBibleSearchScripture(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := newApiBibleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":{"query":"love","limit":2,"offset":0,"total":5,"passages":[{"id":"P1"}]},"meta":{"fums":"y"}}`)
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_bible.search_scripture",
		Credentials: apiBibleTestCredentials,
		Input:       map[string]any{"bibleId": "B1", "query": "love", "limit": float64(2), "offset": float64(0)},
	})
	if err != nil {
		t.Fatalf("search_scripture: %v", err)
	}
	result := out.(map[string]any)
	if result["query"] != "love" || result["limit"] != float64(2) || result["total"] != float64(5) ||
		result["resultType"] != "passages" {
		t.Fatalf("result = %#v", result)
	}
	if passages := result["passages"].([]any); len(passages) != 1 {
		t.Fatalf("passages = %#v", passages)
	}
	if verses := result["verses"].([]any); len(verses) != 0 {
		t.Fatalf("verses = %#v", verses)
	}
	if result["meta"].(map[string]any)["fums"] != "y" {
		t.Fatalf("meta = %#v", result["meta"])
	}
	if query.Get("query") != "love" || query.Get("limit") != "2" || query.Get("offset") != "0" {
		t.Fatalf("query = %v", query)
	}
}

func TestApiBibleInputErrors(t *testing.T) {
	t.Parallel()

	executor := newApiBibleTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})
	for name, request := range map[string]contract.ExecuteRequest{
		"missing bibleId": {ActionID: "api_bible.list_books"},
		"missing bookId":  {ActionID: "api_bible.list_chapters", Input: map[string]any{"bibleId": "B1"}},
		"missing query":   {ActionID: "api_bible.search_scripture", Input: map[string]any{"bibleId": "B1"}},
		"bad limit":       {ActionID: "api_bible.search_scripture", Input: map[string]any{"bibleId": "B1", "query": "x", "limit": "two"}},
	} {
		request.Credentials = apiBibleTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

func TestApiBibleUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := ""
	executor := newApiBibleTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	run := func() error {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_bible.list_bibles",
			Credentials: apiBibleTestCredentials,
		})
		return err
	}

	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	providertest.AssertRuntimeCode(t, run(), "rate_limited")

	status, body = http.StatusUnauthorized, `{"message":"bad key"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusBadRequest, `{"message":"bad request"}`
	providertest.AssertRuntimeCode(t, run(), "invalid_input")

	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `{"data":{}}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `not json`
	providertest.AssertRuntimeCode(t, run(), "provider_error")
}

func TestApiBibleCredentialAndActionErrors(t *testing.T) {
	t.Parallel()

	executor := newApiBibleTestExecutor(t, func(http.ResponseWriter, *http.Request) {})
	for name, credentials := range map[string]string{
		"missing":   "",
		"bad json":  "not-json",
		"blank key": `{"apiKey":"  "}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_bible.list_bibles",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_bible.unknown",
		Credentials: apiBibleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
