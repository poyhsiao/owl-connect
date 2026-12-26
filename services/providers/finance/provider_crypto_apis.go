package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	cryptoApisDefaultBaseURL = "https://rest.cryptoapis.io"
	cryptoApisAPIVersion     = "2024-12-12"
)

type cryptoApisExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCryptoApisExecutor() *cryptoApisExecutor {
	return &cryptoApisExecutor{client: http.DefaultClient, baseURL: cryptoApisDefaultBaseURL}
}

func (e *cryptoApisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "crypto_apis.list_supported_assets":
		path = "/market-data/metadata/assets"
		if value, ok := req.Input["context"].(string); ok && value != "" {
			query.Set("context", value)
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(value))
		}
		if value, ok := req.Input["type"].(string); ok && value != "" {
			if !cryptoApisOneOf(value, "fiat", "crypto") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type must be fiat or crypto")
			}
			query.Set("type", value)
		}
	case "crypto_apis.get_exchange_rate_by_symbols", "crypto_apis.get_exchange_rate_by_asset_ids":
		from, err := providers.ProviderInputString(req.Input, "fromAssetSymbol")
		if req.ActionID == "crypto_apis.get_exchange_rate_by_asset_ids" {
			from, err = providers.ProviderInputString(req.Input, "fromAssetId")
		}
		if err != nil {
			return nil, err
		}
		to, err := providers.ProviderInputString(req.Input, "toAssetSymbol")
		if req.ActionID == "crypto_apis.get_exchange_rate_by_asset_ids" {
			to, err = providers.ProviderInputString(req.Input, "toAssetId")
		}
		if err != nil {
			return nil, err
		}
		segment := "by-symbol"
		if req.ActionID == "crypto_apis.get_exchange_rate_by_asset_ids" {
			segment = "by-id"
		}
		fromSegment, err := cryptoApisSegment(from)
		if err != nil {
			return nil, err
		}
		toSegment, err := cryptoApisSegment(to)
		if err != nil {
			return nil, err
		}
		path = "/market-data/exchange-rates/" + segment + "/" + fromSegment + "/" + toSegment
		cryptoApisItemQuery(query, req.Input)
	case "crypto_apis.get_asset_details_by_symbol", "crypto_apis.get_asset_details_by_id":
		field := "assetSymbol"
		segment := "by-symbol"
		if req.ActionID == "crypto_apis.get_asset_details_by_id" {
			field, segment = "assetId", "by-id"
		}
		value, err := providers.ProviderInputString(req.Input, field)
		if err != nil {
			return nil, err
		}
		assetSegment, err := cryptoApisSegment(value)
		if err != nil {
			return nil, err
		}
		path = "/market-data/assets/" + segment + "/" + assetSegment
		cryptoApisItemQuery(query, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Crypto APIs", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + cryptoApisQuerySuffix(query),
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"X-API-Version": cryptoApisAPIVersion,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crypto APIs returned invalid JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crypto APIs returned an invalid payload")
	}
	if status < 200 || status >= 300 || record["error"] != nil {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(cryptoApisErrorMessage(record, status), secret))
	}

	result := map[string]any{}
	for _, key := range []string{"apiVersion", "requestId", "context"} {
		if value, ok := record[key]; ok && value != nil {
			result[key] = value
		}
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crypto APIs returned invalid data")
	}
	if req.ActionID == "crypto_apis.list_supported_assets" {
		items, ok := data["items"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crypto APIs returned invalid data.items")
		}
		for _, key := range []string{"limit", "offset", "total"} {
			if value, ok, err := providers.ProviderOptionalInt(data, key); err == nil && ok {
				result[key] = float64(value)
			}
		}
		result["items"] = items
		return result, nil
	}
	item, ok := data["item"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crypto APIs returned invalid data.item")
	}
	result["item"] = item
	return result, nil
}

func cryptoApisItemQuery(query url.Values, input map[string]any) {
	if value, ok := input["context"].(string); ok && value != "" {
		query.Set("context", value)
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "calculationTimestamp"); err == nil && ok {
		query.Set("calculationTimestamp", strconv.Itoa(value))
	}
}

func cryptoApisQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func cryptoApisSegment(value string) (string, error) {
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "asset identifier cannot be a dot segment")
	}
	return providers.JSEncode(value), nil
}

func cryptoApisOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func cryptoApisErrorMessage(record map[string]any, status int) string {
	errorRecord, _ := record["error"].(map[string]any)
	if errorRecord != nil {
		for _, key := range []string{"message", "details", "code"} {
			if text, ok := errorRecord[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return fmt.Sprintf("Crypto APIs request failed with status %d", status)
}
