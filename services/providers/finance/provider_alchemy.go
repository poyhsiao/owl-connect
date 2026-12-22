package finance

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

const (
	alchemyRPCBaseURL   = "https://eth-mainnet.g.alchemy.com/v2"
	alchemyNFTBaseURL   = "https://eth-mainnet.g.alchemy.com/nft/v3"
	alchemyProxyBaseURL = "https://eth-mainnet.g.alchemy.com"
)

// alchemyExecutor implements the Alchemy Ethereum mainnet RPC and NFT API
// actions and the Alchemy proxy.
type alchemyExecutor struct {
	client     *http.Client
	rpcBaseURL string
	nftBaseURL string
}

func NewAlchemyExecutor() *alchemyExecutor {
	return &alchemyExecutor{client: http.DefaultClient, rpcBaseURL: alchemyRPCBaseURL, nftBaseURL: alchemyNFTBaseURL}
}

func (e *alchemyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Alchemy", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "alchemy.get_token_balances":
		return e.getTokenBalances(ctx, auth, apiKey, req.Input)
	case "alchemy.get_token_metadata":
		return e.getTokenMetadata(ctx, auth, apiKey, req.Input)
	case "alchemy.get_asset_transfers":
		return e.getAssetTransfers(ctx, auth, apiKey, req.Input)
	case "alchemy.get_nfts_for_owner":
		return e.getNFTsForOwner(ctx, auth, apiKey, req.Input)
	case "alchemy.get_nft_metadata":
		return e.getNFTMetadata(ctx, auth, apiKey, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *alchemyExecutor) getTokenBalances(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	address, err := alchemyRequiredString(input, "address")
	if err != nil {
		return nil, err
	}
	tokenSpec, err := alchemyTokenSpec(input["tokenSpec"])
	if err != nil {
		return nil, err
	}
	options := map[string]any{}
	if value := alchemyOptionalString(input, "pageKey"); value != "" {
		options["pageKey"] = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "maxCount"); err != nil {
		return nil, err
	} else if ok {
		options["maxCount"] = value
	}

	params := []any{address}
	if tokenSpec != nil || len(options) > 0 {
		if tokenSpec != nil {
			params = append(params, tokenSpec)
		} else {
			params = append(params, "erc20")
		}
	}
	if len(options) > 0 {
		params = append(params, options)
	}

	payload, err := e.rpc(ctx, auth, apiKey, "alchemy_getTokenBalances", params)
	if err != nil {
		return nil, err
	}
	result, err := alchemyRequiredObject(payload["result"], "result")
	if err != nil {
		return nil, err
	}
	balances, err := alchemyRequiredArray(result["tokenBalances"], "result.tokenBalances")
	if err != nil {
		return nil, err
	}
	tokenBalances := make([]any, 0, len(balances))
	for index, entry := range balances {
		item, err := alchemyRequiredObject(entry, fmt.Sprintf("result.tokenBalances.%d", index))
		if err != nil {
			return nil, err
		}
		contractAddress, err := alchemyRequiredStringField(item["contractAddress"], fmt.Sprintf("result.tokenBalances.%d.contractAddress", index))
		if err != nil {
			return nil, err
		}
		tokenBalances = append(tokenBalances, map[string]any{
			"contractAddress": contractAddress,
			"tokenBalance":    alchemyNullableString(item["tokenBalance"]),
			"error":           alchemyNullableString(item["error"]),
		})
	}
	outputAddress, err := alchemyRequiredStringField(result["address"], "result.address")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"address":       outputAddress,
		"pageKey":       alchemyNullableString(result["pageKey"]),
		"tokenBalances": tokenBalances,
	}, nil
}

func (e *alchemyExecutor) getTokenMetadata(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	contractAddress, err := alchemyRequiredString(input, "contractAddress")
	if err != nil {
		return nil, err
	}
	payload, err := e.rpc(ctx, auth, apiKey, "alchemy_getTokenMetadata", []any{contractAddress})
	if err != nil {
		return nil, err
	}
	result, err := alchemyRequiredObject(payload["result"], "result")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"name":     alchemyNullableString(result["name"]),
		"symbol":   alchemyNullableString(result["symbol"]),
		"decimals": alchemyNullableNumber(result["decimals"]),
		"logo":     alchemyNullableString(result["logo"]),
	}, nil
}

