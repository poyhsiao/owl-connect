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

const raindropAPIBaseURL = "https://api.raindrop.io/rest/v1"

type raindropExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRaindropExecutor() *raindropExecutor {
	return &raindropExecutor{client: http.DefaultClient, baseURL: raindropAPIBaseURL}
}

func (e *raindropExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Raindrop.io", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method, path, query, body, err := raindropRequest(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path + raindropQuery(query),
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "content-type": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(raindropStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if req.ActionID == "raindrop.list_collections" && input["includeChildren"] == true {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raindrop.io returned an invalid collection list.")
		}
		items, ok := record["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raindrop.io returned an invalid collection list.")
		}
		childRaw, childStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     e.baseURL + "/collections/childrens",
			Headers: map[string]string{"Authorization": auth.HeaderValue},
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, secret)
		}
		childPayload, childParseErr := providers.ProviderJSONValue(childRaw)
		if childStatus < 200 || childStatus >= 300 {
			return nil, providers.ProviderRedactError(raindropStatusError(childStatus, childPayload), secret)
		}
		if childParseErr != nil {
			return nil, providers.ProviderRedactError(childParseErr, secret)
		}
		childRecord, ok := childPayload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raindrop.io returned an invalid collection list.")
		}
		childItems, ok := childRecord["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Raindrop.io returned an invalid collection list.")
		}
		return map[string]any{"result": true, "items": append(items, childItems...)}, nil
	}

	return payload, nil
}

func raindropInteger(input map[string]any, name string) (string, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, name)
	if err != nil || !ok || value != float64(int(value)) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
	}

	return strconv.Itoa(int(value)), nil
}

func raindropRequest(action string, input map[string]any) (string, string, url.Values, any, error) {
	query := url.Values{}
	switch action {
	case "raindrop.get_user":
		return http.MethodGet, "/user", query, nil, nil
	case "raindrop.list_collections":
		return http.MethodGet, "/collections", query, nil, nil
	case "raindrop.get_collection", "raindrop.update_collection", "raindrop.delete_collection":
		id, err := raindropInteger(input, "collectionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method := http.MethodGet
		var body any
		switch action {
		case "raindrop.update_collection":
			method, body = http.MethodPut, raindropCollectionBody(input)
		case "raindrop.delete_collection":
			method = http.MethodDelete
		}
		return method, "/collection/" + id, query, body, nil
	case "raindrop.create_collection":
		if _, err := providers.ProviderInputString(input, "title"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/collection", query, raindropCollectionBody(input), nil
	case "raindrop.list_raindrops":
		collectionID := "0"
		if value, ok := input["collectionId"]; ok && value != nil {
			var err error
			collectionID, err = raindropInteger(input, "collectionId")
			if err != nil {
				return "", "", nil, nil, err
			}
		}
		for inputKey, queryKey := range map[string]string{"search": "search", "sort": "sort", "page": "page", "perPage": "perpage", "nested": "nested"} {
			if value, ok := input[inputKey]; ok && value != nil {
				query.Set(queryKey, providers.ProviderStringValue(value))
			}
		}
		return http.MethodGet, "/raindrops/" + collectionID, query, nil, nil
	case "raindrop.get_raindrop", "raindrop.update_raindrop", "raindrop.delete_raindrop":
		id, err := raindropInteger(input, "raindropId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method := http.MethodGet
		var body any
		switch action {
		case "raindrop.update_raindrop":
			method, body = http.MethodPut, raindropRaindropBody(input)
		case "raindrop.delete_raindrop":
			method = http.MethodDelete
		}
		return method, "/raindrop/" + id, query, body, nil
	case "raindrop.create_raindrop":
		if _, err := providers.ProviderInputString(input, "link"); err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodPost, "/raindrop", query, raindropRaindropBody(input), nil
	case "raindrop.list_tags":
		path := "/tags"
		if value, ok := input["collectionId"]; ok && value != nil {
			id, err := raindropInteger(input, "collectionId")
			if err != nil {
				return "", "", nil, nil, err
			}
			path += "/" + id
		}
		return http.MethodGet, path, query, nil, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func raindropCollectionBody(input map[string]any) any {
	body := map[string]any{}
	for _, key := range []string{"title", "view", "sort", "public", "expanded", "cover"} {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}
	if value, ok := input["parentId"]; ok {
		body["parent"] = map[string]any{"$id": value}
	}

	return body
}

func raindropRaindropBody(input map[string]any) any {
	body := map[string]any{}
	for _, key := range []string{"link", "title", "excerpt", "note", "tags", "important", "cover", "type"} {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}
	if value, ok := input["collectionId"]; ok {
		body["collection"] = map[string]any{"$id": value}
	}

	return body
}

func raindropQuery(query url.Values) string {
	if len(query) == 0 {
		return ""
	}

	return "?" + query.Encode()
}

func raindropStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"errorMessage", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
	}
	if message == "" {
		message = "Raindrop.io request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
