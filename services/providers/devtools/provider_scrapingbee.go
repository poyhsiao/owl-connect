package devtools

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const scrapingbeeBaseURL = "https://app.scrapingbee.com/api/v1"

// scrapingbeeExecutor implements the ScrapingBee scraping actions.
type scrapingbeeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScrapingbeeExecutor() *scrapingbeeExecutor {
	return &scrapingbeeExecutor{client: http.DefaultClient, baseURL: scrapingbeeBaseURL}
}

func (e *scrapingbeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "ScrapingBee", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	switch req.ActionID {
	case "scrapingbee.fetch_html", "scrapingbee.extract_data":
		target, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		params.Set("url", target)
		for name, field := range map[string]string{
			"render_js":               "renderJs",
			"block_ads":               "blockAds",
			"block_resources":         "blockResources",
			"premium_proxy":           "premiumProxy",
			"stealth_proxy":           "stealthProxy",
			"transparent_status_code": "transparentStatusCode",
		} {
			if value, ok := req.Input[field].(bool); ok {
				params.Set(name, strconv.FormatBool(value))
			}
		}
		for name, field := range map[string]string{
			"wait":  "waitMs",
			"retry": "retry",
		} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				if value < 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be negative.", field)
				}
				params.Set(name, strconv.Itoa(value))
			}
		}
		for name, field := range map[string]string{
			"wait_for":     "waitFor",
			"device":       "device",
			"country_code": "countryCode",
		} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				params.Set(name, value)
			}
		}
		path = "/"
		if req.ActionID == "scrapingbee.extract_data" {
			rules, ok := req.Input["extractRules"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "extractRules must be an object.")
			}
			encoded, err := json.Marshal(rules)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "extractRules must be JSON serializable.")
			}
			params.Set("extract_rules", string(encoded))
		}
	case "scrapingbee.get_usage_stats":
		path = "/usage"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	params.Set(auth.QueryName, auth.QueryValue)

	var responseHeaders http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            strings.TrimSuffix(e.baseURL, "/") + path + "?" + params.Encode(),
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, scrapingbeeErrorMessage(raw))
	}

	if req.ActionID == "scrapingbee.fetch_html" {
		result := map[string]any{
			"html":        string(raw),
			"statusCode":  status,
			"contentType": providers.ProviderNullableString(responseHeaders.Get("content-type")),
		}
		if initial := headerInteger(responseHeaders, "spb-initial-status-code"); initial != nil {
			result["initialStatusCode"] = initial
		}
		if resolved := responseHeaders.Get("spb-resolved-url"); resolved != "" {
			result["resolvedUrl"] = resolved
		}
		if cost := headerFloat(responseHeaders, "spb-cost"); cost != nil {
			result["creditCost"] = cost
		}

		return result, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ScrapingBee returned an invalid JSON object.")
	}
	if req.ActionID == "scrapingbee.extract_data" {
		result := map[string]any{"data": object, "statusCode": status}
		if resolved := responseHeaders.Get("spb-resolved-url"); resolved != "" {
			result["resolvedUrl"] = resolved
		}
		if cost := headerFloat(responseHeaders, "spb-cost"); cost != nil {
			result["creditCost"] = cost
		}

		return result, nil
	}
	usage := map[string]any{}
	for _, name := range []string{"max_api_credit", "used_api_credit", "max_concurrency", "current_concurrency"} {
		value, ok := providers.ProviderInteger(object[name])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ScrapingBee usage response missing %s.", name)
		}
		usage[name] = value
	}
	renewal, ok := object["renewal_subscription_date"].(string)
	if !ok || renewal == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ScrapingBee usage response missing renewal_subscription_date.")
	}
	usage["renewal_subscription_date"] = renewal

	return map[string]any{"usage": usage}, nil
}

func scrapingbeeErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	if payload, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := payload.(map[string]any); ok {
			if message := providers.ProviderStringOrEmpty(object["message"]); message != "" {
				return message
			}
			if message := providers.ProviderStringOrEmpty(object["error"]); message != "" {
				return message
			}
		}
	}

	return text
}

func headerFloat(headers http.Header, name string) any {
	value := headers.Get(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}

	return parsed
}
