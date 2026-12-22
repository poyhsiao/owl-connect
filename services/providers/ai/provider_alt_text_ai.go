package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const altTextAIBaseURL = "https://alttext.ai/api/v1"

type altTextAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAltTextAIExecutor() *altTextAIExecutor {
	return &altTextAIExecutor{client: http.DefaultClient, baseURL: altTextAIBaseURL}
}

func (e *altTextAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "alt_text_ai.get_account", "alt_text_ai.create_image", "alt_text_ai.list_images", "alt_text_ai.get_image",
		"alt_text_ai.search_images", "alt_text_ai.delete_image", "alt_text_ai.scrape_page":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "AltText.ai", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"X-API-Key": auth.HeaderValue}

	switch req.ActionID {
	case "alt_text_ai.get_account":
		return e.getAccount(ctx, headers, auth.HeaderValue)
	case "alt_text_ai.create_image":
		return e.createImage(ctx, req.Input, headers, auth.HeaderValue)
	case "alt_text_ai.list_images":
		return e.listImages(ctx, req.Input, headers, auth.HeaderValue)
	case "alt_text_ai.get_image":
		return e.getImage(ctx, req.Input, headers, auth.HeaderValue)
	case "alt_text_ai.search_images":
		return e.searchImages(ctx, req.Input, headers, auth.HeaderValue)
	case "alt_text_ai.delete_image":
		return e.deleteImage(ctx, req.Input, headers, auth.HeaderValue)
	default:
		return e.scrapePage(ctx, req.Input, headers, auth.HeaderValue)
	}
}

func (e *altTextAIExecutor) getAccount(ctx context.Context, headers map[string]string, secret string) (any, error) {
	payload, _, err := e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/account",
		Headers: headers,
	})

	return payload, err
}

func (e *altTextAIExecutor) createImage(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	image := map[string]any{}
	for _, name := range []string{"url", "asset_id", "tags", "metadata"} {
		if value, ok := input[name]; ok && value != nil {
			image[name] = value
		}
	}
	body := map[string]any{"image": image}
	for _, name := range []string{
		"ecomm", "lang", "max_chars", "overwrite", "gpt_prompt", "model_name", "timeout_secs",
		"keywords", "negative_keywords", "keyword_source",
	} {
		if value, ok := input[name]; ok && value != nil {
			body[name] = value
		}
	}

	payload, _, err := e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/images",
		Body:    body,
		Headers: headers,
	})

	return payload, err
}

func (e *altTextAIExecutor) listImages(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if value := providers.ProviderOptionalString(input, "url"); value != "" {
		query.Set("url", value)
	}

	return e.imagesPage(ctx, secret, "/images", query, headers)
}

func (e *altTextAIExecutor) searchImages(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	query := url.Values{}
	if value := providers.ProviderOptionalString(input, "query"); value != "" {
		query.Set("q", value)
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}

	return e.imagesPage(ctx, secret, "/images/search", query, headers)
}

func (e *altTextAIExecutor) imagesPage(ctx context.Context, secret, path string, query url.Values, headers map[string]string) (any, error) {
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	payload, header, err := e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	images, err := altTextAIImages(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"images":     images,
		"pagination": altTextAIPagination(header),
	}, nil
}

func (e *altTextAIExecutor) getImage(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	path, err := altTextAIImagePath(input)
	if err != nil {
		return nil, err
	}

	payload, _, err := e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: headers,
	})

	return payload, err
}

func (e *altTextAIExecutor) deleteImage(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	path, err := altTextAIImagePath(input)
	if err != nil {
		return nil, err
	}

	payload, _, err := e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodDelete,
		URL:     e.baseURL + path,
		Headers: headers,
	})

	return payload, err
}

func (e *altTextAIExecutor) scrapePage(ctx context.Context, input map[string]any, headers map[string]string, secret string) (any, error) {
	pageScrape := map[string]any{}
	for _, name := range []string{"url", "html"} {
		if value, ok := input[name]; ok && value != nil {
			pageScrape[name] = value
		}
	}
	if len(pageScrape) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url or html is required.")
	}
	body := map[string]any{"page_scrape": pageScrape}
	for _, name := range []string{"keywords", "negative_keywords", "lang"} {
		if value, ok := input[name]; ok && value != nil {
			body[name] = value
		}
	}
	if value, ok := input["include_existing"].(bool); ok {
		body["include_existing"] = value
	}

	payload, _, err := e.request(ctx, secret, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/images/page_scrape",
		Body:    body,
		Headers: headers,
	})

	return payload, err
}

func altTextAIImagePath(input map[string]any) (string, error) {
	assetID, err := providers.ProviderInputString(input, "asset_id")
	if err != nil {
		return "", err
	}

	return "/images/" + url.PathEscape(assetID), nil
}

func (e *altTextAIExecutor) request(ctx context.Context, secret string, call providers.ProviderCall) (any, http.Header, error) {
	var header http.Header
	call.ResponseHeader = &header

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(altTextAIErrorMessage(raw, status), secret)
		return nil, nil, providers.ProviderStatusError(status, message)
	}

	return altTextAIPayload(raw), header, nil
}

func altTextAIPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func altTextAIErrorMessage(raw []byte, status int) string {
	payload := altTextAIPayload(raw)
	if message, ok := payload.(string); ok && message != "" {
		return message
	}
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["error"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
		if errors, ok := record["errors"].(map[string]any); ok {
			for _, value := range errors {
				if message, ok := altTextAIFirstErrorMessage(value); ok {
					return message
				}
			}
		}
	}

	return fmt.Sprintf("AltText.ai request failed with HTTP %d", status)
}

func altTextAIFirstErrorMessage(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if message := strings.TrimSpace(typed); message != "" {
			return message, true
		}
	case []any:
		for _, item := range typed {
			if message, ok := item.(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message), true
			}
		}
	}

	return "", false
}

func altTextAIImages(payload any) ([]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AltText.ai returned invalid images payload.")
	}
	images, ok := record["images"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AltText.ai response missing images array.")
	}

	return images, nil
}

func altTextAIPagination(header http.Header) map[string]any {
	return map[string]any{
		"currentPage": altTextAIHeaderInteger(header, "current-page"),
		"pageItems":   altTextAIHeaderInteger(header, "page-items"),
		"totalPages":  altTextAIHeaderInteger(header, "total-pages"),
		"totalCount":  altTextAIHeaderInteger(header, "total-count"),
		"link":        altTextAIHeaderString(header, "link"),
	}
}

func altTextAIHeaderString(header http.Header, name string) any {
	value := header.Get(name)
	if value == "" {
		return nil
	}

	return value
}

func altTextAIHeaderInteger(header http.Header, name string) any {
	value := header.Get(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return nil
	}

	return parsed
}
