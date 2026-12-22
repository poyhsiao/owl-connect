package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const blocknativeBaseURL = "https://api.blocknative.com"

// BlocknativeExecutor implements the Blocknative gas platform reads.
type BlocknativeExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewBlocknativeExecutor() *BlocknativeExecutor {
	return &BlocknativeExecutor{}
}

func (e *BlocknativeExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return blocknativeBaseURL
}

func (e *BlocknativeExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *BlocknativeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "blocknative.list_supported_chains", "blocknative.list_gas_oracles", "blocknative.get_gas_prices", "blocknative.get_gas_price_distribution":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Blocknative", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "blocknative.list_supported_chains":
		payload, err := e.get(ctx, auth, "/chains", nil)
		if err != nil {
			return nil, err
		}
		chains, err := blocknativeChains(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"chains": chains}, nil
	case "blocknative.list_gas_oracles":
		payload, err := e.get(ctx, auth, "/oracles", nil)
		if err != nil {
			return nil, err
		}
		oracles, err := blocknativeOracles(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"oracles": oracles}, nil
	case "blocknative.get_gas_prices":
		query, err := blocknativeGasPricesQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, "/gasprices/blockprices", query)
		if err != nil {
			return nil, err
		}
		record, err := blocknativeObject(payload, "payload")
		if err != nil {
			return nil, err
		}

		return blocknativeGasPrices(record)
	default:
		query := url.Values{}
		if chainID, ok, err := providers.ProviderOptionalInt(req.Input, "chainId"); err != nil {
			return nil, err
		} else if ok {
			if chainID != 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "chainId must be 1")
			}
			query.Set("chainid", strconv.Itoa(chainID))
		}
		payload, err := e.get(ctx, auth, "/gasprices/distribution", query)
		if err != nil {
			return nil, err
		}
		record, err := blocknativeObject(payload, "payload")
		if err != nil {
			return nil, err
		}

		return blocknativeDistribution(record)
	}
}

func (e *BlocknativeExecutor) get(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		var payload any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &payload)
			if payload == nil {
				payload = string(raw)
			}
		}

		return nil, blocknativeStatusError(status, blocknativeErrorMessage(payload))
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Blocknative returned an empty response")
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Blocknative returned invalid JSON")
	}

	return payload, nil
}

func blocknativeStatusError(status int, message string) error {
	if message == "" {
		message = fmt.Sprintf("Blocknative request failed with %d", status)
	}

	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case http.StatusUnauthorized, http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case http.StatusBadRequest, http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		if status >= 400 {
			return providers.ProviderStatusError(status, message)
		}

		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func blocknativeErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"msg", "message"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func blocknativeGasPricesQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if chainID, ok, err := providers.ProviderOptionalInt(input, "chainId"); err != nil {
		return nil, err
	} else if ok {
		query.Set("chainid", strconv.Itoa(chainID))
	}
	system := providers.ProviderOptionalString(input, "system")
	network := providers.ProviderOptionalString(input, "network")
	if (system == "") != (network == "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "system and network must be provided together")
	}
	if query.Has("chainid") && (system != "" || network != "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "chainId cannot be combined with system or network")
	}
	if system != "" {
		query.Set("system", system)
	}
	if network != "" {
		query.Set("network", network)
	}
	if levels, ok := input["confidenceLevels"].([]any); ok {
		numbers := make([]int, 0, len(levels))
		for _, level := range levels {
			number, ok := blocknativeIntegerValue(level)
			if !ok {
				numbers = nil
				break
			}
			numbers = append(numbers, number)
		}
		for _, number := range numbers {
			query.Add("confidenceLevels", strconv.Itoa(number))
		}
	}

	return query, nil
}

func blocknativeChains(payload any) ([]any, error) {
	items, err := blocknativeArray(payload, "payload")
	if err != nil {
		return nil, err
	}
	chains := make([]any, 0, len(items))
	for index, item := range items {
		path := fmt.Sprintf("payload[%d]", index)
		chain, err := blocknativeObject(item, path)
		if err != nil {
			return nil, err
		}
		normalized := map[string]any{}
		for _, field := range []string{"arch", "label", "system", "network"} {
			value, err := blocknativeString(chain[field], path+"."+field)
			if err != nil {
				return nil, err
			}
			normalized[field] = value
		}
		chainID, err := blocknativeInteger(chain["chainId"], path+".chainId")
		if err != nil {
			return nil, err
		}
		normalized["chainId"] = chainID
		features, err := blocknativeStringArray(chain["features"], path+".features")
		if err != nil {
			return nil, err
		}
		normalized["features"] = features
		if icon := blocknativeOptionalText(chain["icon"]); icon != nil {
			normalized["icon"] = icon
		}
		chains = append(chains, normalized)
	}

	return chains, nil
}

