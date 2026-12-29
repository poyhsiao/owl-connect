package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const humorAPIBaseURL = "https://api.humorapi.com"

var humorAPIPaths = map[string]string{
	"humor_api.search_jokes": "/jokes/search",
	"humor_api.random_joke":  "/jokes/random",
	"humor_api.search_memes": "/memes/search",
	"humor_api.random_meme":  "/memes/random",
	"humor_api.search_gifs":  "/gif/search",
}

// humorAPIExecutor implements Humor API joke, meme and GIF actions.
type humorAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHumorAPIExecutor() *humorAPIExecutor {
	return &humorAPIExecutor{client: http.DefaultClient, baseURL: humorAPIBaseURL}
}

func (e *humorAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := humorAPIPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Humor API", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	query, err := humorAPIQuery(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := humorAPIPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, humorAPIMessage(payload)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Humor API response must be an object.")
	}
	return record, nil
}

func humorAPIQuery(action string, input map[string]any) (url.Values, error) {
	query := url.Values{}
	if action == "humor_api.search_gifs" {
		search, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		query.Set("query", search)
	}
	for _, name := range []string{
		"query", "keywords", "keywords-in-image", "include-tags", "exclude-tags", "media-type",
	} {
		if text := providers.ProviderOptionalString(input, name); text != "" {
			query.Set(name, text)
		}
	}
	for _, name := range []string{"min-rating", "max-length", "max-age-days", "number", "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		switch name {
		case "min-rating":
			if value < 0 || value > 10 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "min-rating must be from 0 to 10.")
			}
		case "number":
			if value < 0 || value > 10 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "number must be from 0 to 10.")
			}
		case "offset":
			if value < 0 || value > 1000 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be from 0 to 1000.")
			}
		default:
			if value < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be at least 0.", name)
			}
		}
		query.Set(name, strconv.Itoa(value))
	}
	return query, nil
}

func humorAPIPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func humorAPIMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
