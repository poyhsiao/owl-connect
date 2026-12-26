package geo

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hereDefaultBaseURL = "https://geocode.search.hereapi.com/v1"

type hereExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHereExecutor() *hereExecutor {
	return &hereExecutor{client: http.DefaultClient, baseURL: hereDefaultBaseURL}
}

func (e *hereExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "here.")
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HERE", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}

	var baseURL, path string
	query := url.Values{}
	switch action {
	case "geocode":
		baseURL, path = hereDefaultBaseURL, "/geocode"
		if err := hereQuery(query, req.Input, []string{"q"}, "lang", "limit", "in", "at", "types", "politicalView", "show"); err != nil {
			return nil, err
		}
	case "reverse_geocode":
		baseURL, path = "https://revgeocode.search.hereapi.com/v1", "/revgeocode"
		if err := hereQuery(query, req.Input, []string{"at"}, "lang", "limit", "types", "politicalView", "show"); err != nil {
			return nil, err
		}
	case "discover", "autosuggest":
		if action == "discover" {
			baseURL, path = "https://discover.search.hereapi.com/v1", "/discover"
		} else {
			baseURL, path = "https://autosuggest.search.hereapi.com/v1", "/autosuggest"
		}
		if err := hereQuery(query, req.Input, []string{"q"}, "at", "in", "lang", "limit", "types", "politicalView", "show"); err != nil {
			return nil, err
		}
		at := query.Get("at")
		inValue := query.Get("in")
		spatialIn := strings.HasPrefix(inValue, "circle:") || strings.HasPrefix(inValue, "bbox:")
		if (at != "" && spatialIn) || (at == "" && !spatialIn) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s requires exactly one of at, in=circle, or in=bbox as spatial context.", action)
		}
	case "autocomplete":
		baseURL, path = "https://autocomplete.search.hereapi.com/v1", "/autocomplete"
		if err := hereQuery(query, req.Input, []string{"q"}, "at", "in", "lang", "limit", "politicalView"); err != nil {
			return nil, err
		}
	case "lookup":
		baseURL, path = "https://lookup.search.hereapi.com/v1", "/lookup"
		if err := hereQuery(query, req.Input, []string{"id"}, "lang", "show"); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if e.baseURL != hereDefaultBaseURL {
		baseURL = e.baseURL
	}
	target := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	return providers.APIKeyCall(ctx, e.client, "HERE", auth, secret, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
}

func hereQuery(query url.Values, input map[string]any, required []string, fields ...string) error {
	for _, field := range required {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return err
		}
		query.Set(field, value)
	}
	for _, field := range fields {
		switch field {
		case "limit":
			limit, hasLimit, err := providers.ProviderOptionalInt(input, "limit")
			if err != nil {
				return err
			}
			if hasLimit {
				if limit < 1 || limit > 100 {
					return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
				}
				query.Set("limit", strconv.Itoa(limit))
			}
		default:
			providers.SetQueryString(query, field, providers.ProviderOptionalString(input, field))
		}
	}

	return nil
}