func blocknativeOracles(payload any) ([]any, error) {
	items, err := blocknativeArray(payload, "payload")
	if err != nil {
		return nil, err
	}
	oracles := make([]any, 0, len(items))
	for index, item := range items {
		path := fmt.Sprintf("payload[%d]", index)
		oracle, err := blocknativeObject(item, path)
		if err != nil {
			return nil, err
		}
		normalized := map[string]any{}
		for _, field := range []string{"arch", "label", "name", "network", "rpcUrl", "blockExplorerUrl"} {
			value, err := blocknativeString(oracle[field], path+"."+field)
			if err != nil {
				return nil, err
			}
			normalized[field] = value
		}
		chainID, err := blocknativeInteger(oracle["chainId"], path+".chainId")
		if err != nil {
			return nil, err
		}
		normalized["chainId"] = chainID
		if system := blocknativeOptionalText(oracle["system"]); system != nil {
			normalized["system"] = system
		}
		addresses, err := blocknativeStringRecord(oracle["addressByVersion"], path+".addressByVersion")
		if err != nil {
			return nil, err
		}
		normalized["addressByVersion"] = addresses
		if icon := blocknativeOptionalText(oracle["icon"]); icon != nil {
			normalized["icon"] = icon
		}
		testnet, err := blocknativeBoolean(oracle["testnet"], path+".testnet")
		if err != nil {
			return nil, err
		}
		normalized["testnet"] = testnet
		oracles = append(oracles, normalized)
	}

	return oracles, nil
}

func blocknativeGasPrices(payload map[string]any) (map[string]any, error) {
	normalized := map[string]any{}
	for _, field := range []string{"system", "network", "unit"} {
		value, err := blocknativeString(payload[field], "payload."+field)
		if err != nil {
			return nil, err
		}
		normalized[field] = value
	}
	maxPrice, err := blocknativeNumber(payload["maxPrice"], "payload.maxPrice")
	if err != nil {
		return nil, err
	}
	normalized["maxPrice"] = maxPrice
	for _, field := range []string{"currentBlockNumber", "msSinceLastBlock"} {
		value, err := blocknativeInteger(payload[field], "payload."+field)
		if err != nil {
			return nil, err
		}
		normalized[field] = value
	}
	items, err := blocknativeArray(payload["blockPrices"], "payload.blockPrices")
	if err != nil {
		return nil, err
	}
	blockPrices := make([]any, 0, len(items))
	for index, item := range items {
		path := fmt.Sprintf("payload.blockPrices[%d]", index)
		block, err := blocknativeObject(item, path)
		if err != nil {
			return nil, err
		}
		normalizedBlock := map[string]any{}
		for _, field := range []string{"blockNumber", "estimatedTransactionCount"} {
			value, err := blocknativeInteger(block[field], path+"."+field)
			if err != nil {
				return nil, err
			}
			normalizedBlock[field] = value
		}
		baseFee, err := blocknativeNumber(block["baseFeePerGas"], path+".baseFeePerGas")
		if err != nil {
			return nil, err
		}
		normalizedBlock["baseFeePerGas"] = baseFee
		if blobFee := blocknativeOptionalNumber(block["blobBaseFeePerGas"]); blobFee != nil {
			normalizedBlock["blobBaseFeePerGas"] = blobFee
		}
		prices, err := blocknativeArray(block["estimatedPrices"], path+".estimatedPrices")
		if err != nil {
			return nil, err
		}
		estimated := make([]any, 0, len(prices))
		for priceIndex, priceItem := range prices {
			pricePath := fmt.Sprintf("%s.estimatedPrices[%d]", path, priceIndex)
			price, err := blocknativeObject(priceItem, pricePath)
			if err != nil {
				return nil, err
			}
			entry := map[string]any{}
			confidence, err := blocknativeInteger(price["confidence"], pricePath+".confidence")
			if err != nil {
				return nil, err
			}
			entry["confidence"] = confidence
			value, err := blocknativeNumber(price["price"], pricePath+".price")
			if err != nil {
				return nil, err
			}
			entry["price"] = value
			for _, field := range []string{"maxPriorityFeePerGas", "maxFeePerGas"} {
				if number := blocknativeOptionalNumber(price[field]); number != nil {
					entry[field] = number
				}
			}
			estimated = append(estimated, entry)
		}
		normalizedBlock["estimatedPrices"] = estimated
		blockPrices = append(blockPrices, normalizedBlock)
	}
	normalized["blockPrices"] = blockPrices

	return normalized, nil
}

