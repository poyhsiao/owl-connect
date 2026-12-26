package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eversignBaseURL = "https://api.eversign.com"

type eversignExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEversignExecutor() *eversignExecutor {
	return &eversignExecutor{client: http.DefaultClient, baseURL: eversignBaseURL}
}

var eversignActions = map[string]bool{
	"eversign.list_businesses":               true,
	"eversign.create_document":               true,
	"eversign.create_document_from_template": true,
	"eversign.get_document":                  true,
	"eversign.list_documents":                true,
	"eversign.list_templates":                true,
	"eversign.send_reminder":                 true,
	"eversign.reassign_signer":               true,
	"eversign.get_audit_log":                 true,
}

func (e *eversignExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !eversignActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Xodo Sign", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	query := url.Values{}
	var body map[string]any
	path := ""
	action := strings.TrimPrefix(req.ActionID, "eversign.")

	switch action {
	case "list_businesses":
		path = "/business"
	case "create_document", "create_document_from_template":
		businessID, err := eversignPositiveInt(req.Input, "businessId")
		if err != nil {
			return nil, err
		}
		query.Set("business_id", businessID)
		method, path = http.MethodPost, "/document"
		if action == "create_document" {
			body, err = eversignCreateDocumentBody(req.Input)
		} else {
			body, err = eversignCreateFromTemplateBody(req.Input)
		}
		if err != nil {
			return nil, err
		}
	case "get_document":
		if _, err := eversignPositiveInt(req.Input, "businessId"); err != nil {
			return nil, err
		}
		hash, err := providers.ProviderInputString(req.Input, "documentHash")
		if err != nil {
			return nil, err
		}
		query.Set("business_id", providers.ProviderStringValue(req.Input["businessId"]))
		query.Set("document_hash", hash)
		path = "/document"
	case "list_documents", "list_templates":
		businessID, err := eversignPositiveInt(req.Input, "businessId")
		if err != nil {
			return nil, err
		}
		query.Set("business_id", businessID)
		query.Set("type", "all")
		if action == "list_templates" {
			query.Set("type", "templates")
		}
		if value := providers.ProviderOptionalString(req.Input, "type"); value != "" {
			query.Set("type", value)
		}
		for _, field := range []string{"limit", "page"} {
			if value := providers.ProviderStringValue(req.Input[field]); value != "" {
				query.Set(field, value)
			}
		}
		path = "/document"
	case "send_reminder":
		businessID, err := eversignPositiveInt(req.Input, "businessId")
		if err != nil {
			return nil, err
		}
		hash, err := providers.ProviderInputString(req.Input, "documentHash")
		if err != nil {
			return nil, err
		}
		signerID, err := eversignPositiveInt(req.Input, "signerId")
		if err != nil {
			return nil, err
		}
		query.Set("business_id", businessID)
		method, path = http.MethodPost, "/send_reminder"
		body = map[string]any{"document_hash": hash, "signer_id": signerID}
	case "reassign_signer":
		businessID, err := eversignPositiveInt(req.Input, "businessId")
		if err != nil {
			return nil, err
		}
		hash, err := providers.ProviderInputString(req.Input, "documentHash")
		if err != nil {
			return nil, err
		}
		signerID, err := eversignPositiveInt(req.Input, "signerId")
		if err != nil {
			return nil, err
		}
		newName, err := providers.ProviderInputString(req.Input, "newSignerName")
		if err != nil {
			return nil, err
		}
		newEmail, err := providers.ProviderInputString(req.Input, "newSignerEmail")
		if err != nil {
			return nil, err
		}
		query.Set("business_id", businessID)
		method, path = http.MethodPost, "/reassign"
		body = eversignCompact(map[string]any{
			"document_hash": hash, "signer_id": signerID, "new_signer_name": newName,
			"new_signer_email": newEmail, "reason": req.Input["reason"],
		})
	case "get_audit_log":
		businessID, err := eversignPositiveInt(req.Input, "businessId")
		if err != nil {
			return nil, err
		}
		hash, err := providers.ProviderInputString(req.Input, "documentHash")
		if err != nil {
			return nil, err
		}
		query.Set("business_id", businessID)
		path = "/document/" + providers.JSEncode(hash) + "/audit_log"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query.Set(auth.QueryName, auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eversignErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Xodo Sign returned invalid JSON."), secret)
	}
	if errText := eversignErrorMessage(raw); errText != "" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", errText), secret)
	}
	return value, nil
}

func eversignPositiveInt(input map[string]any, field string) (string, error) {
	number, ok := providers.ProviderInteger(input[field])
	if !ok || number <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return providers.ProviderStringValue(float64(number)), nil
}

func eversignCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func eversignBoolFlag(value any) any {
	boolean, ok := value.(bool)
	if !ok {
		return nil
	}
	if boolean {
		return 1
	}
	return 0
}

func eversignObjectList(input map[string]any, key string) ([]any, error) {
	items, ok := input[key].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", key)
	}
	return items, nil
}

func eversignRequiredString(object map[string]any, field string) (string, error) {
	text, ok := object[field].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	return strings.TrimSpace(text), nil
}

