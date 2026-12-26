package devtools

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shortpixelBaseURL = "https://no-cdn.shortpixel.ai"

type shortpixelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShortpixelExecutor() *shortpixelExecutor {
	return &shortpixelExecutor{client: http.DefaultClient, baseURL: shortpixelBaseURL}
}

func (e *shortpixelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ShortPixel", providers.APIKeyPath())
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	switch req.ActionID {
	case "shortpixel.get_domain_cdn_usage", "shortpixel.add_domain", "shortpixel.set_domain",
		"shortpixel.revoke_domain", "shortpixel.purge_domain_storage", "shortpixel.purge_domain_cache":
		// validated below
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return nil, err
	}
	encodedDomain := providers.JSEncode(domain)
	encodedKey := providers.JSEncode(auth.PathValue)
	switch req.ActionID {
	case "shortpixel.get_domain_cdn_usage":
		path = "/read-domain-cdn-usage/" + encodedDomain + "/" + encodedKey
	case "shortpixel.add_domain":
		path = "/add-domain/" + encodedDomain + "/" + encodedKey
	case "shortpixel.set_domain":
		path = "/set-domain/" + encodedDomain + "/" + encodedKey
	case "shortpixel.revoke_domain":
		path = "/revoke-domain/" + encodedDomain + "/" + encodedKey
	case "shortpixel.purge_domain_storage":
		path = "/purge-storage-bulk/" + encodedKey + "/" + encodedDomain
	case "shortpixel.purge_domain_cache":
		path = "/purge-cdn-cache-bulk/" + encodedKey + "/" + encodedDomain
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shortpixelStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ShortPixel returned an invalid JSON payload."), secret)
	}
	statusObj, ok := record["Status"].(map[string]any)
	if !ok || statusObj["Code"] == nil || statusObj["Message"] == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ShortPixel response did not include Status."), secret)
	}
	code := providers.ProviderStringValue(statusObj["Code"])
	message := providers.ProviderStringValue(statusObj["Message"])
	if code != "2" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	}
	if req.ActionID == "shortpixel.get_domain_cdn_usage" {
		out := map[string]any{"raw": record}
		for key, field := range map[string]string{
			"Email": "email", "APIQuota": "apiQuota", "APIQuotaOneTime": "apiQuotaOneTime",
			"DaysToReset": "daysToReset", "IsSubaccount": "isSubaccount", "IsAlias": "isAlias",
			"RemainingCDNTraffic": "remainingCdnTraffic", "UsedCDNTraffic": "usedCdnTraffic",
			"FreeAPICalls": "freeApiCalls", "PaidAPICalls": "paidApiCalls",
			"PaidAPICallsOneTime": "paidApiCallsOneTime", "CDNQuota": "cdnQuota", "Unlimited": "unlimited",
		} {
			out[field] = record[key]
		}
		out["usedCdn"] = map[string]any{}
		if cdn, ok := record["UsedCDN"].(map[string]any); ok {
			used := map[string]any{}
			for date, value := range cdn {
				entry, _ := value.(map[string]any)
				used[date] = map[string]any{"traffic": entry["Traf"], "raw": entry}
			}
			out["usedCdn"] = used
		}
		out["usedCredits"] = map[string]any{}
		if credits, ok := record["UsedCredits"].(map[string]any); ok {
			used := map[string]any{}
			for date, value := range credits {
				entry, _ := value.(map[string]any)
				used[date] = map[string]any{
					"paid": entry["Paid"], "free": entry["Free"], "originalBytes": entry["Orig"],
					"optimizedBytes": entry["Opt"], "raw": entry,
				}
			}
			out["usedCredits"] = used
		}
		return out, nil
	}
	return map[string]any{
		"status": map[string]any{"code": code, "message": message},
		"domain": record["Domain"], "raw": record,
	}, nil
}

func shortpixelStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if statusObj, ok := payload.(map[string]any); ok {
		if inner, ok := statusObj["Status"].(map[string]any); ok {
			if text := providers.ProviderStringValue(inner["Message"]); text != "" {
				message = text
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