func blocknativeDistribution(payload map[string]any) (map[string]any, error) {
	normalized := map[string]any{}
	for _, field := range []string{"system", "network", "unit"} {
		value, err := blocknativeString(payload[field], "payload."+field)
		if err != nil {
			return nil, err
		}
		normalized[field] = value
	}
	maxPrice, err := blocknativeNumber(payload["maxPrice"], "payload.maxPrice")
	if err != nil {
		return nil, err
	}
	normalized["maxPrice"] = maxPrice
	for _, field := range []string{"currentBlockNumber", "msSinceLastBlock"} {
		value, err := blocknativeInteger(payload[field], "payload."+field)
		if err != nil {
			return nil, err
		}
		normalized[field] = value
	}

	topN, err := blocknativeObject(payload["topNDistribution"], "payload.topNDistribution")
	if err != nil {
		return nil, err
	}
	pairs, err := blocknativeArray(topN["distribution"], "payload.topNDistribution.distribution")
	if err != nil {
		return nil, err
	}
	distribution := make([]any, 0, len(pairs))
	for index, pair := range pairs {
		items, ok := pair.([]any)
		if !ok || len(items) != 2 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing payload.topNDistribution.distribution[%d]", index)
		}
		price, err := blocknativeNumber(items[0], fmt.Sprintf("payload.topNDistribution.distribution[%d][0]", index))
		if err != nil {
			return nil, err
		}
		count, err := blocknativeInteger(items[1], fmt.Sprintf("payload.topNDistribution.distribution[%d][1]", index))
		if err != nil {
			return nil, err
		}
		distribution = append(distribution, []any{price, count})
	}
	n, err := blocknativeInteger(topN["n"], "payload.topNDistribution.n")
	if err != nil {
		return nil, err
	}
	normalized["topNDistribution"] = map[string]any{"distribution": distribution, "n": n}

	return normalized, nil
}

func blocknativeObject(value any, path string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing %s", path)
	}

	return record, nil
}

func blocknativeArray(value any, path string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing %s", path)
	}

	return items, nil
}

func blocknativeString(value any, path string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing %s", path)
	}

	return text, nil
}

func blocknativeStringArray(value any, path string) ([]any, error) {
	items, err := blocknativeArray(value, path)
	if err != nil {
		return nil, err
	}
	values := make([]any, 0, len(items))
	for index, item := range items {
		text, err := blocknativeString(item, fmt.Sprintf("%s[%d]", path, index))
		if err != nil {
			return nil, err
		}
		values = append(values, text)
	}

	return values, nil
}

func blocknativeStringRecord(value any, path string) (map[string]any, error) {
	record, err := blocknativeObject(value, path)
	if err != nil {
		return nil, err
	}
	normalized := map[string]any{}
	for key, item := range record {
		text, err := blocknativeString(item, path+"."+key)
		if err != nil {
			return nil, err
		}
		normalized[key] = text
	}

	return normalized, nil
}

func blocknativeNumber(value any, path string) (float64, error) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing %s", path)
	}

	return number, nil
}

func blocknativeInteger(value any, path string) (int, error) {
	number, ok := blocknativeIntegerValue(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing %s", path)
	}

	return number, nil
}

func blocknativeIntegerValue(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
			return 0, false
		}

		return int(number), true
	default:
		return 0, false
	}
}

func blocknativeBoolean(value any, path string) (bool, error) {
	flag, ok := value.(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "Blocknative response is missing %s", path)
	}

	return flag, nil
}

func blocknativeOptionalText(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func blocknativeOptionalNumber(value any) any {
	if number, ok := value.(float64); ok && !math.IsNaN(number) {
		return number
	}

	return nil
}
