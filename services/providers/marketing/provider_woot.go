package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const wootAPIBaseURL = "https://developer.woot.com"

type wootExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWootExecutor() *wootExecutor {
	return &wootExecutor{client: http.DefaultClient, baseURL: wootAPIBaseURL}
}

func (e *wootExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Woot", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method, path string
	var body any
	var query url.Values
	var key string
	switch req.ActionID {
	case "woot.list_feed":
		feedName, err := providers.ProviderInputString(input, "feedName")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodGet, "/feed/"+providers.JSEncode(feedName), "feed"
		query = url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
			}
			query.Set("page", providers.ProviderStringValue(float64(page)))
		}
	case "woot.get_offers":
		offerIDs, err := providers.ProviderInputStrings(input, "offerIds")
		if err != nil {
			return nil, err
		}
		if len(offerIDs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offerIds is required.")
		}
		method, path, body, key = http.MethodPost, "/getoffers", offerIDs, "offers"
	case "woot.get_offer":
		offerID, err := providers.ProviderInputString(input, "offerId")
		if err != nil {
			return nil, err
		}
		method, path, key = http.MethodGet, "/offers/"+providers.JSEncode(offerID), "offer"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Body:    body,
		Headers: providers.ProviderRequestHeaders(auth, nil),
	}, "Woot", secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return map[string]any{key: payload}, nil
}
