package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const esignaturesIoBaseURL = "https://esignatures.com/api"

type esignaturesIoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEsignaturesIoExecutor() *esignaturesIoExecutor {
	return &esignaturesIoExecutor{client: http.DefaultClient, baseURL: esignaturesIoBaseURL}
}

var esignaturesIoActions = map[string]bool{
	"esignatures_io.create_template":      true,
	"esignatures_io.list_templates":       true,
	"esignatures_io.get_template":         true,
	"esignatures_io.get_template_content": true,
	"esignatures_io.create_contract":      true,
	"esignatures_io.get_contract":         true,
	"esignatures_io.get_contract_content": true,
	"esignatures_io.withdraw_contract":    true,
}

func (e *esignaturesIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !esignaturesIoActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "eSignatures.com", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	var body map[string]any

	switch req.ActionID {
	case "esignatures_io.create_template":
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		markdown, err := providers.ProviderInputString(req.Input, "markdown")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/templates"
		body = esignaturesIoCompact(map[string]any{
			"title": title, "markdown": markdown, "labels": req.Input["labels"],
		})
	case "esignatures_io.list_templates":
		path = "/templates"
	case "esignatures_io.get_template", "esignatures_io.get_template_content":
		id, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		path = "/templates/" + providers.JSEncode(id)
		if strings.HasSuffix(req.ActionID, "_content") {
			path += "/content"
		}
	case "esignatures_io.create_contract":
		method, path = http.MethodPost, "/contracts"
		body, err = esignaturesIoContractBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "esignatures_io.get_contract", "esignatures_io.get_contract_content", "esignatures_io.withdraw_contract":
		id, err := providers.ProviderInputString(req.Input, "contractId")
		if err != nil {
			return nil, err
		}
		path = "/contracts/" + providers.JSEncode(id)
		if strings.HasSuffix(req.ActionID, "_content") {
			path += "/content"
		} else if strings.HasPrefix(strings.TrimPrefix(req.ActionID, "esignatures_io."), "withdraw") {
			method, path = http.MethodPost, path+"/withdraw"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, esignaturesIoErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "eSignatures.com returned invalid JSON."), secret)
	}
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{"raw": value}, nil
	}
	output := map[string]any{"raw": object}
	if statusText := providers.ProviderOptionalString(object, "status"); statusText != "" {
		output["status"] = statusText
	}
	return output, nil
}

func esignaturesIoContractBody(input map[string]any) (map[string]any, error) {
	templateID, err := providers.ProviderInputString(input, "templateId")
	if err != nil {
		return nil, err
	}
	signerList, ok := input["signers"].([]any)
	if !ok || len(signerList) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "signers must be a non-empty array.")
	}
	signers := make([]any, 0, len(signerList))
	for index, item := range signerList {
		signer, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d] must be an object.", index)
		}
		name, err := providers.ProviderInputString(signer, "name")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d].name is required.", index)
		}
		signers = append(signers, esignaturesIoCompact(map[string]any{
			"name":  name,
			"email": signer["email"], "mobile": signer["mobile"], "company_name": signer["companyName"],
			"signing_order":                      esignaturesIoStringInt(signer["signingOrder"]),
			"auto_sign":                          esignaturesIoStringYesNo(signer["autoSign"]),
			"signature_request_delivery_methods": signer["signatureRequestDeliveryMethods"],
			"signed_document_delivery_method":    signer["signedDocumentDeliveryMethod"],
			"multi_factor_authentications":       signer["multiFactorAuthentications"],
			"redirect_url":                       signer["redirectUrl"],
		}))
	}

	body := esignaturesIoCompact(map[string]any{
		"template_id": templateID,
		"title":       input["title"], "locale": input["locale"], "metadata": input["metadata"],
		"expires_in_hours":   esignaturesIoStringInt(input["expiresInHours"]),
		"custom_webhook_url": input["customWebhookUrl"], "assigned_user_email": input["assignedUserEmail"],
		"labels": input["labels"], "signers": signers,
		"test":          esignaturesIoStringYesNo(input["test"]),
		"save_as_draft": esignaturesIoStringYesNo(input["saveAsDraft"]),
		"emails":        input["emails"], "custom_branding": input["customBranding"],
	})
	if fields, ok := input["placeholderFields"].([]any); ok {
		mapped := make([]any, 0, len(fields))
		for _, item := range fields {
			if object, ok := item.(map[string]any); ok {
				mapped = append(mapped, esignaturesIoCompact(map[string]any{
					"name": object["name"], "value": object["value"],
				}))
			}
		}
		body["placeholder_fields"] = mapped
	}
	if fields, ok := input["signerFields"].([]any); ok {
		mapped := make([]any, 0, len(fields))
		for _, item := range fields {
			if object, ok := item.(map[string]any); ok {
				mapped = append(mapped, esignaturesIoCompact(map[string]any{
					"name": object["name"], "signer": object["signer"], "value": object["value"],
				}))
			}
		}
		body["signer_fields"] = mapped
	}
	return body, nil
}

func esignaturesIoCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func esignaturesIoStringInt(value any) any {
	if number, ok := providers.ProviderInteger(value); ok {
		return strings.TrimSpace(providers.ProviderStringValue(float64(number)))
	}
	return nil
}

func esignaturesIoStringYesNo(value any) any {
	boolean, ok := value.(bool)
	if !ok {
		return nil
	}
	if boolean {
		return "yes"
	}
	return "no"
}

func esignaturesIoErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	if message := providers.ProviderOptionalString(object, "message"); message != "" {
		return message
	}
	return providers.ProviderOptionalString(object, "error")
}
