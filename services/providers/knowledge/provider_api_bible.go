package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const apiBibleBaseURL = "https://api.scripture.api.bible"

// apiBibleExecutor implements the API.Bible scripture actions.
type apiBibleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApiBibleExecutor() *apiBibleExecutor {
	return &apiBibleExecutor{client: http.DefaultClient, baseURL: apiBibleBaseURL}
}

func (e *apiBibleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "api_bible.list_bibles":
		query := url.Values{}
		apiBibleSetString(query, "language", req.Input["language"])
		apiBibleSetString(query, "abbreviation", req.Input["abbreviation"])
		apiBibleSetString(query, "name", req.Input["name"])
		payload, err := e.request(ctx, req.Credentials, "/v1/bibles", query)
		if err != nil {
			return nil, err
		}
		bibles, err := apiBibleDataArray(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"bibles": bibles}, nil
	case "api_bible.list_books":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, req.Credentials, "/v1/bibles/"+url.PathEscape(bibleID)+"/books", nil)
		if err != nil {
			return nil, err
		}
		books, err := apiBibleDataArray(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"books": books}, nil
	case "api_bible.list_chapters":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		bookID, err := providers.ProviderInputString(req.Input, "bookId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/v1/bibles/"+url.PathEscape(bibleID)+"/books/"+url.PathEscape(bookID)+"/chapters",
			nil,
		)
		if err != nil {
			return nil, err
		}
		chapters, err := apiBibleDataArray(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"chapters": chapters}, nil
	case "api_bible.get_chapter":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		chapterID, err := providers.ProviderInputString(req.Input, "chapterId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/v1/bibles/"+url.PathEscape(bibleID)+"/chapters/"+url.PathEscape(chapterID),
			apiBibleDisplayQuery(req.Input),
		)
		if err != nil {
			return nil, err
		}
		return apiBibleContentResult(payload, "chapter")
	case "api_bible.list_verses":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		chapterID, err := providers.ProviderInputString(req.Input, "chapterId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/v1/bibles/"+url.PathEscape(bibleID)+"/chapters/"+url.PathEscape(chapterID)+"/verses",
			nil,
		)
		if err != nil {
			return nil, err
		}
		verses, err := apiBibleDataArray(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"verses": verses}, nil
	case "api_bible.get_verse":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		verseID, err := providers.ProviderInputString(req.Input, "verseId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/v1/bibles/"+url.PathEscape(bibleID)+"/verses/"+url.PathEscape(verseID),
			apiBibleDisplayQuery(req.Input),
		)
		if err != nil {
			return nil, err
		}
		return apiBibleContentResult(payload, "verse")
	case "api_bible.get_passage":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		passageID, err := providers.ProviderInputString(req.Input, "passageId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/v1/bibles/"+url.PathEscape(bibleID)+"/passages/"+url.PathEscape(passageID),
			apiBibleDisplayQuery(req.Input),
		)
		if err != nil {
			return nil, err
		}
		return apiBibleContentResult(payload, "passage")
	case "api_bible.search_scripture":
		bibleID, err := providers.ProviderInputString(req.Input, "bibleId")
		if err != nil {
			return nil, err
		}
		searchQuery, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		query := url.Values{"query": {searchQuery}}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
		payload, err := e.request(
			ctx,
			req.Credentials,
			"/v1/bibles/"+url.PathEscape(bibleID)+"/search",
			query,
		)
		if err != nil {
			return nil, err
		}
		return apiBibleSearchResult(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *apiBibleExecutor) request(
	ctx context.Context,
	credentials, path string,
	query url.Values,
) (map[string]any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(credentials, "API.Bible", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		// Transport errors quote the request URL; the key itself is in a header.
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	payload := apiBiblePayload(raw, status)
	if status < 200 || status >= 300 {
		return nil, apiBibleStatusError(status, payload)
	}

	return payload, nil
}

// apiBiblePayload mirrors the reference reader: a non-object JSON body becomes
// a message object so the action-level readers report a provider error.
func apiBiblePayload(raw []byte, status int) map[string]any {
	fallback := map[string]any{"message": "API.Bible request failed with status " + strconv.Itoa(status)}
	if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
		var value any
		if err := json.Unmarshal(raw, &value); err == nil {
			if record, ok := value.(map[string]any); ok {
				return record
			}
		} else {
			fallback = map[string]any{"message": trimmed}
		}
	}

	return fallback
}

