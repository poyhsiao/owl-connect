package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	appleMapsOrigin = "https://maps-api.apple.com"
	appleMapsLabel  = "Apple Maps"
)

type appleMapsExecutor struct {
	client *http.Client
	origin string
	now    func() time.Time
}

func NewAppleMapsExecutor() *appleMapsExecutor {
	return &appleMapsExecutor{client: http.DefaultClient, origin: appleMapsOrigin, now: time.Now}
}

type appleMapsCredential struct {
	teamID     string
	keyID      string
	privateKey string
}

func readAppleMapsCredential(credentials string) (appleMapsCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return appleMapsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Apple Maps Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := appleMapsCredential{
		teamID:     values["teamId"],
		keyID:      values["keyId"],
		privateKey: strings.ReplaceAll(values["privateKey"], `\n`, "\n"),
	}
	if cred.teamID == "" || cred.keyID == "" || !strings.Contains(cred.privateKey, "-----BEGIN PRIVATE KEY-----") {
		return appleMapsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Apple Maps Connection credential needs teamId, keyId and a PKCS#8 privateKey.")
	}
	return cred, nil
}

func (e *appleMapsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readAppleMapsCredential(req.Credentials)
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
	case "apple_maps.geocode_address":
		q, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		path = "/v1/geocode"
		query.Set("q", q)
		if err := appleMapsSearchHints(input, query); err != nil {
			return nil, err
		}
	case "apple_maps.reverse_geocode":
		location, err := providers.ProviderInputString(input, "location")
		if err != nil {
			return nil, err
		}
		path = "/v1/reverseGeocode"
		query.Set("loc", location)
		if lang := providers.ProviderOptionalString(input, "lang"); lang != "" {
			query.Set("lang", lang)
		}
	case "apple_maps.search_places", "apple_maps.autocomplete_search":
		q, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		if err := appleMapsValidatePlaceFilters(input); err != nil {
			return nil, err
		}
		if req.ActionID == "apple_maps.search_places" {
			path = "/v1/search"
			if enabled, ok, err := providers.ProviderOptionalBool(input, "enablePagination"); err != nil {
				return nil, err
			} else if ok {
				query.Set("enablePagination", fmt.Sprintf("%t", enabled))
			}
			if token := providers.ProviderOptionalString(input, "pageToken"); token != "" {
				query.Set("pageToken", token)
			}
		} else {
			path = "/v1/searchAutocomplete"
		}
		query.Set("q", q)
		if err := appleMapsSearchHints(input, query); err != nil {
			return nil, err
		}
		if err := appleMapsPlaceFilters(input, query); err != nil {
			return nil, err
		}
	case "apple_maps.get_place":
		placeID, err := providers.ProviderInputString(input, "placeId")
		if err != nil {
			return nil, err
		}
		if placeID == "." || placeID == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "placeId must be an Apple Maps Place ID.")
		}
		path = "/v1/place/" + url.PathEscape(placeID)
		if lang := providers.ProviderOptionalString(input, "lang"); lang != "" {
			query.Set("lang", lang)
		}
	case "apple_maps.get_places", "apple_maps.get_alternate_place_ids":
		ids, err := appleMapsStringList(input, "placeIds", true)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "apple_maps.get_places" {
			path = "/v1/place"
			if lang := providers.ProviderOptionalString(input, "lang"); lang != "" {
				query.Set("lang", lang)
			}
		} else {
			path = "/v1/place/alternateIds"
		}
		query.Set("ids", ids)
	case "apple_maps.get_directions":
		origin, err := providers.ProviderInputString(input, "origin")
		if err != nil {
			return nil, err
		}
		destination, err := providers.ProviderInputString(input, "destination")
		if err != nil {
			return nil, err
		}
		arrival := providers.ProviderOptionalString(input, "arrivalDate")
		departure := providers.ProviderOptionalString(input, "departureDate")
		if arrival != "" && departure != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "arrivalDate and departureDate cannot be used together.")
		}
		path = "/v1/directions"
		query.Set("origin", origin)
		query.Set("destination", destination)
		if arrival != "" {
			query.Set("arrivalDate", arrival)
		}
		if departure != "" {
			query.Set("departureDate", departure)
		}
		if avoid, err := appleMapsStringList(input, "avoid", false); err != nil {
			return nil, err
		} else if avoid != "" {
			query.Set("avoid", avoid)
		}
		if lang := providers.ProviderOptionalString(input, "lang"); lang != "" {
			query.Set("lang", lang)
		}
		if alternate, ok, err := providers.ProviderOptionalBool(input, "requestsAlternateRoutes"); err != nil {
			return nil, err
		} else if ok {
			query.Set("requestsAlternateRoutes", fmt.Sprintf("%t", alternate))
		}
		if location := providers.ProviderOptionalString(input, "searchLocation"); location != "" {
			query.Set("searchLocation", location)
		}
		if region := providers.ProviderOptionalString(input, "searchRegion"); region != "" {
			query.Set("searchRegion", region)
		}
		if location := providers.ProviderOptionalString(input, "userLocation"); location != "" {
			query.Set("userLocation", location)
		}
		if transport := providers.ProviderOptionalString(input, "transportType"); transport != "" {
			query.Set("transportType", transport)
		}
	case "apple_maps.get_etas":
		origin, err := providers.ProviderInputString(input, "origin")
		if err != nil {
			return nil, err
		}
		destinations, err := appleMapsStringList(input, "destinations", true)
		if err != nil {
			return nil, err
		}
		path = "/v1/etas"
		query.Set("origin", origin)
		query.Set("destinations", strings.ReplaceAll(destinations, ",", "|"))
		if transport := providers.ProviderOptionalString(input, "transportType"); transport != "" {
			query.Set("transportType", transport)
		}
		if departure := providers.ProviderOptionalString(input, "departureDate"); departure != "" {
			query.Set("departureDate", departure)
		}
		if arrival := providers.ProviderOptionalString(input, "arrivalDate"); arrival != "" {
			query.Set("arrivalDate", arrival)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	secrets := []string{cred.privateKey, strings.ReplaceAll(cred.privateKey, "\n", `\n`)}
	authJWT, err := providers.AppleES256JWT(cred.privateKey, cred.keyID, map[string]any{
		"iss":   cred.teamID,
		"scope": "server_api",
	}, 300, e.clock())
	if err != nil {
		return nil, err
	}
	secrets = append(secrets, authJWT)

	tokenURL := e.origin + "/v1/token"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    tokenURL,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Bearer " + authJWT,
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(appleMapsError(raw, status, appleMapsLabel+" token request failed"), secrets...)
	}
	var token struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(raw, &token); err != nil || token.AccessToken == "" {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Apple Maps token response missing accessToken."), secrets...)
	}
	secrets = append(secrets, token.AccessToken)

	target := e.origin + path
	if query.Encode() != "" {
		target += "?" + query.Encode()
	}
	raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": "Bearer " + token.AccessToken,
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(appleMapsError(raw, status, appleMapsLabel+" request failed"), secrets...)
	}
	return providers.ProviderJSONValue(raw)
}

