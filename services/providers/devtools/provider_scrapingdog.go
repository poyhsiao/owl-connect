package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const scrapingdogBaseURL = "https://api.scrapingdog.com"

type scrapingdogExecutor struct {
	client  *http.Client
	baseURL string
}

func NewScrapingdogExecutor() *scrapingdogExecutor {
	return &scrapingdogExecutor{client: http.DefaultClient, baseURL: scrapingdogBaseURL}
}

func (e *scrapingdogExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Scrapingdog", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	query.Set("api_key", secret)
	var path string
	switch req.ActionID {
	case "scrapingdog.fetch_html":
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, err
		}
		path = "scrape"
		query.Set("url", providers.ProviderOptionalString(input, "url"))
		scrapingdogSetBool(query, input, "dynamic", "dynamic")
	case "scrapingdog.google_search":
		path = "google"
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
		scrapingdogSetStrings(query, input, map[string]string{
			"query": "query", "domain": "domain", "country": "country", "cr": "cr", "uule": "uule",
			"location": "location", "language": "language", "lr": "lr", "ludocid": "ludocid", "lsig": "lsig",
			"kgmid": "kgmid", "si": "si", "ibp": "ibp", "uds": "uds", "tbs": "tbs", "safe": "safe",
		})
		scrapingdogSetBoolInt(query, input, "nfpr", "nfpr")
		scrapingdogSetBoolInt(query, input, "filter", "filter")
		scrapingdogSetNumber(query, input, "page", "page")
		scrapingdogSetNumber(query, input, "results", "results")
		scrapingdogSetBool(query, input, "advanceSearch", "advance_search")
		scrapingdogSetBool(query, input, "mobSearch", "mob_search")
		scrapingdogSetBool(query, input, "html", "html")
	case "scrapingdog.google_maps_search":
		path = "google_maps"
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
		scrapingdogSetStrings(query, input, map[string]string{
			"query": "query", "ll": "ll", "domain": "domain", "language": "language", "country": "country",
		})
		scrapingdogSetNumber(query, input, "page", "page")
	case "scrapingdog.google_maps_place":
		path = "google_maps/places"
		placeID := providers.ProviderOptionalString(input, "placeId")
		dataID := providers.ProviderOptionalString(input, "dataId")
		if placeID == "" && dataID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "placeId or dataId is required.")
		}
		if dataID != "" {
			query.Set("data_id", dataID)
		}
		if placeID != "" {
			query.Set("place_id", placeID)
		}
		scrapingdogSetStrings(query, input, map[string]string{"country": "country", "type": "type"})
		if dataID != "" && query.Get("type") == "" {
			query.Set("type", "place")
		}
	case "scrapingdog.google_scholar_search":
		path = "google_scholar"
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
		scrapingdogSetStrings(query, input, map[string]string{
			"query": "query", "country": "country", "language": "language", "lr": "lr",
			"cites": "cites", "cluster": "cluster", "asYlo": "as_ylo", "asYhi": "as_yhi",
			"asSdt": "as_sdt", "safe": "safe",
		})
		scrapingdogSetBool(query, input, "html", "html")
		scrapingdogSetBoolInt(query, input, "filter", "filter")
		scrapingdogSetBoolInt(query, input, "asVis", "as_vis")
		scrapingdogSetBoolInt(query, input, "asRr", "as_rr")
		scrapingdogSetNumber(query, input, "page", "page")
		scrapingdogSetNumber(query, input, "results", "results")
	case "scrapingdog.get_account_usage":
		path = "account"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + path + "?" + query.Encode()
	var responseHeaders http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"accept": "*/*"}, ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(scrapingdogUpstreamError(raw, status, secret), secret)
	}
	if req.ActionID == "scrapingdog.fetch_html" {
		return map[string]any{
			"html": string(raw), "statusCode": status, "contentType": responseHeaders.Get("content-type"),
		}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Scrapingdog returned invalid JSON."), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Scrapingdog response is invalid."), secret)
	}
	if req.ActionID == "scrapingdog.get_account_usage" {
		return map[string]any{"usage": object}, nil
	}
	return map[string]any{"data": object}, nil
}

func scrapingdogSetStrings(query url.Values, input map[string]any, keys map[string]string) {
	for inputKey, queryKey := range keys {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func scrapingdogSetBool(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok, err := providers.OptionalBool(input, inputKey); err == nil && ok {
		query.Set(queryKey, strconv.FormatBool(value))
	}
}

func scrapingdogSetBoolInt(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok, err := providers.OptionalBool(input, inputKey); err == nil && ok {
		if value {
			query.Set(queryKey, "1")
		} else {
			query.Set(queryKey, "0")
		}
	}
}

func scrapingdogSetNumber(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok, err := providers.ProviderOptionalNumber(input, inputKey); err == nil && ok {
		query.Set(queryKey, strconv.FormatFloat(value, 'f', -1, 64))
	}
}

func scrapingdogUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "Scrapingdog request failed"
	}
	if status == http.StatusForbidden {
		status = http.StatusTooManyRequests
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