func apiBibleStatusError(status int, payload map[string]any) error {
	message := ""
	if text, ok := payload["message"].(string); ok {
		message = text
	} else if text, ok := payload["error"].(string); ok {
		message = text
	}
	if message == "" {
		message = "API.Bible request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func apiBibleDisplayQuery(input map[string]any) url.Values {
	query := url.Values{}
	apiBibleSetString(query, "parallels", input["parallels"])
	apiBibleSetString(query, "content-type", input["contentType"])
	for name, key := range map[string]string{
		"includeNotes":          "include-notes",
		"includeTitles":         "include-titles",
		"includeVerseSpans":     "include-verse-spans",
		"includeVerseNumbers":   "include-verse-numbers",
		"includeChapterNumbers": "include-chapter-numbers",
		"useOrgId":              "use-org-id",
	} {
		if flag, ok := input[name].(bool); ok {
			query.Set(key, strconv.FormatBool(flag))
		}
	}

	return query
}

func apiBibleSetString(query url.Values, key string, value any) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		query.Set(key, text)
	}
}

func apiBibleContentResult(payload map[string]any, field string) (any, error) {
	data, err := apiBibleDataObject(payload)
	if err != nil {
		return nil, err
	}
	result := map[string]any{field: data}
	if meta, ok := payload["meta"].(map[string]any); ok {
		result["meta"] = meta
	}

	return result, nil
}

func apiBibleSearchResult(payload map[string]any) (any, error) {
	data, err := apiBibleDataObject(payload)
	if err != nil {
		return nil, err
	}
	query, err := apiBibleRequiredString(data["query"], "query")
	if err != nil {
		return nil, err
	}
	limit, err := apiBibleRequiredInteger(data["limit"], "limit")
	if err != nil {
		return nil, err
	}
	offset, err := apiBibleRequiredInteger(data["offset"], "offset")
	if err != nil {
		return nil, err
	}
	total, err := apiBibleRequiredInteger(data["total"], "total")
	if err != nil {
		return nil, err
	}
	rawVerses, hasVerses := data["verses"]
	rawPassages, hasPassages := data["passages"]
	verses, err := apiBibleOptionalArray(rawVerses, "verses", hasVerses)
	if err != nil {
		return nil, err
	}
	passages, err := apiBibleOptionalArray(rawPassages, "passages", hasPassages)
	if err != nil {
		return nil, err
	}
	resultType := "verses"
	if hasPassages {
		resultType = "passages"
	}
	result := map[string]any{
		"query":      query,
		"limit":      limit,
		"offset":     offset,
		"total":      total,
		"resultType": resultType,
		"verses":     verses,
		"passages":   passages,
	}
	if meta, ok := payload["meta"].(map[string]any); ok {
		result["meta"] = meta
	}

	return result, nil
}

func apiBibleDataArray(payload map[string]any) ([]any, error) {
	items, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "api_bible response field data must be an array.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "api_bible response data item must be an object.")
		}
		out = append(out, record)
	}

	return out, nil
}

func apiBibleDataObject(payload map[string]any) (map[string]any, error) {
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "api_bible response field data must be an object.")
	}

	return data, nil
}

func apiBibleOptionalArray(value any, fieldName string, present bool) ([]any, error) {
	if !present {
		return []any{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "api_bible response field %s must be an array.", fieldName)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "api_bible response field %s item must be an object.", fieldName)
		}
		out = append(out, record)
	}

	return out, nil
}

func apiBibleRequiredString(value any, fieldName string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "api_bible response field %s must be a string.", fieldName)
	}

	return text, nil
}

func apiBibleRequiredInteger(value any, fieldName string) (any, error) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "api_bible response field %s must be an integer.", fieldName)
	}

	return number, nil
}

// apiBibleProxy forwards caller requests to API.Bible with the connection's key.
type apiBibleProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewApiBibleProxy() *apiBibleProxy {
	return &apiBibleProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "api-key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *apiBibleProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "API.Bible")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": apiBibleBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The API.Bible Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