func (e *alchemyExecutor) getAssetTransfers(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	params := map[string]any{}
	for name, key := range map[string]string{
		"fromBlock":   "fromBlock",
		"toBlock":     "toBlock",
		"fromAddress": "fromAddress",
		"toAddress":   "toAddress",
		"order":       "order",
		"maxCount":    "maxCount",
		"pageKey":     "pageKey",
	} {
		if value := alchemyOptionalString(input, name); value != "" {
			params[key] = value
		}
	}
	if value, ok := input["excludeZeroValue"].(bool); ok {
		params["excludeZeroValue"] = value
	}
	if value, ok := input["withMetadata"].(bool); ok {
		params["withMetadata"] = value
	}
	if value, ok := input["category"].([]any); ok {
		params["category"] = alchemyOptionalStringArray(value)
	}
	if value, ok := input["contractAddresses"].([]any); ok {
		params["contractAddresses"] = alchemyOptionalStringArray(value)
	}

	payload, err := e.rpc(ctx, auth, apiKey, "alchemy_getAssetTransfers", []any{params})
	if err != nil {
		return nil, err
	}
	if message, ok := payload["result"].(string); ok {
		return map[string]any{"message": message, "pageKey": nil, "transfers": []any{}}, nil
	}
	result, err := alchemyRequiredObject(payload["result"], "result")
	if err != nil {
		return nil, err
	}
	transfers, err := alchemyRequiredArray(result["transfers"], "result.transfers")
	if err != nil {
		return nil, err
	}
	output := make([]any, 0, len(transfers))
	for index, entry := range transfers {
		transfer, err := alchemyRequiredObject(entry, fmt.Sprintf("result.transfers.%d", index))
		if err != nil {
			return nil, err
		}
		output = append(output, transfer)
	}

	return map[string]any{
		"message":   nil,
		"pageKey":   alchemyNullableString(result["pageKey"]),
		"transfers": output,
	}, nil
}

func (e *alchemyExecutor) getNFTsForOwner(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	owner, err := alchemyRequiredString(input, "owner")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("owner", owner)
	if value, ok := input["withMetadata"].(bool); ok {
		query.Set("withMetadata", strconv.FormatBool(value))
	}
	if value := alchemyOptionalString(input, "orderBy"); value != "" {
		query.Set("orderBy", value)
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "tokenUriTimeoutInMs"); err != nil {
		return nil, err
	} else if ok {
		query.Set("tokenUriTimeoutInMs", strconv.Itoa(value))
	}
	if value := alchemyOptionalString(input, "pageKey"); value != "" {
		query.Set("pageKey", value)
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		query.Set("pageSize", strconv.Itoa(value))
	}
	arrayQuery := url.Values{}
	for _, value := range alchemyOptionalStringArray(input["contractAddresses"]) {
		arrayQuery.Add("contractAddresses[]", value)
	}

	payload, err := e.nft(ctx, auth, apiKey, "/getNFTsForOwner", query, arrayQuery)
	if err != nil {
		return nil, err
	}
	body, err := alchemyRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	owned, err := alchemyRequiredArray(body["ownedNfts"], "ownedNfts")
	if err != nil {
		return nil, err
	}
	ownedNfts := make([]any, 0, len(owned))
	for index, entry := range owned {
		nft, err := alchemyRequiredObject(entry, fmt.Sprintf("ownedNfts.%d", index))
		if err != nil {
			return nil, err
		}
		ownedNfts = append(ownedNfts, nft)
	}
	totalCount, err := alchemyRequiredInteger(body["totalCount"], "totalCount")
	if err != nil {
		return nil, err
	}
	output := map[string]any{
		"ownedNfts":  ownedNfts,
		"totalCount": totalCount,
		"pageKey":    alchemyNullableString(body["pageKey"]),
	}
	if value, exists := body["validAt"]; exists {
		output["validAt"] = alchemyNullableObject(value)
	}

	return output, nil
}

