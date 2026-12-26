package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const scopusBaseURL = "https://api.elsevier.com/content"

type scopusCredential struct {
	APIKey   string         `json:"apiKey"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

type scopusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScopusExecutor() *scopusExecutor {
	return &scopusExecutor{client: http.DefaultClient, baseURL: scopusBaseURL}
}

type scopusRoute struct {
	path      string
	queryKeys map[string]string
	envelopes []string
	kind      string
}

var scopusRoutes = map[string]scopusRoute{
	"scopus.search_documents": {
		path: "/search/scopus", envelopes: []string{"search-results"}, kind: "search",
		queryKeys: map[string]string{
			"query": "query", "view": "view", "fields": "field", "start": "start", "count": "count",
			"sort": "sort", "dateRange": "date", "subjectArea": "subj", "content": "content", "facets": "facets",
		},
	},
	"scopus.get_abstract": {
		path: "/abstract/", envelopes: []string{"abstracts-retrieval-response"}, kind: "record",
		queryKeys: map[string]string{"view": "view", "fields": "field", "referenceStart": "startref", "referenceCount": "refcount"},
	},
	"scopus.search_authors": {
		path: "/search/author", envelopes: []string{"search-results"}, kind: "search",
		queryKeys: map[string]string{
			"query": "query", "fields": "field", "start": "start", "count": "count",
			"sort": "sort", "facets": "facets", "resolveAliases": "alias",
		},
	},
	"scopus.get_author": {
		path: "/author/", envelopes: []string{"author-retrieval-response", "orcid-message"}, kind: "profiles",
		queryKeys: map[string]string{
			"view": "view", "fields": "field", "resolveAliases": "alias",
			"referenceStart": "startref", "referenceCount": "refcount",
		},
	},
	"scopus.search_affiliations": {
		path: "/search/affiliation", envelopes: []string{"search-results"}, kind: "search",
		queryKeys: map[string]string{"query": "query", "fields": "field", "start": "start", "count": "count", "sort": "sort", "facets": "facets"},
	},
	"scopus.get_affiliation": {
		path: "/affiliation/", envelopes: []string{"affiliation-retrieval-response"}, kind: "profiles",
		queryKeys: map[string]string{"view": "view", "fields": "field", "referenceStart": "startref", "referenceCount": "refcount"},
	},
	"scopus.search_sources": {
		path: "/serial/title", envelopes: []string{"serial-metadata-response", "search-results"}, kind: "search",
		queryKeys: map[string]string{
			"title": "title", "issn": "issn", "publisher": "pub", "subjectArea": "subj",
			"subjectCode": "subjCode", "contentType": "content", "openAccess": "oa", "dateRange": "date",
			"view": "view", "fields": "field", "start": "start", "count": "count",
		},
	},
}

func (e *scopusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := scopusRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential scopusCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Scopus Connection credential must be JSON with an apiKey.")
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Scopus")
	if err != nil {
		return nil, err
	}
	institutionToken := providers.ProviderStringOrEmpty(credential.Values["institutionToken"])
	if institutionToken == "" {
		institutionToken = providers.ProviderStringOrEmpty(credential.Metadata["institutionToken"])
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if strings.HasSuffix(path, "/") && req.ActionID != "scopus.search_sources" {
		identifierType, err := providers.ProviderInputString(input, "identifierType")
		if err != nil {
			return nil, err
		}
		identifier, err := providers.ProviderInputString(input, "identifier")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(identifierType) + "/" + providers.JSEncode(identifier)
	}
	if req.ActionID == "scopus.search_documents" {
		if providers.ProviderOptionalString(input, "view") == "COMPLETE" {
			if count, ok, err := providers.ProviderOptionalNumber(input, "count"); err != nil {
				return nil, err
			} else if ok && count > 25 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "count must be at most 25 when view is COMPLETE.")
			}
		}
	}
	query := url.Values{}
	for inputKey, queryKey := range route.queryKeys {
		if value, ok := input[inputKey]; ok && value != nil {
			query.Set(queryKey, strings.TrimSpace(providers.ProviderStringValue(value)))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"x-els-apikey": apiKey, "accept": "application/json"}
	if institutionToken != "" {
		headers["x-els-insttoken"] = institutionToken
	}
	var responseHeaders http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: headers, ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, institutionToken)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(scopusUpstreamError(raw, status, apiKey), apiKey, institutionToken)
	}
	payload, err := providers.ProviderJSONObject(raw, "Scopus")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, institutionToken)
	}
	quota := scopusQuota(responseHeaders)
	switch route.kind {
	case "search":
		envelope := scopusNestedRecord(payload, route.envelopes)
		if envelope == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Scopus response is missing the expected %s envelope.", strings.Join(route.envelopes, " or "))
		}
		return map[string]any{
			"totalResults": scopusNullableInt(envelope["opensearch:totalResults"]),
			"startIndex":   scopusNullableInt(envelope["opensearch:startIndex"]),
			"itemsPerPage": scopusNullableInt(envelope["opensearch:itemsPerPage"]),
			"entries":      scopusRecordArray(envelope["entry"]),
			"facets":       scopusRecordArray(envelope["facet"]),
			"links":        scopusRecordArray(envelope["link"]),
			"quota":        quota,
			"raw":          payload,
		}, nil
	case "record":
		record := scopusNestedRecord(payload, route.envelopes)
		if record == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Scopus response is missing the expected %s envelope.", strings.Join(route.envelopes, " or "))
		}
		return map[string]any{"record": record, "quota": quota, "raw": payload}, nil
	default:
		profiles := scopusNestedRecords(payload, route.envelopes)
		if profiles == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Scopus response is missing the expected %s envelope.", strings.Join(route.envelopes, " or "))
		}
		return map[string]any{"profiles": profiles, "quota": quota, "raw": payload}, nil
	}
}

func scopusNestedRecord(payload map[string]any, keys []string) map[string]any {
	for _, key := range keys {
		if record, ok := payload[key].(map[string]any); ok {
			return record
		}
	}
	return nil
}

func scopusNestedRecords(payload map[string]any, keys []string) []any {
	for _, key := range keys {
		value, ok := payload[key]
		if !ok {
			continue
		}
		if records := scopusRecordArray(value); len(records) > 0 {
			return records
		}
		if _, isArray := value.([]any); isArray {
			return []any{}
		}
		if record, ok := value.(map[string]any); ok {
			return []any{record}
		}
	}
	return nil
}

func scopusRecordArray(value any) []any {
	var items []any
	switch typed := value.(type) {
	case []any:
		items = typed
	case map[string]any:
		items = []any{typed}
	default:
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func scopusNullableInt(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed >= 0 && typed == float64(int(typed)) {
			return int(typed)
		}
	case int:
		if typed >= 0 {
			return typed
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil && parsed >= 0 {
			return parsed
		}
	}
	return nil
}

func scopusQuota(header http.Header) map[string]any {
	var limit, remaining, resetAt any
	if n := scopusNullableInt(header.Get("x-ratelimit-limit")); n != nil {
		limit = n
	}
	if n := scopusNullableInt(header.Get("x-ratelimit-remaining")); n != nil {
		remaining = n
	}
	if n, ok := scopusNullableInt(header.Get("x-ratelimit-reset")).(int); ok {
		resetAt = time.Unix(int64(n), 0).UTC().Format(time.RFC3339)
	}
	return map[string]any{"limit": limit, "remaining": remaining, "resetAt": resetAt}
}

func scopusUpstreamError(raw []byte, status int, secret string) error {
	message := scopusExtractMessage(raw)
	if message == "" {
		message = "Scopus request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func scopusExtractMessage(raw []byte) string {
	var payload any
	if json.Unmarshal(raw, &payload) != nil {
		text := strings.TrimSpace(string(raw))
		if strings.HasPrefix(text, "<") {
			for _, tag := range []string{"statusText", "error-message", "message"} {
				open, close := "<"+tag+">", "</"+tag+">"
				start := strings.Index(text, open)
				if start < 0 {
					continue
				}
				end := strings.Index(text[start+len(open):], close)
				if end >= 0 {
					return text[start+len(open) : start+len(open)+end]
				}
			}
			return ""
		}
		return text
	}
	return scopusFindMessage(payload)
}

func scopusFindMessage(value any) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "statusText", "error-message", "error", "detail"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}
	for _, nested := range object {
		if text := scopusFindMessage(nested); text != "" {
			return text
		}
	}
	return ""
}
