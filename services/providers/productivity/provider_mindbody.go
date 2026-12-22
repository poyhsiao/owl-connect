package productivity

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

const mindbodyBaseURL = "https://api.mindbodyonline.com"

const mindbodyBusinessesPath = "/partnergateway/consumer/activity/v1/businesses"

// mindbodyExecutor implements the Mindbody Business Directory action.
type mindbodyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMindbodyExecutor() *mindbodyExecutor {
	return &mindbodyExecutor{client: http.DefaultClient, baseURL: mindbodyBaseURL}
}

func (e *mindbodyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "mindbody.list_businesses" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Mindbody", providers.APIKeyHeader("API-Key", ""))
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if pageNumber, ok, err := providers.ProviderOptionalInt(req.Input, "pageNumber"); err != nil {
		return nil, err
	} else if ok {
		query.Set("pageNumber", strconv.Itoa(pageNumber))
	}
	if value, ok := req.Input["businessIds"]; ok && value != nil {
		switch ids := value.(type) {
		case []any:
			for _, id := range ids {
				if id == nil || id == "" {
					continue
				}
				query.Add("businessIds", fmt.Sprint(id))
			}
		default:
			if value != "" {
				query.Set("businessIds", fmt.Sprint(value))
			}
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + mindbodyBusinessesPath + "?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := mindbodyPayload(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(mindbodyErrorMessage(payload), auth.HeaderValue)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return mindbodyNormalizeBusinesses(payload)
}

func mindbodyPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func mindbodyNormalizeBusinesses(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mindbody response was not an object.")
	}
	rawBusinesses, ok := record["businesses"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mindbody response did not include a businesses array.")
	}
	businesses := make([]any, 0, len(rawBusinesses))
	for _, item := range rawBusinesses {
		business, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mindbody business payload was not an object.")
		}
		locations := []any{}
		if rawLocations, ok := business["locations"].([]any); ok {
			locations = make([]any, 0, len(rawLocations))
			for _, rawLocation := range rawLocations {
				location, ok := rawLocation.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Mindbody location payload was not an object.")
				}
				locations = append(locations, location)
			}
		}
		normalized := make(map[string]any, len(business)+1)
		for name, value := range business {
			normalized[name] = value
		}
		normalized["locations"] = locations
		businesses = append(businesses, normalized)
	}

	pageCount := any(nil)
	if number, ok := record["pageCount"].(float64); ok {
		pageCount = number
	}

	return map[string]any{"pageCount": pageCount, "businesses": businesses}, nil
}

func mindbodyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "Mindbody request failed."
	}
	var firstError any
	if errorsList, ok := record["errors"].([]any); ok && len(errorsList) > 0 {
		firstError = errorsList[0]
	}
	firstErrorRecord, _ := firstError.(map[string]any)
	for _, candidate := range []any{
		record["message"],
		record["error_description"],
		record["error"],
		record["detail"],
		record["title"],
		firstError,
		firstErrorRecord["message"],
		firstErrorRecord["detail"],
	} {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return "Mindbody request failed."
}
