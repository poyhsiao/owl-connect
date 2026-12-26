package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	semanticScholarGraphURL           = "https://api.semanticscholar.org/graph/v1"
	semanticScholarRecommendationsURL = "https://api.semanticscholar.org/recommendations/v1"
)

type semanticScholarExecutor struct {
	client             *http.Client
	graphBaseURL       string
	recommendationsURL string
}

func NewSemanticScholarExecutor() *semanticScholarExecutor {
	return &semanticScholarExecutor{
		client:             http.DefaultClient,
		graphBaseURL:       semanticScholarGraphURL,
		recommendationsURL: semanticScholarRecommendationsURL,
	}
}

func (e *semanticScholarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "semantic_scholar.")
	spec, ok := semanticScholarRoutes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Semantic Scholar", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := spec.path
	if spec.pathID != "" {
		id, err := providers.ProviderInputString(input, spec.pathID)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{id}", providers.JSEncode(id))
	}
	query := url.Values{}
	for _, key := range spec.query {
		semanticScholarSetQuery(query, key, input[key])
	}
	var body any
	if spec.bodyIDs != "" {
		ids, err := semanticScholarStringList(input, spec.bodyIDs)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"ids": ids}
	}
	if action == "recommend_papers" {
		positive, err := semanticScholarStringList(input, "positivePaperIds")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"positivePaperIds": positive}
		if input["negativePaperIds"] != nil {
			negative, err := semanticScholarStringList(input, "negativePaperIds")
			if err != nil {
				return nil, err
			}
			payload["negativePaperIds"] = negative
		}
		body = payload
	}
	base := e.graphBaseURL
	if spec.family == "recommendations" {
		base = e.recommendationsURL
	}
	target := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"x-api-key": secret, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  spec.method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "Semantic Scholar request failed."
		}
		return nil, providers.ProviderRedactError(semanticScholarStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Semantic Scholar returned invalid JSON."), secret)
	}
	return semanticScholarTransform(action, payload), nil
}

type semanticScholarRoute struct {
	family  string
	method  string
	path    string
	pathID  string
	query   []string
	bodyIDs string
}

var semanticScholarSearchParams = []string{
	"query", "fields", "limit", "year", "venue", "fieldsOfStudy",
	"publicationTypes", "publicationDateOrYear", "minCitationCount", "openAccessPdf",
}

var semanticScholarRoutes = map[string]semanticScholarRoute{
	"get_paper":            {method: http.MethodGet, path: "/paper/{id}", pathID: "paperId", query: []string{"fields"}},
	"get_papers":           {method: http.MethodPost, path: "/paper/batch", query: []string{"fields"}, bodyIDs: "paperIds"},
	"search_papers":        {method: http.MethodGet, path: "/paper/search", query: append(append([]string{}, semanticScholarSearchParams...), "offset")},
	"bulk_search_papers":   {method: http.MethodGet, path: "/paper/search/bulk", query: append(append([]string{}, semanticScholarSearchParams...), "token")},
	"match_paper_title":    {method: http.MethodGet, path: "/paper/search/match", query: []string{"query", "fields"}},
	"autocomplete_papers":  {method: http.MethodGet, path: "/paper/autocomplete", query: []string{"query", "limit"}},
	"get_paper_authors":    {method: http.MethodGet, path: "/paper/{id}/authors", pathID: "paperId", query: []string{"fields", "limit", "offset"}},
	"get_paper_citations":  {method: http.MethodGet, path: "/paper/{id}/citations", pathID: "paperId", query: []string{"fields", "limit", "offset"}},
	"get_paper_references": {method: http.MethodGet, path: "/paper/{id}/references", pathID: "paperId", query: []string{"fields", "limit", "offset"}},
	"search_authors":       {method: http.MethodGet, path: "/author/search", query: []string{"query", "fields", "limit", "offset"}},
	"get_author":           {method: http.MethodGet, path: "/author/{id}", pathID: "authorId", query: []string{"fields"}},
	"get_authors":          {method: http.MethodPost, path: "/author/batch", query: []string{"fields"}, bodyIDs: "authorIds"},
	"get_author_papers":    {method: http.MethodGet, path: "/author/{id}/papers", pathID: "authorId", query: []string{"fields", "limit", "offset"}},
	"search_snippets":      {method: http.MethodGet, path: "/snippet/search", query: []string{"query", "limit"}},
	"recommend_for_paper":  {family: "recommendations", method: http.MethodGet, path: "/papers/forpaper/{id}", pathID: "paperId", query: []string{"fields", "limit"}},
	"recommend_papers":     {family: "recommendations", method: http.MethodPost, path: "/papers/", query: []string{"fields", "limit"}},
}

func semanticScholarSetQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	if flag, ok := value.(bool); ok {
		if key == "openAccessPdf" {
			if flag {
				query.Set(key, "")
			}
			return
		}
		query.Set(key, providers.ProviderStringValue(flag))
		return
	}
	query.Set(key, providers.ProviderStringValue(value))
}

func semanticScholarStringList(input map[string]any, key string) ([]string, error) {
	items, ok := input[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", key)
	}
	out := make([]string, 0, len(items))
	for i, item := range items {
		text := strings.TrimSpace(providers.ProviderStringValue(item))
		if text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] is required.", key, i)
		}
		out = append(out, text)
	}
	return out, nil
}

func semanticScholarTransform(action string, payload any) any {
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	switch action {
	case "get_paper":
		return map[string]any{"paper": payload}
	case "get_papers":
		papers, _ := payload.([]any)
		if papers == nil {
			papers = []any{}
		}
		return map[string]any{"papers": papers}
	case "get_authors":
		authors, _ := payload.([]any)
		if authors == nil {
			authors = []any{}
		}
		return map[string]any{"authors": authors}
	case "get_author":
		return map[string]any{"author": payload}
	case "match_paper_title":
		return map[string]any{"paper": record, "raw": record}
	case "autocomplete_papers":
		completions, _ := record["matches"].([]any)
		if completions == nil {
			completions, _ = record["data"].([]any)
		}
		if completions == nil {
			completions = []any{}
		}
		return map[string]any{"completions": completions, "raw": record}
	case "search_snippets":
		snippets, _ := record["data"].([]any)
		if snippets == nil {
			snippets = []any{}
		}
		return map[string]any{
			"total":    semanticScholarNullableInt(record["total"]),
			"offset":   semanticScholarNullableInt(record["offset"]),
			"next":     semanticScholarNullableInt(record["next"]),
			"snippets": snippets,
			"raw":      record,
		}
	case "get_paper_authors", "search_authors":
		authors, _ := record["data"].([]any)
		if authors == nil {
			authors = []any{}
		}
		return map[string]any{
			"total":   semanticScholarNullableInt(record["total"]),
			"offset":  semanticScholarNullableInt(record["offset"]),
			"next":    semanticScholarNullableInt(record["next"]),
			"authors": authors,
			"raw":     record,
		}
	case "get_paper_citations", "get_paper_references":
		data, _ := record["data"].([]any)
		if data == nil {
			data = []any{}
		}
		return map[string]any{
			"total":  semanticScholarNullableInt(record["total"]),
			"offset": semanticScholarNullableInt(record["offset"]),
			"next":   semanticScholarNullableInt(record["next"]),
			"data":   data,
			"raw":    record,
		}
	default:
		papers, _ := record["data"].([]any)
		if papers == nil {
			papers, _ = record["recommendedPapers"].([]any)
		}
		if papers == nil {
			papers = []any{}
		}
		return map[string]any{
			"total":  semanticScholarNullableInt(record["total"]),
			"offset": semanticScholarNullableInt(record["offset"]),
			"next":   semanticScholarNullableInt(record["next"]),
			"token":  providers.ProviderNullableString(record["token"]),
			"papers": papers,
			"raw":    record,
		}
	}
}

func semanticScholarNullableInt(value any) any {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return nil
}

func semanticScholarStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
