package finance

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

const openseaAPIBaseURL = "https://api.opensea.io"

type openseaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenseaExecutor() *openseaExecutor {
	return &openseaExecutor{client: http.DefaultClient, baseURL: openseaAPIBaseURL}
}

func (e *openseaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenSea", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "opensea.search":
		search, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/search"
		query.Set("query", search)
		for inputKey, queryKey := range map[string]string{"chains": "chains", "assetTypes": "asset_types"} {
			if items, ok, err := providers.ProviderOptionalStrings(req.Input, inputKey); err != nil {
				return nil, err
			} else if ok {
				for _, item := range items {
					query.Add(queryKey, item)
				}
			}
		}
		if limit, ok, err := providers.ProviderOptionalNumber(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.FormatFloat(limit, 'f', -1, 64))
		}
	case "opensea.get_collection", "opensea.get_collection_stats", "opensea.list_collection_traits":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		encoded := providers.JSEncode(slug)
		switch req.ActionID {
		case "opensea.get_collection":
			path = "/api/v2/collections/" + encoded
		case "opensea.get_collection_stats":
			path = "/api/v2/collections/" + encoded + "/stats"
		case "opensea.list_collection_traits":
			path = "/api/v2/traits/" + encoded
		}
	case "opensea.list_collection_nfts":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/collection/" + providers.JSEncode(slug) + "/nfts"
		openseaListQuery(query, req.Input)
		if req.Input["traits"] != nil {
			raw, err := json.Marshal(req.Input["traits"])
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "traits must be JSON serializable.")
			}
			query.Set("traits", string(raw))
		}
		if binding, ok := req.Input["hasAgentBinding"].(bool); ok {
			query.Set("has_agent_binding", strconv.FormatBool(binding))
		}
	case "opensea.list_collection_offers":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/offers/collection/" + providers.JSEncode(slug)
		openseaListQuery(query, req.Input)
	case "opensea.get_best_nft_listing", "opensea.get_best_nft_offer":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		if req.ActionID == "opensea.get_best_nft_listing" {
			path = "/api/v2/listings/collection/" + providers.JSEncode(slug) + "/nfts/" + providers.JSEncode(identifier) + "/best"
			if private, ok := req.Input["includePrivateListings"].(bool); ok {
				query.Set("include_private_listings", strconv.FormatBool(private))
			}
		} else {
			path = "/api/v2/offers/collection/" + providers.JSEncode(slug) + "/nfts/" + providers.JSEncode(identifier) + "/best"
		}
	case "opensea.get_nft":
		chain, err := providers.ProviderInputString(req.Input, "chain")
		if err != nil {
			return nil, err
		}
		address, err := providers.ProviderInputString(req.Input, "address")
		if err != nil {
			return nil, err
		}
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/chain/" + providers.JSEncode(chain) + "/contract/" + providers.JSEncode(address) + "/nfts/" + providers.JSEncode(identifier)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := openseaErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenSea returned a non-object response.")
	}

	switch req.ActionID {
	case "opensea.search":
		return map[string]any{"results": openseaArray(record["results"]), "raw": record}, nil
	case "opensea.get_collection":
		slug := openseaNullableString(openseaAnyValue(record, "collection", "slug"))
		return map[string]any{
			"slug": slug, "name": openseaNullableString(record["name"]),
			"description":    openseaNullableString(record["description"]),
			"imageUrl":       openseaNullableString(record["image_url"]),
			"bannerImageUrl": openseaNullableString(record["banner_image_url"]),
			"owner":          openseaNullableString(record["owner"]), "raw": record,
		}, nil
	case "opensea.get_collection_stats":
		return map[string]any{"stats": record}, nil
	case "opensea.list_collection_traits":
		return map[string]any{"traits": record}, nil
	case "opensea.list_collection_nfts":
		return map[string]any{
			"nfts": openseaMappedArray(record["nfts"], openseaNormalizeNFT),
			"pagination": map[string]any{
				"next": openseaNullableString(record["next"]), "previous": openseaNullableString(record["previous"]),
			},
			"raw": record,
		}, nil
	case "opensea.list_collection_offers":
		return map[string]any{
			"offers": openseaMappedArray(record["offers"], openseaNormalizeOrder),
			"pagination": map[string]any{
				"next": openseaNullableString(record["next"]), "previous": openseaNullableString(record["previous"]),
			},
			"raw": record,
		}, nil
	case "opensea.get_best_nft_listing":
		return map[string]any{"listing": openseaNormalizeOrder(record)}, nil
	case "opensea.get_best_nft_offer":
		return map[string]any{"offer": openseaNormalizeOrder(record)}, nil
	case "opensea.get_nft":
		nft, _ := record["nft"].(map[string]any)
		if nft == nil {
			nft = record
		}
		return map[string]any{"nft": openseaNormalizeNFT(nft)}, nil
	}

	return record, nil
}

func openseaListQuery(query url.Values, input map[string]any) {
	if limit, ok, err := providers.ProviderOptionalNumber(input, "limit"); err != nil {
		return
	} else if ok {
		query.Set("limit", strconv.FormatFloat(limit, 'f', -1, 64))
	}
	if next := providers.ProviderOptionalString(input, "next"); next != "" {
		query.Set("next.value", next)
	}
}

func openseaAnyValue(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func openseaNullableString(value any) any {
	text, ok := value.(string)
	if !ok || text == "" {
		return nil
	}

	return text
}

func openseaArray(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}

	return items
}

func openseaMappedArray(value any, normalize func(map[string]any) map[string]any) []any {
	items := openseaArray(value)
	result := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, normalize(record))
	}

	return result
}

func openseaNormalizeNFT(record map[string]any) map[string]any {
	contract, _ := record["contract"].(map[string]any)
	return map[string]any{
		"identifier": openseaNullableString(record["identifier"]), "name": openseaNullableString(record["name"]),
		"description": openseaNullableString(record["description"]), "imageUrl": openseaNullableString(record["image_url"]),
		"collection": openseaNullableString(record["collection"]),
		"contract":   openseaNullableString(openseaAnyValue(contract, "address")),
		"chain":      openseaNullableString(record["chain"]), "raw": record,
	}
}

func openseaNormalizeOrder(record map[string]any) map[string]any {
	price, _ := openseaAnyValue(record, "price", "current_price").(map[string]any)
	maker, _ := record["maker"].(map[string]any)
	taker, _ := record["taker"].(map[string]any)
	paymentToken, _ := price["currency"].(map[string]any)
	if paymentToken == nil {
		paymentToken, _ = record["payment_token"].(map[string]any)
	}
	return map[string]any{
		"orderHash": openseaNullableString(openseaAnyValue(record, "order_hash")),
		"type":      openseaNullableString(openseaAnyValue(record, "type", "order_type")),
		"price":     openseaNullableString(openseaAnyValue(price, "value")),
		"currency":  openseaNullableString(openseaAnyValue(paymentToken, "symbol")),
		"maker":     openseaNullableString(openseaAnyValue(maker, "address")),
		"taker":     openseaNullableString(openseaAnyValue(taker, "address")),
		"raw":       record,
	}
}

func openseaErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := openseaAnyValue(record, "message", "detail").(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if errors, ok := record["errors"].([]any); ok {
		messages := make([]string, 0, len(errors))
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				messages = append(messages, strings.TrimSpace(text))
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	if errorText, ok := record["error"].(string); ok && strings.TrimSpace(errorText) != "" {
		return strings.TrimSpace(errorText)
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}