func (e *alchemyExecutor) getNFTMetadata(ctx context.Context, auth providers.APIKeyAuth, apiKey string, input map[string]any) (any, error) {
	contractAddress, err := alchemyRequiredString(input, "contractAddress")
	if err != nil {
		return nil, err
	}
	tokenID, err := alchemyRequiredString(input, "tokenId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("contractAddress", contractAddress)
	query.Set("tokenId", tokenID)
	if value := alchemyOptionalString(input, "tokenType"); value != "" {
		query.Set("tokenType", value)
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "tokenUriTimeoutInMs"); err != nil {
		return nil, err
	} else if ok {
		query.Set("tokenUriTimeoutInMs", strconv.Itoa(value))
	}

	payload, err := e.nft(ctx, auth, apiKey, "/getNFTMetadata", query, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{"nft": payload}, nil
}

func (e *alchemyExecutor) rpc(ctx context.Context, auth providers.APIKeyAuth, apiKey, method string, params []any) (map[string]any, error) {
	payload, err := e.request(ctx, auth, apiKey, http.MethodPost, e.rpcBaseURL, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}
	if value, exists := payload["error"]; exists && value != nil {
		return nil, alchemyRPCError(value)
	}

	return payload, nil
}

func (e *alchemyExecutor) nft(ctx context.Context, auth providers.APIKeyAuth, apiKey, path string, query, arrayQuery url.Values) (map[string]any, error) {
	target := e.nftBaseURL + path
	if len(query) > 0 || len(arrayQuery) > 0 {
		combined := url.Values{}
		for name, values := range query {
			for _, value := range values {
				combined.Add(name, value)
			}
		}
		for name, values := range arrayQuery {
			for _, value := range values {
				combined.Add(name, value)
			}
		}
		target += "?" + combined.Encode()
	}

	return e.request(ctx, auth, apiKey, http.MethodGet, target, nil)
}

func (e *alchemyExecutor) request(ctx context.Context, auth providers.APIKeyAuth, apiKey, method, target string, body any) (map[string]any, error) {
	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Alchemy returned invalid JSON")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		return nil, alchemyHTTPError(status, payload)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Alchemy response field payload is invalid")
	}

	return record, nil
}

func alchemyHTTPError(status int, payload any) error {
	message := alchemyErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Alchemy request failed with %d", status)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func alchemyRPCError(value any) error {
	record, ok := value.(map[string]any)
	if !ok {
		return contract.Errorf(contract.ErrProviderRequest, "Alchemy response field error is invalid")
	}
	message, err := alchemyRequiredStringField(record["message"], "error.message")
	if err != nil {
		return err
	}

	return contract.Errorf(contract.ErrInvalidInput, "%s", message)
}

func alchemyErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message := alchemyTrimmedString(record["message"]); message != "" {
		return message
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message := alchemyTrimmedString(nested["message"]); message != "" {
			return message
		}
	}

	return alchemyTrimmedString(record["detail"])
}

func alchemyRequiredObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Alchemy response field %s is invalid", field)
	}

	return record, nil
}

func alchemyRequiredArray(value any, field string) ([]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Alchemy response field %s is invalid", field)
	}

	return list, nil
}

func alchemyRequiredStringField(value any, field string) (string, error) {
	parsed := alchemyTrimmedString(value)
	if parsed == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Alchemy response field %s is invalid", field)
	}

	return parsed, nil
}

func alchemyRequiredInteger(value any, field string) (int, error) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Alchemy response field %s is invalid", field)
	}

	return int(number), nil
}

func alchemyTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func alchemyNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text := alchemyTrimmedString(value); text != "" {
		return text
	}

	return nil
}

func alchemyNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func alchemyNullableObject(value any) any {
	if value == nil {
		return nil
	}
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func alchemyRequiredString(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(value), nil
}

func alchemyOptionalString(input map[string]any, name string) string {
	return strings.TrimSpace(providers.ProviderOptionalString(input, name))
}

func alchemyOptionalStringArray(value any) []string {
	var entries []any
	switch list := value.(type) {
	case []any:
		entries = list
	case []string:
		for _, entry := range list {
			entries = append(entries, entry)
		}
	default:
		return nil
	}
	output := make([]string, 0, len(entries))
	for _, entry := range entries {
		if text := alchemyTrimmedString(entry); text != "" {
			output = append(output, text)
		}
	}

	return output
}

func alchemyTokenSpec(value any) (any, error) {
	switch spec := value.(type) {
	case nil:
		return nil, nil
	case string:
		trimmed := strings.TrimSpace(spec)
		if trimmed == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tokenSpec must be a non-empty string.")
		}

		return trimmed, nil
	case []any:
		output := make([]string, 0, len(spec))
		for _, entry := range spec {
			text, ok := entry.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tokenSpec entries must be strings.")
			}
			text = strings.TrimSpace(text)
			if text == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tokenSpec entries must be non-empty strings.")
			}
			output = append(output, text)
		}

		return output, nil
	default:
		return nil, nil
	}
}

type alchemyProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAlchemyProxy() *alchemyProxy {
	return &alchemyProxy{forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes}}
}

// Proxy forwards a caller request to Alchemy, restricting it to the RPC and
// NFT API prefixes the provider exposes.
func (p *alchemyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	endpoint, err := contract.NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(endpoint, "/v2") && !strings.HasPrefix(endpoint, "/nft/v3") {
		return nil, contract.Errorf(contract.ErrProxyNotSupported, "The Alchemy proxy only supports /v2 and /nft/v3 endpoints.")
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Alchemy")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": alchemyProxyBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Alchemy Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
