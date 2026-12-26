package marketing

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const magileadsDefaultBaseURL = "https://app.api-magileads.net"

// magileadsExecutor implements the Magileads contact-list actions.
type magileadsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMagileadsExecutor() *magileadsExecutor {
	return &magileadsExecutor{client: http.DefaultClient, baseURL: magileadsDefaultBaseURL}
}

func (e *magileadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Magileads", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "magileads.list_contact_lists":
		method, path = http.MethodGet, "/contact-lists"
	case "magileads.get_contact_list", "magileads.update_contact_list", "magileads.delete_contact_list":
		id, err := magileadsListID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/contact-lists/" + id
		switch req.ActionID {
		case "magileads.get_contact_list":
			method = http.MethodGet
		case "magileads.delete_contact_list":
			method = http.MethodDelete
		default:
			method = http.MethodPut
			body = magileadsContactListBody(req.Input)
		}
	case "magileads.create_contact_list":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/contact-lists", magileadsContactListBody(map[string]any{"name": name, "tags_ids": req.Input["tags_ids"], "folder_id": req.Input["folder_id"], "language": req.Input["language"], "country": req.Input["country"]})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, magileadsErrorMessage(raw, status)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Magileads returned an invalid JSON object.")
	}

	return value, nil
}

func magileadsListID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "contact_list_id")
	if err != nil || !ok || id <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "contact_list_id must be a positive integer.")
	}

	return strconv.Itoa(id), nil
}

func magileadsContactListBody(input map[string]any) map[string]any {
	keys := []string{"name", "tags_ids", "folder_id", "language", "country", "pin"}
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}

	return out
}

func magileadsErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Magileads")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"state_message", "message", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
