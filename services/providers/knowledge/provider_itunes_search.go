package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var itunesLookupIdentifierFields = []string{
	"id", "bundleId", "amgArtistId", "amgAlbumId", "amgVideoId", "upc", "isbn",
}

// iTunesSearchExecutor implements the iTunes Search API actions.
type iTunesSearchExecutor struct {
	client  *http.Client
	baseURL string
}

func NewITunesSearchExecutor() *iTunesSearchExecutor {
	return &iTunesSearchExecutor{client: http.DefaultClient, baseURL: "https://itunes.apple.com"}
}

func (e *iTunesSearchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "itunes_search.search_store":
		return e.search(ctx, req.Input)
	case "itunes_search.lookup_store":
		return e.lookup(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *iTunesSearchExecutor) search(ctx context.Context, input map[string]any) (any, error) {
	term, err := providers.ProviderInputString(input, "term")
	if err != nil {
		return nil, err
	}

	query := url.Values{"term": {term}}
	for _, name := range []string{"country", "media", "entity", "attribute", "lang"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(value))
	}
	if value, ok := input["explicit"].(bool); ok {
		if value {
			query.Set("explicit", "Yes")
		} else {
			query.Set("explicit", "No")
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "version"); err != nil {
		return nil, err
	} else if ok {
		query.Set("version", strconv.Itoa(value))
	}

	return e.request(ctx, "/search", query)
}

func (e *iTunesSearchExecutor) lookup(ctx context.Context, input map[string]any) (any, error) {
	field := ""
	values := []string{}
	for _, name := range itunesLookupIdentifierFields {
		list, present, err := providerStringList(input[name], name)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		if field != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one lookup identifier field is required")
		}
		field, values = name, list
	}
	if field == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one lookup identifier field is required")
	}
	for _, value := range values {
		if strings.Contains(value, ",") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s entries must not contain a comma", field)
		}
	}

	query := url.Values{field: {strings.Join(values, ",")}}
	for _, name := range []string{"entity", "sort", "country", "lang"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(value))
	}

	return e.request(ctx, "/lookup", query)
}

func (e *iTunesSearchExecutor) request(ctx context.Context, path string, query url.Values) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, err
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "iTunes Search API response is not JSON.")
	}
	record, _ := payload.(map[string]any)

	if message, _ := record["errorMessage"].(string); message != "" {
		return nil, providers.ProviderStatusError(http.StatusBadRequest, "iTunes Search API rejected the request: "+message)
	}
	// Apple reports throttling as both 403 and 429; upstream maps either to 429.
	if status == http.StatusForbidden || status == http.StatusTooManyRequests {
		return nil, providers.ProviderStatusError(http.StatusTooManyRequests, fmt.Sprintf("iTunes Search API is throttling this client (HTTP %d).", status))
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, fmt.Sprintf("iTunes Search API request failed with HTTP %d", status))
	}

	results, ok := record["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "iTunes Search API response is missing a results array.")
	}
	count := len(results)
	if number, ok := record["resultCount"].(float64); ok && number == math.Trunc(number) {
		count = int(number)
	}

	return map[string]any{"resultCount": count, "returnedCount": len(results), "results": results}, nil
}

// providerStringList reads a lookup identifier that may be a string or a list.
func providerStringList(value any, field string) ([]string, bool, error) {
	switch typed := value.(type) {
	case nil:
		return nil, false, nil
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
		}

		return []string{typed}, true, nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s entries must be non-empty strings.", field)
			}
			out = append(out, text)
		}
		if len(out) == 0 {
			return nil, false, nil
		}

		return out, true, nil
	default:
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a string or an array of strings.", field)
	}
}
