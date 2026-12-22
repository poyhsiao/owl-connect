package marketing

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const brandfetchBaseURL = "https://api.brandfetch.io"

// BrandfetchExecutor implements the brand profile and transaction lookup actions.
type BrandfetchExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewBrandfetchExecutor() *BrandfetchExecutor {
	return &BrandfetchExecutor{}
}

func (e *BrandfetchExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return brandfetchBaseURL
}

func (e *BrandfetchExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *BrandfetchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Brandfetch", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "brandfetch.get_brand":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		call.Method = http.MethodGet
		call.URL = e.baseURL() + "/v2/brands/" + url.PathEscape(identifier)
	case "brandfetch.get_transaction_info":
		label, err := providers.ProviderInputString(req.Input, "transactionLabel")
		if err != nil {
			return nil, err
		}
		country, err := providers.ProviderInputString(req.Input, "countryCode")
		if err != nil {
			return nil, err
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL() + "/v2/transactions"
		call.Body = map[string]any{"transactionLabel": label, "countryCode": strings.ToUpper(country)}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), call)
	if err != nil {
		return nil, err
	}

	payload, parseErr := brandfetchPayload(raw)
	if status < 200 || status >= 300 {
		return nil, brandfetchStatusError(status, brandfetchErrorMessage(payload))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	record, ok := brandfetchRecord(payload)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Brandfetch returned a non-object response.")
	}

	return brandfetchNormalize(record), nil
}

// brandfetchPayload keeps a non-JSON body as a message, like the reference.
func brandfetchPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}, nil
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return map[string]any{"message": text}, nil
	}

	return payload, nil
}

func brandfetchRecord(payload any) (map[string]any, bool) {
	wrapped, ok := payload.(map[string]any)
	if !ok {
		return nil, false
	}
	if data, ok := wrapped["data"].(map[string]any); ok {
		return data, true
	}
	if brand, ok := wrapped["brand"].(map[string]any); ok {
		return brand, true
	}

	return wrapped, true
}

func brandfetchNormalize(record map[string]any) map[string]any {
	out := map[string]any{}
	for _, field := range []string{"id", "urn", "name", "domain", "description", "longDescription"} {
		if text, ok := brandfetchString(record[field]); ok {
			out[field] = text
		}
	}
	if claimed, ok := record["claimed"].(bool); ok {
		out["claimed"] = claimed
	}
	if score, ok := brandfetchNumber(record["qualityScore"]); ok {
		out["qualityScore"] = score
	}
	if nsfw, ok := record["isNsfw"].(bool); ok {
		out["isNsfw"] = nsfw
	}
	if logos, ok := brandfetchLogoArray(record["logos"]); ok {
		out["logos"] = logos
	}
	if colors, ok := brandfetchColorArray(record["colors"]); ok {
		out["colors"] = colors
	}
	if fonts, ok := brandfetchFontArray(record["fonts"]); ok {
		out["fonts"] = fonts
	}
	if images, ok := brandfetchImageArray(record["images"]); ok {
		out["images"] = images
	}
	if links, ok := brandfetchLinkArray(record["links"]); ok {
		out["links"] = links
	}
	if company, ok := record["company"].(map[string]any); ok {
		out["company"] = company
	}

	return out
}

func brandfetchLogoArray(value any) ([]any, bool) {
	items, ok := brandfetchObjectArray(value)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record := map[string]any{}
		if text, ok := brandfetchString(item["type"]); ok {
			record["type"] = text
		}
		if text, ok := brandfetchString(item["theme"]); ok {
			record["theme"] = text
		}
		if formats, ok := brandfetchFormatArray(item["formats"]); ok {
			record["formats"] = formats
		}
		if len(record) > 0 {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchImageArray(value any) ([]any, bool) {
	items, ok := brandfetchObjectArray(value)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record := map[string]any{}
		if text, ok := brandfetchString(item["type"]); ok {
			record["type"] = text
		}
		if formats, ok := brandfetchFormatArray(item["formats"]); ok {
			record["formats"] = formats
		}
		if len(record) > 0 {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchColorArray(value any) ([]any, bool) {
	items, ok := brandfetchObjectArray(value)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record := map[string]any{}
		if text, ok := brandfetchString(item["hex"]); ok {
			record["hex"] = text
		}
		if text, ok := brandfetchString(item["type"]); ok {
			record["type"] = text
		}
		if number, ok := brandfetchNumber(item["brightness"]); ok {
			record["brightness"] = number
		}
		if len(record) > 0 {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchFontArray(value any) ([]any, bool) {
	items, ok := brandfetchObjectArray(value)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record := map[string]any{}
		for _, field := range []string{"name", "type", "origin", "originId"} {
			if text, ok := brandfetchString(item[field]); ok {
				record[field] = text
			}
		}
		if len(record) > 0 {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchLinkArray(value any) ([]any, bool) {
	items, ok := brandfetchObjectArray(value)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record := map[string]any{}
		for _, field := range []string{"name", "url"} {
			if text, ok := brandfetchString(item[field]); ok {
				record[field] = text
			}
		}
		if len(record) > 0 {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchFormatArray(value any) ([]any, bool) {
	items, ok := brandfetchObjectArray(value)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record := map[string]any{}
		for _, field := range []string{"src", "format", "background"} {
			if text, ok := brandfetchString(item[field]); ok {
				record[field] = text
			}
		}
		for _, field := range []string{"width", "height", "size"} {
			if number, ok := brandfetchNumber(item[field]); ok {
				record[field] = number
			}
		}
		if len(record) > 0 {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchObjectArray(value any) ([]map[string]any, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out, true
}

func brandfetchString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)

	return text, text != ""
}

func brandfetchNumber(value any) (float64, bool) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}

	return number, true
}

func brandfetchErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "details"} {
		if text, ok := brandfetchString(record[field]); ok {
			return text
		}
	}

	return ""
}

func brandfetchStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Brandfetch request failed"
	}

	return providers.ProviderStatusError(status, message)
}
