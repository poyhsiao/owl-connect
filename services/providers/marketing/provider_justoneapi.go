package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	justoneapiDefaultBaseURL = "https://api.justoneapi.com"
	justoneapiTimeout        = 120 * time.Second
)

type justoneapiEndpoint struct {
	method   string
	path     string
	form     bool
	required []string
	defaults map[string]any
	enums    map[string][]string
}

// JustoneapiExecutor implements all Just One API documented endpoints.
type JustoneapiExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJustoneapiExecutor() *JustoneapiExecutor {
	return &JustoneapiExecutor{Client: http.DefaultClient, BaseURL: justoneapiDefaultBaseURL}
}

func (e *JustoneapiExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return justoneapiDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JustoneapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Just One API", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(req.ActionID, "justoneapi.")
	endpoint, ok := justoneapiEndpoints[name]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	values := make(map[string]any, len(req.Input)+len(endpoint.defaults))
	for key, value := range endpoint.defaults {
		values[key] = value
	}
	for key, value := range req.Input {
		if value != nil {
			values[key] = value
		}
	}
	if err := justoneapiValidate(endpoint, values); err != nil {
		return nil, err
	}

	parameters := url.Values{}
	for key, value := range values {
		if items, ok := value.([]any); ok {
			for _, item := range items {
				parameters.Add(key, providers.ProviderStringValue(item))
			}
			continue
		}
		parameters.Set(key, providers.ProviderStringValue(value))
	}
	parameters.Set("token", apiKey)

	headers := map[string]string{"accept": "application/json"}
	call := providers.ProviderCall{
		Method:  endpoint.method,
		URL:     e.baseURL() + endpoint.path,
		Headers: headers,
		Timeout: justoneapiTimeout,
	}
	if endpoint.form {
		call.Form = parameters
		call.Headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	} else {
		call.URL += "?" + parameters.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, justoneapiRedact(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, justoneapiRedact(err, apiKey)
	}
	record, _ := payload.(map[string]any)
	code, _, _ := providers.ProviderOptionalInt(record, "code")
	if status < 200 || status >= 300 || code != 0 {
		detail := []string{}
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			detail = append(detail, message)
		}
		if reason, ok := record["reason"].(string); ok && strings.TrimSpace(reason) != "" {
			detail = append(detail, reason)
		}
		description := "Just One API request failed"
		if code != 0 {
			description = "Just One API code " + strconv.Itoa(code)
		} else {
			description = "Just One API HTTP " + strconv.Itoa(status)
		}
		if len(detail) > 0 {
			description += ": " + strings.Join(detail, "; ")
		}
		requestErr := providers.ProviderStatusError(status, description)
		if code == 100 {
			requestErr = &contract.RuntimeError{Code: "authorization_failed", Status: http.StatusUnauthorized, Message: description}
		} else if code == 302 || code == 303 {
			requestErr = &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: description}
		}
		return nil, justoneapiRedact(requestErr, apiKey)
	}
	if _, ok := record["data"]; !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Just One API response is missing data.")
	}
	return record, nil
}

func justoneapiValidate(endpoint justoneapiEndpoint, values map[string]any) error {
	for _, key := range endpoint.required {
		value, ok := values[key]
		if !ok || value == nil || value == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", key)
		}
	}
	for key, allowed := range endpoint.enums {
		value, ok := values[key].(string)
		if !ok || value == "" {
			continue
		}
		found := false
		for _, candidate := range allowed {
			if value == candidate {
				found = true
				break
			}
		}
		if !found {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", key, strings.Join(allowed, ", "))
		}
	}
	if endpoint.path == "/api/vcg/search-image/v1" || endpoint.path == "/api/pixabay/search-image/v1" {
		if values["resultMode"] == "candidate_ids" {
			limit, _, _ := providers.ProviderOptionalInt(values, "limit")
			maxPages, _, _ := providers.ProviderOptionalInt(values, "maxPages")
			if (values["limit"] != nil && limit != 10000) || (values["maxPages"] != nil && maxPages != 1) {
				return contract.Errorf(contract.ErrInvalidInput, "candidate_ids requires limit 10000 and maxPages 1.")
			}
			if excluded, ok := values["excludeResourceIds"].([]any); ok && len(excluded) > 0 {
				return contract.Errorf(contract.ErrInvalidInput, "candidate_ids forbids excludeResourceIds.")
			}
		}
		startPage, _, _ := providers.ProviderOptionalInt(values, "startPage")
		maxPages, _, _ := providers.ProviderOptionalInt(values, "maxPages")
		if values["startPage"] != nil && values["maxPages"] != nil && startPage+maxPages-1 > 10000 {
			return contract.Errorf(contract.ErrInvalidInput, "The last requested page must not exceed 10000.")
		}
	}
	_, hasSimilarUser := values["similarUserId"]
	_, hasSimilarWord := values["similarWord"]
	if hasSimilarUser != hasSimilarWord {
		return contract.Errorf(contract.ErrInvalidInput, "similarUserId and similarWord must be provided together.")
	}
	if values["kolPriceRange"] != nil && values["kolPriceType"] == nil {
		return contract.Errorf(contract.ErrInvalidInput, "kolPriceRange requires kolPriceType.")
	}
	if strings.HasPrefix(endpoint.path, "/api/xiaohongshu-ec/") {
		page, _, _ := providers.ProviderOptionalInt(values, "page")
		if page > 1 && values["searchId"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "searchId is required after the first page.")
		}
	}
	return nil
}

func justoneapiRedact(err error, apiKey string) error {
	return providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), providers.JSEncode(apiKey))
}
