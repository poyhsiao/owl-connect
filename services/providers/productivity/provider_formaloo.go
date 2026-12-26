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

const formalooBaseURL = "https://api.formaloo.me/v3.0"

type formalooCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
}

type formalooExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFormalooExecutor() *formalooExecutor {
	return &formalooExecutor{client: http.DefaultClient, baseURL: formalooBaseURL}
}

func (e *formalooExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential formalooCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Formaloo Connection credential must be JSON with apiKey and apiSecret.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APIKey == "" || credential.APISecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Formaloo Connection credential needs apiKey and apiSecret.")
	}

	var method, path string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "formaloo.list_forms":
		path = "/forms/"
		formalooQuery(query, req.Input, map[string]string{
			"page": "page", "pageSize": "page_size", "search": "search", "category": "category", "tag": "tag", "sortBy": "sort_by",
		})
	case "formaloo.get_form":
		slug, err := providers.ProviderInputString(req.Input, "formSlug")
		if err != nil {
			return nil, err
		}
		path = "/forms/" + providers.JSEncode(slug) + "/"
	case "formaloo.list_rows":
		slug, err := providers.ProviderInputString(req.Input, "formSlug")
		if err != nil {
			return nil, err
		}
		path = "/forms/" + providers.JSEncode(slug) + "/rows/"
		formalooQuery(query, req.Input, map[string]string{
			"page": "page", "pageSize": "page_size", "search": "search", "createdAt": "created_at",
			"updatedAt": "updated_at", "submitNumber": "submit_number", "tags": "tags",
			"trackingCode": "tracking_code", "sortBy": "sort_by",
		})
	case "formaloo.get_row":
		slug, err := providers.ProviderInputString(req.Input, "rowSlug")
		if err != nil {
			return nil, err
		}
		path = "/rows/" + providers.JSEncode(slug) + "/"
	case "formaloo.create_row":
		slug, err := providers.ProviderInputString(req.Input, "formSlug")
		if err != nil {
			return nil, err
		}
		values, ok := req.Input["values"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "values must be an object.")
		}
		method, path = http.MethodPost, "/forms/"+providers.JSEncode(slug)+"/rows/"
		body = formalooRowBody(values, req.Input, []string{"rowTags", "submitByAlias", "language"},
			map[string]string{"rowTags": "row_tags", "submitByAlias": "submit_by_alias"})
	case "formaloo.update_row":
		slug, err := providers.ProviderInputString(req.Input, "rowSlug")
		if err != nil {
			return nil, err
		}
		values, _ := req.Input["values"].(map[string]any)
		method, path = http.MethodPatch, "/rows/"+providers.JSEncode(slug)+"/"
		out := map[string]any{}
		for key, value := range values {
			out[key] = value
		}
		if value := req.Input["rowTags"]; value != nil {
			out["row_tags"] = value
		}
		if value := req.Input["status"]; value != nil {
			out["status"] = value
		}
		body = out
	case "formaloo.delete_row":
		slug, err := providers.ProviderInputString(req.Input, "rowSlug")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/rows/"+providers.JSEncode(slug)+"/"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if req.ActionID == "formaloo.list_forms" || req.ActionID == "formaloo.list_rows" {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil || (ok && value < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil || (ok && value < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be a positive integer.")
		}
	}

	token, err := e.authorizationToken(ctx, credential)
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": "JWT " + token, "x-api-key": credential.APIKey},
		Body:    body,
	})
	if err != nil {
		return nil, formalooRedactError(err, credential, token)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := formalooErrorMessage(payload)
		if message == "" {
			message = "formaloo request failed (" + strconv.Itoa(status) + ")"
		}
		return nil, providers.ProviderStatusError(status, formalooRedact(message, credential, token))
	}
	if decodeErr != nil {
		return nil, formalooRedactError(decodeErr, credential, token)
	}

	switch req.ActionID {
	case "formaloo.list_forms", "formaloo.list_rows":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "formaloo returned an invalid page response.")
		}
		key := "forms"
		if req.ActionID == "formaloo.list_rows" {
			key = "rows"
		}
		out := map[string]any{
			"count":       object["count"],
			"next":        object["next"],
			"previous":    object["previous"],
			"pageSize":    object["page_size"],
			"pageCount":   object["page_count"],
			"currentPage": object["current_page"],
			key:           object[key],
		}
		return out, nil
	case "formaloo.get_form":
		return map[string]any{"form": payload}, nil
	case "formaloo.get_row", "formaloo.create_row", "formaloo.update_row":
		return map[string]any{"row": payload}, nil
	default:
		return payload, nil
	}
}

func (e *formalooExecutor) authorizationToken(ctx context.Context, credential formalooCredential) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + "/oauth2/authorization-token/",
		Headers: map[string]string{
			"Authorization": "Basic " + credential.APISecret,
			"x-api-key":     credential.APIKey,
		},
		Body: map[string]any{"grant_type": "client_credentials"},
	})
	if err != nil {
		return "", formalooRedactError(err, credential, "")
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := formalooErrorMessage(payload)
		if message == "" {
			message = "formaloo token request failed (" + strconv.Itoa(status) + ")"
		}
		return "", providers.ProviderStatusError(status, formalooRedact(message, credential, ""))
	}
	if decodeErr != nil {
		return "", formalooRedactError(decodeErr, credential, "")
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "formaloo returned an invalid authorization token response.")
	}
	token, ok := object["authorization_token"].(string)
	if !ok || strings.TrimSpace(token) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "formaloo returned no authorization token.")
	}

	return token, nil
}

func formalooQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, target := range fields {
		if value := input[key]; value != nil {
			query.Set(target, fmt.Sprint(value))
		}
	}
}

func formalooRowBody(values, input map[string]any, keys []string, aliases map[string]string) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		out[key] = value
	}
	for _, key := range keys {
		if value := input[key]; value != nil {
			target := key
			if alias, ok := aliases[key]; ok {
				target = alias
			}
			out[target] = value
		}
	}

	return out
}

func formalooErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "detail", "error"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}

func formalooRedact(message string, credential formalooCredential, token string) string {
	for _, secret := range []string{credential.APIKey, credential.APISecret, token} {
		message = providers.ProviderRedactKey(message, secret)
	}

	return message
}

func formalooRedactError(err error, credential formalooCredential, token string) error {
	message := formalooRedact(err.Error(), credential, token)
	if message == err.Error() {
		return err
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}