func (e *appleMapsExecutor) clock() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func appleMapsStringList(input map[string]any, name string, required bool) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		if required {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
		return "", nil
	}
	var items []any
	switch list := value.(type) {
	case []any:
		items = list
	case []string:
		for _, text := range list {
			items = append(items, text)
		}
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		out = append(out, text)
	}
	if required && len(out) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
	}
	return strings.Join(out, ","), nil
}

func appleMapsListOrString(input map[string]any, name string) (string, error) {
	if value, ok := input[name].(string); ok && strings.TrimSpace(value) != "" {
		return value, nil
	}
	return appleMapsStringList(input, name, false)
}

func appleMapsSearchHints(input map[string]any, query url.Values) error {
	if country, err := appleMapsListOrString(input, "limitToCountries"); err != nil {
		return err
	} else if country != "" {
		query.Set("limitToCountries", country)
	}
	if lang := providers.ProviderOptionalString(input, "lang"); lang != "" {
		query.Set("lang", lang)
	}
	if location := providers.ProviderOptionalString(input, "searchLocation"); location != "" {
		query.Set("searchLocation", location)
	}
	if region := providers.ProviderOptionalString(input, "searchRegion"); region != "" {
		query.Set("searchRegion", region)
	}
	if location := providers.ProviderOptionalString(input, "userLocation"); location != "" {
		query.Set("userLocation", location)
	}
	return nil
}

func appleMapsPlaceFilters(input map[string]any, query url.Values) error {
	for _, field := range []string{
		"includePoiCategories", "excludePoiCategories", "resultTypeFilter",
		"includeAddressCategories", "excludeAddressCategories",
	} {
		value, err := appleMapsListOrString(input, field)
		if err != nil {
			return err
		}
		if value != "" {
			query.Set(field, value)
		}
	}
	if value := providers.ProviderOptionalString(input, "searchRegionPriority"); value != "" {
		query.Set("searchRegionPriority", value)
	}
	return nil
}

func appleMapsValidatePlaceFilters(input map[string]any) error {
	include, err := appleMapsListOrString(input, "includeAddressCategories")
	if err != nil {
		return err
	}
	exclude, err := appleMapsListOrString(input, "excludeAddressCategories")
	if err != nil {
		return err
	}
	filtersAddresses := include != "" || exclude != ""
	types, err := appleMapsListOrString(input, "resultTypeFilter")
	if err != nil {
		return err
	}
	if filtersAddresses && !strings.Contains(","+types+",", ",address,") {
		return contract.Errorf(contract.ErrInvalidInput, "resultTypeFilter must include address when address categories are filtered.")
	}
	return nil
}

func appleMapsError(raw []byte, status int, fallback string) error {
	var payload struct {
		Message string   `json:"message"`
		Details []string `json:"details"`
		Error   struct {
			Message string   `json:"message"`
			Details []string `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &payload)
	detail := payload.Error.Message
	if detail == "" {
		detail = payload.Message
	}
	details := payload.Error.Details
	if len(details) == 0 {
		details = payload.Details
	}
	if joined := strings.Join(details, "; "); joined != "" {
		if detail != "" {
			detail += ": " + joined
		} else {
			detail = joined
		}
	}
	if detail == "" {
		detail = providers.ProviderJSONErrorMessage(raw, "detail", "description")
	}
	if detail == "" {
		detail = fmt.Sprintf("%s with HTTP %d", fallback, status)
	}
	return providers.ProviderStatusError(status, detail)
}
