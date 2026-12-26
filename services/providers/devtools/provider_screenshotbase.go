package devtools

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

const screenshotbaseBaseURL = "https://api.screenshotbase.com"

type screenshotbaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScreenshotbaseExecutor() *screenshotbaseExecutor {
	return &screenshotbaseExecutor{client: http.DefaultClient, baseURL: screenshotbaseBaseURL}
}

func (e *screenshotbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "screenshotbase", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "screenshotbase.get_quota_status":
		path = "/v1/status"
	case "screenshotbase.take_screenshot":
		path = "/v1/take"
		urlValue, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		query.Set("url", urlValue)
		for _, key := range []string{"format", "ipCountryCode", "waitUntil", "styles", "attachmentName"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(screenshotbaseQueryKey(key), value)
			}
		}
		for _, key := range []string{"quality", "viewportWidth", "viewportHeight", "delay", "timeout"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(screenshotbaseQueryKey(key), strconv.Itoa(value))
			}
		}
		if value, ok, err := providers.ProviderOptionalNumber(input, "deviceScaleFactor"); err != nil {
			return nil, err
		} else if ok {
			query.Set("device_scale_factor", strconv.FormatFloat(value, 'f', -1, 64))
		}
		for _, key := range []string{"fullPage", "blockCookieBanners", "blockAds", "blockChats"} {
			if value, ok, err := providers.OptionalBool(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(screenshotbaseQueryKey(key), sanityBoolString(value))
			}
		}
		if selectors, ok, err := providers.ProviderStringList(input, "hideSelectors"); err != nil {
			return nil, err
		} else if ok {
			for _, selector := range selectors {
				query.Add("hide_selectors[]", selector)
			}
		}
		query.Set("upload", "true")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"apikey": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(screenshotbaseUpstreamError(raw, status, secret), secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "screenshotbase")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "screenshotbase.take_screenshot" {
		captureURL := providers.ProviderStringOrEmpty(payload["url"])
		if captureURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "screenshotbase capture response did not include url.")
		}
		return map[string]any{"url": captureURL}, nil
	}
	return screenshotbaseQuotaStatus(payload)
}

func screenshotbaseQueryKey(key string) string {
	switch key {
	case "ipCountryCode":
		return "ip_country_code"
	case "waitUntil":
		return "wait_until"
	case "attachmentName":
		return "attachment_name"
	case "viewportWidth":
		return "viewport_width"
	case "viewportHeight":
		return "viewport_height"
	case "deviceScaleFactor":
		return "device_scale_factor"
	case "fullPage":
		return "full_page"
	case "blockCookieBanners":
		return "block_cookie_banners"
	case "blockAds":
		return "block_ads"
	case "blockChats":
		return "block_chats"
	default:
		return key
	}
}

func screenshotbaseQuotaStatus(payload map[string]any) (any, error) {
	quotas, ok := payload["quotas"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "screenshotbase response is missing quotas.")
	}
	month, err := screenshotbaseQuotaBucket(quotas["month"], "quotas.month")
	if err != nil {
		return nil, err
	}
	var grace any
	if quotas["grace"] != nil {
		bucket, err := screenshotbaseQuotaBucket(quotas["grace"], "quotas.grace")
		if err != nil {
			return nil, err
		}
		grace = bucket
	}
	var accountID any
	if value, ok := providers.ProviderInteger(payload["account_id"]); ok {
		accountID = value
	}
	return map[string]any{"accountId": accountID, "month": month, "grace": grace}, nil
}

func screenshotbaseQuotaBucket(value any, name string) (map[string]any, error) {
	bucket, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", name)
	}
	out := map[string]any{}
	for _, field := range []string{"total", "used", "remaining"} {
		number, ok := providers.ProviderInteger(bucket[field])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s.%s must be an integer.", name, field)
		}
		out[field] = number
	}
	return out, nil
}

func screenshotbaseUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		var payload map[string]any
		if json.Unmarshal(raw, &payload) == nil {
			if nested, ok := payload["error"].(map[string]any); ok {
				message = providers.ProviderStringOrEmpty(nested["message"])
			}
		}
	}
	if message == "" {
		message = "screenshotbase request failed"
	}
	if status == http.StatusRequestTimeout {
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusGatewayTimeout, message), secret)
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