func eversignOptionalPositiveInt(value any) any {
	number, ok := providers.ProviderInteger(value)
	if !ok || number <= 0 {
		return nil
	}
	return number
}

func eversignCreateDocumentBody(input map[string]any) (map[string]any, error) {
	files, err := eversignObjectList(input, "files")
	if err != nil {
		return nil, err
	}
	mappedFiles := make([]any, 0, len(files))
	for index, item := range files {
		file, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "files[%d] must be an object.", index)
		}
		name, err := eversignRequiredString(file, "name")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "files[%d].name is required.", index)
		}
		mappedFiles = append(mappedFiles, eversignCompact(map[string]any{
			"name": name, "file_url": file["fileUrl"], "file_id": file["fileId"],
		}))
	}
	signers, err := eversignObjectList(input, "signers")
	if err != nil {
		return nil, err
	}
	mappedSigners := make([]any, 0, len(signers))
	for index, item := range signers {
		signer, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d] must be an object.", index)
		}
		id, err := eversignPositiveInt(signer, "id")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d].id must be a positive integer.", index)
		}
		name, err := eversignRequiredString(signer, "name")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d].name is required.", index)
		}
		email, err := eversignRequiredString(signer, "email")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d].email is required.", index)
		}
		mappedSigners = append(mappedSigners, eversignCompact(map[string]any{
			"id": id, "name": name, "email": email, "order": eversignOptionalPositiveInt(signer["order"]),
			"pin": signer["pin"], "message": signer["message"], "language": signer["language"],
		}))
	}
	body := eversignCompact(map[string]any{
		"sandbox": eversignBoolFlag(input["sandbox"]), "is_draft": eversignBoolFlag(input["isDraft"]),
		"title": input["title"], "message": input["message"],
		"use_signer_order":      eversignBoolFlag(input["useSignerOrder"]),
		"reminders":             eversignBoolFlag(input["reminders"]),
		"require_all_signers":   eversignBoolFlag(input["requireAllSigners"]),
		"custom_requester_name": input["customRequesterName"], "custom_requester_email": input["customRequesterEmail"],
		"redirect": input["redirectUrl"], "redirect_decline": input["declineRedirectUrl"], "client": input["client"],
		"expires":                  eversignOptionalPositiveInt(input["expires"]),
		"embedded_signing_enabled": eversignBoolFlag(input["embeddedSigningEnabled"]),
		"flexible_signing":         eversignBoolFlag(input["flexibleSigning"]),
		"use_hidden_tags":          eversignBoolFlag(input["useHiddenTags"]),
		"files":                    mappedFiles, "signers": mappedSigners,
	})
	if recipients, ok := input["recipients"].([]any); ok {
		mapped := make([]any, 0, len(recipients))
		for index, item := range recipients {
			recipient, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients[%d] must be an object.", index)
			}
			name, err := eversignRequiredString(recipient, "name")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients[%d].name is required.", index)
			}
			email, err := eversignRequiredString(recipient, "email")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients[%d].email is required.", index)
			}
			mapped = append(mapped, eversignCompact(map[string]any{
				"name": name, "email": email, "language": recipient["language"],
			}))
		}
		body["recipients"] = mapped
	}
	return body, nil
}

func eversignCreateFromTemplateBody(input map[string]any) (map[string]any, error) {
	templateID, err := providers.ProviderInputString(input, "templateId")
	if err != nil {
		return nil, err
	}
	signers, err := eversignObjectList(input, "signers")
	if err != nil {
		return nil, err
	}
	mappedSigners := make([]any, 0, len(signers))
	for index, item := range signers {
		signer, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d] must be an object.", index)
		}
		role, err := eversignRequiredString(signer, "role")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signers[%d].role is required.", index)
		}
		mappedSigners = append(mappedSigners, eversignCompact(map[string]any{
			"role": role, "name": signer["name"], "email": signer["email"], "pin": signer["pin"],
			"message": signer["message"], "deliver_email": eversignBoolFlag(signer["deliverEmail"]),
			"language": signer["language"],
		}))
	}
	body := eversignCompact(map[string]any{
		"sandbox": eversignBoolFlag(input["sandbox"]), "template_id": templateID,
		"title": input["title"], "message": input["message"],
		"custom_requester_name": input["customRequesterName"], "custom_requester_email": input["customRequesterEmail"],
		"redirect": input["redirectUrl"], "redirect_decline": input["declineRedirectUrl"], "client": input["client"],
		"expires":                  eversignOptionalPositiveInt(input["expires"]),
		"embedded_signing_enabled": eversignBoolFlag(input["embeddedSigningEnabled"]),
		"signers":                  mappedSigners,
	})
	if fields, ok := input["mergeFields"].([]any); ok {
		mapped := make([]any, 0, len(fields))
		for index, item := range fields {
			field, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "mergeFields[%d] must be an object.", index)
			}
			identifier, err := eversignRequiredString(field, "identifier")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "mergeFields[%d].identifier is required.", index)
			}
			value, ok := field["value"].(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "mergeFields[%d].value is required.", index)
			}
			mapped = append(mapped, map[string]any{"identifier": identifier, "value": value})
		}
		body["fields"] = mapped
	}
	return body, nil
}

func eversignErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "error_message"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
