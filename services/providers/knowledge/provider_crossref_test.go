package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/services/contract"
	"app/services/providers/providertest"
)

type crossrefRequest struct {
	path   string
	query  url.Values
	accept string
	apiKey string
}

func TestCrossrefExecutorActions(t *testing.T) {
	t.Parallel()
	requests := []crossrefRequest{}
	failStatus := 0
	failBody := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, crossrefRequest{
			path:   r.URL.Path,
			query:  r.URL.Query(),
			accept: r.Header.Get("accept"),
			apiKey: r.Header.Get("Crossref-Plus-API-Token"),
		})
		if failStatus != 0 {
			w.WriteHeader(failStatus)
			_, _ = io.WriteString(w, failBody)
			return
		}

		switch r.URL.Path {
		case "/works/10.1000/abc":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"DOI":"10.1000/ABC","title":["A title"],"subtitle":["A subtitle"],"type":"journal-article","publisher":"ACME","container-title":["Journal"],"published":{"date-parts":[[2024,2,3]]},"URL":"https://example.org","abstract":"An abstract","author":[{"given":"Ada","family":"Lovelace","ORCID":"https://orcid.org/0000","sequence":"first"},{"name":"ACME"}],"references-count":4,"reference-count":9,"is-referenced-by-count":7,"score":1.5}}`,
			)
		case "/works/10.1000/abc/agency":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"agency":{"id":"crossref","label":"Crossref"}}}`,
			)
		case "/works/10.1000/abc/transform":
			w.Header().Set("Content-Type", "text/x-bibliography; charset=utf-8")
			_, _ = io.WriteString(w, `@article{key, title={A title}}`)
		case "/works":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"total-results":2,"items":[{"DOI":"10.1/one","title":["One"]},{"DOI":"10.1/two","title":["Two"]}],"next-cursor":"upstream-next","facets":{"type-name":{"journal-article":2}}}}`,
			)
		case "/journals/1234-5678/works":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"total-results":1,"items":[{"DOI":"10.1/scoped"}]}}`,
			)
		case "/members/1":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"id":1,"primary-name":"Member One","counts":{"total-dois":12}}}`,
			)
		case "/journals":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"total-results":1,"items":[{"id":"1234-5678","title":"Journal One"}]}}`,
			)
		case "/styles":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"total-results":2,"items":["apa","ieee"]}}`,
			)
		case "/locales":
			_, _ = io.WriteString(
				w,
				`{"status":"ok","message":{"total-results":1,"items":["en-US"]}}`,
			)
		default:
			http.NotFound(w, r)
		}
	})

	executor := NewCrossrefExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	execute := func(action string, input map[string]any) any {
		t.Helper()
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	workOut := execute("crossref.get_work", map[string]any{"doi": "https://doi.org/10.1000%2Fabc", "mailto": " dev@example.com "}).(map[string]any)
	if requests[len(requests)-1].path != "/works/10.1000/abc" {
		t.Fatalf("get_work path = %s", requests[len(requests)-1].path)
	}
	if requests[len(requests)-1].query.Get("mailto") != "dev@example.com" {
		t.Fatalf("get_work mailto = %q", requests[len(requests)-1].query.Get("mailto"))
	}
	work := workOut["work"].(map[string]any)
	if work["doi"] != "10.1000/ABC" || work["title"] != "A title" ||
		work["publishedAt"] != "2024-02-03" ||
		work["referenceCount"] != 4 ||
		work["citedByCount"] != 7 ||
		work["score"] != 1.5 {
		t.Fatalf("work = %#v", work)
	}
	if authors := work["authors"].([]any); len(authors) != 2 {
		t.Fatalf("authors = %#v", authors)
	}

	agencyOut := execute("crossref.get_work_agency", map[string]any{"doi": "doi:10.1000/abc"}).(map[string]any)
	agency := agencyOut["agency"].(map[string]any)
	if agencyOut["doi"] != "10.1000/abc" || agency["id"] != "crossref" ||
		agency["label"] != "Crossref" {
		t.Fatalf("agency = %#v", agencyOut)
	}

	listOut := execute("crossref.list_works", map[string]any{"query": "go", "queryTitle": "titles", "rows": float64(5), "offset": float64(2), "mailto": "dev@example.com"}).(map[string]any)
	listQuery := requests[len(requests)-1].query
	if listQuery.Get("query") != "go" || listQuery.Get("query.title") != "titles" ||
		listQuery.Get("rows") != "5" ||
		listQuery.Get("offset") != "2" {
		t.Fatalf("list_works query = %v", listQuery)
	}
	meta := listOut["meta"].(map[string]any)
	if meta["nextCursor"] != nil || meta["returnedCount"] != 2 || meta["totalResults"] != 2 {
		t.Fatalf("list meta = %#v", meta)
	}
	if facets := listOut["facets"].(map[string]any); facets["type-name"] == nil {
		t.Fatalf("facets = %#v", facets)
	}

	execute("crossref.match_reference", map[string]any{"reference": "Lovelace 2024"})
	matchQuery := requests[len(requests)-1].query
	if matchQuery.Get("query.bibliographic") != "Lovelace 2024" ||
		matchQuery.Get("sort") != "score" ||
		matchQuery.Get("order") != "desc" ||
		matchQuery.Get("rows") != "5" {
		t.Fatalf("match_reference query = %v", matchQuery)
	}

	execute(
		"crossref.list_scoped_works",
		map[string]any{"scope": "journal", "id": "1234-5678", "query": "scoped"},
	)
	if requests[len(requests)-1].path != "/journals/1234-5678/works" ||
		requests[len(requests)-1].query.Get("query") != "scoped" {
		t.Fatalf("list_scoped_works request = %#v", requests[len(requests)-1])
	}

	resourceOut := execute("crossref.get_resource", map[string]any{"resourceType": "member", "id": "1"}).(map[string]any)
	resource := resourceOut["resource"].(map[string]any)
	if resource["id"] != "1" || resource["displayName"] != "Member One" ||
		resource["workCount"] != 12 {
		t.Fatalf("resource = %#v", resource)
	}

	resourcesOut := execute("crossref.list_resources", map[string]any{"collection": "journals", "query": "journal"}).(map[string]any)
	if list := resourcesOut["resources"].([]any); len(list) != 1 {
		t.Fatalf("resources = %#v", resourcesOut)
	}

	exportOut := execute("crossref.export_work_citation", map[string]any{"doi": "10.1000/abc", "format": "formatted", "style": "apa", "locale": "en-US"}).(map[string]any)
	if exportOut["content"] != "@article{key, title={A title}}" ||
		exportOut["format"] != "formatted" ||
		exportOut["contentType"] != "text/x-bibliography; charset=utf-8" {
		t.Fatalf("export = %#v", exportOut)
	}
	if accept := requests[len(requests)-1].accept; accept != "text/x-bibliography; style=apa; locale=en-US" {
		t.Fatalf("export accept = %q", accept)
	}

	stylesOut := execute("crossref.list_citation_styles", nil).(map[string]any)
	if stylesOut["totalResults"] != 2 || len(stylesOut["items"].([]string)) != 2 {
		t.Fatalf("styles = %#v", stylesOut)
	}
	localesOut := execute("crossref.list_citation_locales", map[string]any{"mailto": "dev@example.com"}).(map[string]any)
	if localesOut["totalResults"] != 1 {
		t.Fatalf("locales = %#v", localesOut)
	}

	// The Metadata Plus key is optional and forwarded as a bearer token.
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "crossref.get_work",
		Input:       map[string]any{"doi": "10.1000/abc"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("get_work with key: %v", err)
	}
	if got := requests[len(requests)-1].apiKey; got != "Bearer secret" {
		t.Fatalf("Crossref-Plus-API-Token = %q", got)
	}

	_, err := executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID:    "crossref.get_work",
			Input:       map[string]any{"doi": "10.1000/abc"},
			Credentials: "not-json",
		},
	)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	for _, input := range []map[string]any{
		{},
		{"doi": "https://doi.org/10.1000/%zz"},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "crossref.get_work", Input: input})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.export_work_citation",
			Input:    map[string]any{"doi": "10.1000/abc", "style": "apa"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.export_work_citation",
			Input:    map[string]any{"doi": "10.1000/abc", "format": "unknown"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.get_resource",
			Input:    map[string]any{"resourceType": "banana", "id": "1"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.list_resources",
			Input:    map[string]any{"collection": "banana"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "crossref.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	// Rate limiting is preserved; other auth and server failures are provider errors.
	for _, failure := range []struct {
		status int
		body   string
		code   string
		http   int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusForbidden, `{"message":"blocked"}`, "provider_error", http.StatusBadGateway},
		{http.StatusUnauthorized, `{"message":"unauthorized"}`, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusNotFound},
	} {
		failStatus, failBody = failure.status, failure.body
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{
				ActionID: "crossref.get_work",
				Input:    map[string]any{"doi": "10.1000/abc"},
			},
		)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != failure.code ||
			runtimeError.Status != failure.http {
			t.Fatalf("status %d error = %#v", failure.status, err)
		}
	}
	failStatus, failBody = http.StatusOK, `{"status":"failed","message":"bad envelope"}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "crossref.get_work", Input: map[string]any{"doi": "10.1000/abc"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	failStatus, failBody = http.StatusOK, `{"status":"ok","message":"not an object"}`
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "crossref.get_work", Input: map[string]any{"doi": "10.1000/abc"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCrossrefCursorEnvelope(t *testing.T) {
	t.Parallel()
	cfg := config.FromEnv(config.NewEnv(map[string]string{
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()

	lastCursor := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastCursor = r.URL.Query().Get("cursor")
		_, _ = io.WriteString(
			w,
			`{"status":"ok","message":{"total-results":5,"items":[{"DOI":"10.1/one"}],"next-cursor":"upstream-next"}}`,
		)
	})

	executor := NewCrossrefExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	input := map[string]any{"query": "go", "rows": float64(5), "cursor": "*"}
	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "crossref.list_works", Input: input})
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if lastCursor != "*" {
		t.Fatalf("first page cursor = %q", lastCursor)
	}
	nextCursor, _ := out.(map[string]any)["meta"].(map[string]any)["nextCursor"].(string)
	if !strings.HasPrefix(nextCursor, crossrefCursorPrefix) {
		t.Fatalf("nextCursor = %q", nextCursor)
	}

	input = map[string]any{"query": "go", "rows": float64(5), "cursor": nextCursor}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "crossref.list_works", Input: input}); err != nil {
		t.Fatalf("second page: %v", err)
	}
	if lastCursor != "upstream-next" {
		t.Fatalf("second page cursor = %q", lastCursor)
	}

	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.list_works",
			Input:    map[string]any{"query": "other", "rows": float64(5), "cursor": nextCursor},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.list_works",
			Input:    map[string]any{"query": "go", "rows": float64(5), "cursor": nextCursor + "x"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.list_works",
			Input:    map[string]any{"query": "go", "cursor": "garbage"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	// list_changed_works defaults to the indexed source, 100 rows and the first cursor page.
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "crossref.list_changed_works",
			Input:    map[string]any{"fromDate": "2024-01-01", "untilDate": "2024-01-02T12"},
		},
	)
	if err != nil {
		t.Fatalf("list_changed_works: %v", err)
	}
	if lastCursor != "*" {
		t.Fatalf("changed works first cursor = %q", lastCursor)
	}
	if cursor, _ := out.(map[string]any)["meta"].(map[string]any)["nextCursor"].(string); !strings.HasPrefix(
		cursor,
		crossrefCursorPrefix,
	) {
		t.Fatalf("changed works nextCursor = %q", cursor)
	}

	for _, input := range []map[string]any{
		{"fromDate": "2024-13", "untilDate": "2024-01-02"},
		{"fromDate": "2024-01-02", "untilDate": "2024-01-01"},
		{"fromDate": "2024-01-01", "untilDate": "2024-01-02", "changeSource": "unknown"},
		{"fromDate": "2024-01-01", "untilDate": "2024-01-02", "workType": "bad,type"},
	} {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: "crossref.list_changed_works", Input: input},
		)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}
