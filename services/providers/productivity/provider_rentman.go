package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const rentmanBaseURL = "https://api.rentman.net"

type rentmanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRentmanExecutor() *rentmanExecutor {
	return &rentmanExecutor{client: http.DefaultClient, baseURL: rentmanBaseURL}
}

var rentmanPaths = map[string]string{
	"list_contacts":        "/contacts",
	"get_contact":          "/contacts",
	"list_contact_persons": "/contactpersons",
	"get_contact_person":   "/contactpersons",
	"list_projects":        "/projects",
	"get_project":          "/projects",
	"list_equipment":       "/equipment",
	"get_equipment":        "/equipment",
}

func (e *rentmanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "rentman.")
	path, ok := rentmanPaths[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rentman", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	if strings.HasPrefix(action, "list_") {
		query, err = rentmanListQuery(input)
		if err != nil {
			return nil, err
		}
	} else {
		id, ok, err := providers.ProviderOptionalInt(input, "id")
		if err != nil || !ok || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
		}
		path += "/" + strconv.Itoa(id)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Rentman")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(rentmanStatusError(status, raw), secret)
	}
	if strings.HasPrefix(action, "get_") {
		data, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rentman response data is not an object.")
		}
		return map[string]any{"item": data, "raw": payload}, nil
	}
	items, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rentman response is missing data.")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Rentman response item is not an object.")
		}
	}
	result := map[string]any{
		"items":       items,
		"itemCount":   payload["itemCount"],
		"limit":       payload["limit"],
		"offset":      payload["offset"],
		"nextPageUrl": payload["next_page_url"],
		"raw":         payload,
	}
	if result["nextPageUrl"] == nil {
		result["nextPageUrl"] = nil
	}

	return result, nil
}

func rentmanListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if filters, ok := input["filters"]; ok && filters != nil {
		object, ok := filters.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an object.")
		}
		for key, value := range object {
			text, ok := value.(string)
			if !ok || key == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters must contain string values.")
			}
			query.Set(key, text)
		}
	}
	for _, key := range []string{"fields", "sort", "cursor", "expand"} {
		if value, ok := input[key]; ok && value != nil {
			text, ok := value.(string)
			if !ok || text == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", key)
			}
			query.Set(key, text)
		}
	}
	for _, key := range []string{"limit", "offset"} {
		if err := providers.SetQueryInt(query, input, key); err != nil {
			return nil, err
		}
	}

	return query, nil
}

func rentmanStatusError(status int, raw []byte) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Rentman API request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}

	return providers.ProviderStatusError(status, message)
}
