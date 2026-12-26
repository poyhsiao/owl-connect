package devtools

import (
	"context"
	"encoding/base64"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const passslotAPIBaseURL = "https://api.passslot.com/v1"

type passslotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPassslotExecutor() *passslotExecutor {
	return &passslotExecutor{client: http.DefaultClient, baseURL: passslotAPIBaseURL}
}

func (e *passslotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PassSlot", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	var body any
	wrap := ""
	switch req.ActionID {
	case "passslot.list_templates":
		path = "/templates"
		wrap = "templates"
	case "passslot.list_pass_types":
		path = "/passtypes"
		wrap = "passTypes"
	case "passslot.list_passes":
		path = "/passes"
		if identifier := providers.ProviderOptionalString(input, "passTypeIdentifier"); identifier != "" {
			path += "/" + providers.JSEncode(identifier)
		}
		wrap = "passes"
	case "passslot.create_pass_from_template":
		templateID, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		path = "/templates/" + providers.JSEncode(templateID) + "/pass"
		values, _ := input["values"].(map[string]any)
		if values == nil {
			values = map[string]any{}
		}
		body = values
		wrap = "pass"
	case "passslot.get_pass_url", "passslot.get_pass_values", "passslot.update_pass_values", "passslot.delete_pass":
		identifier, err := providers.ProviderInputString(input, "passTypeIdentifier")
		if err != nil {
			return nil, err
		}
		serial, err := providers.ProviderInputString(input, "serialNumber")
		if err != nil {
			return nil, err
		}
		passPath := "/passes/" + providers.JSEncode(identifier) + "/" + providers.JSEncode(serial)
		switch req.ActionID {
		case "passslot.get_pass_url":
			path = passPath + "/url"
			wrap = "url"
		case "passslot.get_pass_values":
			path = passPath + "/values"
			wrap = "values"
		case "passslot.update_pass_values":
			method = http.MethodPut
			path = passPath + "/values"
			values, ok := input["values"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "values must be an object.")
			}
			body = values
			wrap = "values"
		default:
			method = http.MethodDelete
			path = passPath
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{
		"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(secret+":")),
		"accept":        "application/json",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorMessage(payload)), secret)
	}
	if req.ActionID == "passslot.delete_pass" {
		return map[string]any{"deleted": true, "passTypeIdentifier": input["passTypeIdentifier"], "serialNumber": input["serialNumber"]}, nil
	}
	if wrap == "url" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "PassSlot returned an invalid URL response."), secret)
		}
		return map[string]any{"url": record["url"]}, nil
	}
	if wrap != "" {
		if payload == nil {
			return map[string]any{wrap: []any{}}, nil
		}
		return map[string]any{wrap: payload}, nil
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}

	return map[string]any{"result": payload}, nil
}
