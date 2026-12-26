package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	logoDevAPIBaseURL   = "https://api.logo.dev"
	logoDevImageBaseURL = "https://img.logo.dev"
)

// logoDevExecutor implements Logo.dev brand lookups, search, and description.
type logoDevExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLogoDevExecutor() *logoDevExecutor {
	return &logoDevExecutor{client: http.DefaultClient, baseURL: logoDevAPIBaseURL}
}

func (e *logoDevExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if logoDevIsLookup(req.ActionID) {
		lookupType, value, path, requested, err := logoDevLookup(req.ActionID, req.Input)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"lookupType":  lookupType,
			"lookupValue": value,
			"logoUrl":     logoDevImageBaseURL + "/" + path + "?" + logoDevImageQuery(requested),
			"requested":   requested,
		}, nil
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Logo.dev", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	token := providers.ProviderOptionalString(req.Input, "token")

	var path string
	var query url.Values
	switch req.ActionID {
	case "logo_dev.search_brands":
		search, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		strategy := providers.ProviderOptionalString(req.Input, "strategy")
		if strategy != "" && strategy != "typeahead" && strategy != "match" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "strategy must be typeahead or match.")
		}
		query = url.Values{}
		query.Set("q", search)
		if strategy != "" {
			query.Set("strategy", strategy)
		}
		path = "/search?" + query.Encode()
	case "logo_dev.describe_brand":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		path = "/describe/" + providers.JSEncode(domain)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), token)
	}
	if status < 200 || status >= 300 {
		err := providers.ProviderStatusError(status, logoDevErrorMessage(raw, status))
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), token)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), token)
	}
	if req.ActionID == "logo_dev.describe_brand" {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Logo.dev returned an invalid response.")
		}
		out := map[string]any{"domain": providers.ProviderOptionalString(req.Input, "domain")}
		for _, key := range []string{"name", "description", "socials", "blurhash", "colors"} {
			if v, present := object[key]; present && v != nil {
				out[key] = v
			}
		}
		if logoURL := logoDevRemoteLogoURL(object); logoURL != "" {
			out["logoUrl"] = logoURL
		}
		return out, nil
	}
	brands := []any{}
	if list, ok := value.([]any); ok {
		brands = list
	} else if object, ok := value.(map[string]any); ok {
		brands, _ = object["brands"].([]any)
	}
	out := make([]any, 0, len(brands))
	for _, item := range brands {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, okName := record["name"].(string)
		domain, okDomain := record["domain"].(string)
		if !okName || !okDomain {
			continue
		}
		entry := map[string]any{"name": name, "domain": domain}
		if logoURL := logoDevRemoteLogoURL(record); logoURL != "" {
			entry["logoUrl"] = logoURL
		}
		out = append(out, entry)
	}

	return map[string]any{"brands": out}, nil
}

func logoDevIsLookup(action string) bool {
	switch action {
	case "logo_dev.get_logo_by_domain", "logo_dev.get_logo_by_name", "logo_dev.get_logo_by_ticker",
		"logo_dev.get_logo_by_crypto", "logo_dev.get_logo_by_isin":
		return true
	default:
		return false
	}
}

func logoDevLookup(action string, input map[string]any) (string, string, string, map[string]any, error) {
	spec := map[string]struct{ field, lookupType, prefix string }{
		"logo_dev.get_logo_by_domain": {"domain", "domain", ""},
		"logo_dev.get_logo_by_name":   {"brandName", "name", "name"},
		"logo_dev.get_logo_by_ticker": {"ticker", "ticker", "ticker"},
		"logo_dev.get_logo_by_crypto": {"symbol", "crypto", "crypto"},
		"logo_dev.get_logo_by_isin":   {"isin", "isin", "isin"},
	}[action]
	token, err := providers.ProviderInputString(input, "token")
	if err != nil {
		return "", "", "", nil, err
	}
	value, err := providers.ProviderInputString(input, spec.field)
	if err != nil {
		return "", "", "", nil, err
	}
	if err := logoDevValidateImageOptions(input); err != nil {
		return "", "", "", nil, err
	}
	path := providers.JSEncode(value)
	if spec.prefix != "" {
		path = spec.prefix + "/" + path
	}
	requested := map[string]any{"token": token}
	for _, key := range []string{"size", "format", "theme", "greyscale", "retina", "fallback"} {
		if v, present := input[key]; present && v != nil {
			requested[key] = v
		}
	}

	return spec.lookupType, value, path, requested, nil
}

func logoDevValidateImageOptions(input map[string]any) error {
	for key, allowed := range map[string][]string{
		"format":   {"jpg", "png", "webp"},
		"theme":    {"auto", "light", "dark"},
		"fallback": {"monogram", "404"},
	} {
		if text := providers.ProviderOptionalString(input, key); text != "" {
			found := false
			for _, option := range allowed {
				if text == option {
					found = true
					break
				}
			}
			if !found {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", key, strings.Join(allowed, ", "))
			}
		}
	}
	if size, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil || (ok && size <= 0) {
		return contract.Errorf(contract.ErrInvalidInput, "size must be a positive integer.")
	}
	for _, key := range []string{"greyscale", "retina"} {
		if value, present := input[key]; present {
			if _, ok := value.(bool); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", key)
			}
		}
	}

	return nil
}

func logoDevImageQuery(requested map[string]any) string {
	query := url.Values{}
	query.Set("token", providers.ProviderStringOrEmpty(requested["token"]))
	if size, ok := requested["size"]; ok {
		query.Set("size", providers.ProviderStringValue(size))
	}
	for _, key := range []string{"format", "theme", "fallback"} {
		if text := providers.ProviderStringOrEmpty(requested[key]); text != "" {
			query.Set(key, text)
		}
	}
	for _, key := range []string{"greyscale", "retina"} {
		if value, ok := requested[key].(bool); ok {
			query.Set(key, strconv.FormatBool(value))
		}
	}

	return query.Encode()
}

func logoDevRemoteLogoURL(record map[string]any) string {
	for _, key := range []string{"logo_url", "logoUrl", "logo"} {
		if text := providers.ProviderStringOrEmpty(record[key]); text != "" {
			return text
		}
	}

	return ""
}

func logoDevErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Logo.dev")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
