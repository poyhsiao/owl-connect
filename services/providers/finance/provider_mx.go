package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	mxAPIBaseURL = "https://api.mx.com"
	mxVersion    = "v20250224"
)

var mxActionNames = map[string]bool{
	"mx.create_user": true,
	"mx.delete_user": true,
	"mx.list_users":  true,
	"mx.read_user":   true,
	"mx.update_user": true,
}

type mxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMxExecutor() *mxExecutor {
	return &mxExecutor{client: http.DefaultClient, baseURL: mxAPIBaseURL}
}

func (e *mxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !mxActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var rawCredential struct {
		APIKey   string `json:"apiKey"`
		ClientID string `json:"clientId"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The MX Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &rawCredential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The MX Connection credential must be JSON with apiKey and clientId.")
	}
	apiKey := strings.TrimSpace(rawCredential.APIKey)
	clientID := strings.TrimSpace(rawCredential.ClientID)
	if apiKey == "" || clientID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The MX Connection credential needs apiKey and clientId.")
	}
	basic := base64.StdEncoding.EncodeToString([]byte(clientID + ":" + apiKey))
	secrets := []string{apiKey, clientID + ":" + apiKey, basic}

	method, path := http.MethodGet, "/users"
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "mx.list_users":
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(n))
		}
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "recordsPerPage"); err != nil {
			return nil, err
		} else if ok {
			query.Set("records_per_page", strconv.Itoa(n))
		}
		if value := providers.ProviderOptionalString(req.Input, "id"); value != "" {
			query.Set("id", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "email"); value != "" {
			query.Set("email", value)
		}
		if value, ok := req.Input["isDisabled"].(bool); ok {
			query.Set("is_disabled", strconv.FormatBool(value))
		}
	case "mx.create_user", "mx.update_user":
		patch, err := mxUserPatch(req.Input["user"])
		if err != nil {
			return nil, err
		}
		body = map[string]any{"user": patch}
		method = http.MethodPost
		if req.ActionID == "mx.update_user" {
			id, err := providers.ProviderInputString(req.Input, "userIdentifier")
			if err != nil {
				return nil, err
			}
			method, path = http.MethodPut, "/users/"+providers.JSEncode(id)
		}
	case "mx.read_user", "mx.delete_user":
		id, err := providers.ProviderInputString(req.Input, "userIdentifier")
		if err != nil {
			return nil, err
		}
		path = "/users/" + providers.JSEncode(id)
		if req.ActionID == "mx.delete_user" {
			method = http.MethodDelete
		}
	}

	headers := map[string]string{
		"accept":         "application/vnd.mx.api.v1+json",
		"accept-version": mxVersion,
		"authorization":  "Basic " + basic,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, mxRedact(err, secrets)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, mxRedact(err, secrets)
	}
	if status < 200 || status >= 300 {
		message := mxErrorMessage(payload, status)
		return nil, mxRedact(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, apiKey)), secrets)
	}
	record, _ := payload.(map[string]any)
	switch req.ActionID {
	case "mx.list_users":
		if record == nil {
			return nil, mxRedact(contract.Errorf(contract.ErrProviderRequest, "MX list users response must be an object."), secrets)
		}
		users, ok := record["users"].([]any)
		if !ok {
			return nil, mxRedact(contract.Errorf(contract.ErrProviderRequest, "MX list users response missing users array."), secrets)
		}
		normalized := make([]any, 0, len(users))
		for _, item := range users {
			normalized = append(normalized, mxNormalizeUser(item))
		}
		return map[string]any{"users": normalized, "pagination": mxNormalizePagination(record["pagination"]), "raw": record}, nil
	case "mx.create_user", "mx.read_user", "mx.update_user":
		if record == nil {
			return nil, mxRedact(contract.Errorf(contract.ErrProviderRequest, "MX user response must be an object."), secrets)
		}
		return map[string]any{"user": mxNormalizeUser(record["user"])}, nil
	case "mx.delete_user":
		status := 200
		if len(strings.TrimSpace(string(raw))) == 0 {
			status = 204
		}
		return map[string]any{"deleted": true, "status": status}, nil
	}

	return payload, nil
}

func mxUserPatch(value any) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "user must be an object.")
	}
	patch := map[string]any{}
	for src, dst := range map[string]string{"id": "id", "email": "email", "isDisabled": "is_disabled", "metadata": "metadata"} {
		if v, exists := object[src]; exists && v != nil {
			patch[dst] = v
		}
	}
	if len(patch) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one user field is required.")
	}

	return patch, nil
}

func mxNormalizeUser(value any) map[string]any {
	object, _ := value.(map[string]any)
	if object == nil {
		object = map[string]any{}
	}
	out := map[string]any{"raw": object}
	for _, key := range []string{"guid", "id", "email", "metadata"} {
		out[key] = mxNullableString(object[key])
	}
	if disabled, ok := object["is_disabled"].(bool); ok {
		out["isDisabled"] = disabled
	} else {
		out["isDisabled"] = nil
	}

	return out
}

func mxNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func mxNormalizePagination(value any) map[string]any {
	object, _ := value.(map[string]any)
	out := map[string]any{"raw": value}
	for src, dst := range map[string]string{"current_page": "currentPage", "per_page": "perPage", "total_entries": "totalEntries", "total_pages": "totalPages"} {
		if object != nil {
			if n, ok, err := providers.ProviderOptionalInt(object, src); err == nil && ok {
				out[dst] = n
				continue
			}
		}
		out[dst] = nil
	}

	return out
}

func mxErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if object, ok := payload.(map[string]any); ok {
		if errorObject, ok := object["error"].(map[string]any); ok {
			for _, key := range []string{"message", "type"} {
				if message := providers.ProviderOptionalString(errorObject, key); message != "" {
					return message
				}
			}
		}
		for _, key := range []string{"message", "error"} {
			if message := providers.ProviderOptionalString(object, key); message != "" {
				return message
			}
		}
	}

	return "MX request failed with HTTP " + strconv.Itoa(status)
}

func mxRedact(err error, secrets []string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
		if runtimeErr, ok := err.(*contract.RuntimeError); ok {
			runtimeErr.Message = providers.ProviderRedactKey(runtimeErr.Message, secret)
		}
	}

	return err
}
