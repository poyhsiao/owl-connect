package knowledge

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const countdownAPIBaseURL = "https://api.countdownapi.com"

// countdownAPIExecutor implements the Countdown API eBay actions.
type countdownAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCountdownAPIExecutor() *countdownAPIExecutor {
	return &countdownAPIExecutor{client: http.DefaultClient, baseURL: countdownAPIBaseURL}
}

func (e *countdownAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Countdown API", providers.APIKeyQuery("api key"))
	if err != nil {
		return nil, err
	}

	path := "/request"
	params := url.Values{}
	switch req.ActionID {
	case "countdown_api.get_account":
		path = "/account"
	case "countdown_api.autocomplete":
		domain, err := providers.ProviderInputString(req.Input, "ebay_domain")
		if err != nil {
			return nil, err
		}
		term, err := providers.ProviderInputString(req.Input, "search_term")
		if err != nil {
			return nil, err
		}
		params.Set("type", "autocomplete")
		params.Set("ebay domain", domain)
		params.Set("search term", term)
	case "countdown_api.search_products":
		if providers.ProviderOptionalString(req.Input, "search_term") == "" && providers.ProviderOptionalString(req.Input, "ebay_url") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "search_term or ebay_url is required.")
		}
		if num, ok, err := providers.ProviderOptionalInt(req.Input, "num"); err != nil {
			return nil, err
		} else if ok && num != 60 && num != 120 && num != 240 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "num must be 60, 120, or 240.")
		}
		params.Set("type", "search")
		countdownAPISetString(params, "ebay domain", req.Input["ebay_domain"])
		countdownAPISetString(params, "search term", req.Input["search_term"])
		countdownAPISetString(params, "url", req.Input["ebay_url"])
		for name, field := range map[string]string{
			"category id":       "category_id",
			"listing type":      "listing_type",
			"condition":         "condition",
			"sort by":           "sort_by",
			"facets":            "facets",
			"customer location": "customer_location",
			"customer zipcode":  "customer_zipcode",
			"include fields":    "include_fields",
			"exclude fields":    "exclude_fields",
		} {
			countdownAPISetString(params, name, req.Input[field])
		}
		for name, field := range map[string]string{"page": "page", "max page": "max_page"} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, field)
			if err != nil {
				return nil, err
			}
			if ok {
				params.Set(name, strconv.Itoa(value))
			}
		}
		for name, field := range map[string]string{
			"sold items":              "sold_items",
			"completed items":         "completed_items",
			"authorized sellers":      "authorized_sellers",
			"returns accepted":        "returns_accepted",
			"free returns":            "free_returns",
			"authenticity verified":   "authenticity_verified",
			"deals and savings":       "deals_and_savings",
			"sale items":              "sale_items",
			"allow rewritten results": "allow_rewritten_results",
		} {
			if value, ok := req.Input[field].(bool); ok {
				params.Set(name, strconv.FormatBool(value))
			}
		}
		if num, ok := req.Input["num"].(float64); ok {
			params.Set("num", strconv.Itoa(int(num)))
		}
	case "countdown_api.get_product":
		if providers.ProviderOptionalString(req.Input, "epid") == "" &&
			providers.ProviderOptionalString(req.Input, "gtin") == "" &&
			providers.ProviderOptionalString(req.Input, "ebay_url") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "epid, gtin, or ebay_url is required.")
		}
		params.Set("type", "product")
		for name, field := range map[string]string{
			"ebay domain":       "ebay_domain",
			"epid":              "epid",
			"gtin":              "gtin",
			"url":               "ebay_url",
			"customer location": "customer_location",
			"customer zipcode":  "customer_zipcode",
			"include fields":    "include_fields",
			"exclude fields":    "exclude_fields",
		} {
			countdownAPISetString(params, name, req.Input[field])
		}
		for name, field := range map[string]string{
			"skip gtin cache":             "skip_gtin_cache",
			"include parts compatibility": "include_parts_compatibility",
		} {
			if value, ok := req.Input[field].(bool); ok {
				params.Set(name, strconv.FormatBool(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, countdownAPIResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}

	return countdownAPIWrap(object), nil
}

func countdownAPISetString(params url.Values, name string, value any) {
	if text, ok := value.(string); ok && text != "" {
		params.Set(name, text)
	}
}

func countdownAPIWrap(payload map[string]any) map[string]any {
	requestInfo, _ := payload["request_info"].(map[string]any)
	successful := requestInfo["success"] == true
	wrapped := map[string]any{"data": payload, "successful": successful}
	if !successful {
		if message := countdownAPIMessage(payload); message != "" {
			wrapped["error"] = message
		}
	}

	return wrapped
}

func countdownAPIMessage(payload map[string]any) string {
	if requestInfo, ok := payload["request_info"].(map[string]any); ok {
		if message, _ := requestInfo["message"].(string); message != "" {
			return message
		}
	}
	if message, _ := payload["message"].(string); message != "" {
		return message
	}
	message, _ := payload["error"].(string)

	return message
}

func countdownAPIResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message = countdownAPIMessage(object)
	} else if text, ok := payload.(string); ok {
		message = strings.TrimSpace(text)
	}
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}

	return providers.ProviderStatusError(status, message)
}
