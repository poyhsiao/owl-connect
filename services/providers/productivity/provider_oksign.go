package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const oksignDefaultBaseURL = "https://www.oksign.be"

type oksignExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOksignExecutor() *oksignExecutor {
	return &oksignExecutor{client: http.DefaultClient}
}

var oksignPaths = map[string]string{
	"oksign.get_credits":           "/services/rest/v1/credits/retrieve",
	"oksign.list_active_documents": "/services/rest/v1/documents/active",
	"oksign.get_document_metadata": "/services/rest/v2/metadata/retrieve",
	"oksign.get_linked_document":   "/services/rest/v1/linkedlist/retrieve",
	"oksign.list_users":            "/services/rest/v1/users/retrieve",
}

func (e *oksignExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := oksignPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey              string `json:"apiKey"`
		AuthorizationToken  string `json:"authorizationToken"`
		OrganizationalToken string `json:"organizationalToken"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OKSign Connection credential must be JSON with apiKey, authorizationToken and organizationalToken.")
	}
	parts := []string{strings.TrimSpace(credential.APIKey), strings.TrimSpace(credential.AuthorizationToken), strings.TrimSpace(credential.OrganizationalToken)}
	for _, part := range parts {
		if part == "" || strings.Contains(part, ";") {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OKSign Connection needs semicolon-free apiKey, authorizationToken and organizationalToken.")
		}
	}
	authorization := strings.Join(parts, ";")
	secrets := append(parts, authorization)

	headers := map[string]string{"x-oksign-authorization": authorization}
	if req.ActionID == "oksign.get_document_metadata" || req.ActionID == "oksign.get_linked_document" {
		docID, err := providers.ProviderInputString(req.Input, "docId")
		if err != nil {
			return nil, err
		}
		headers["x-oksign-docid"] = docID
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = oksignDefaultBaseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	object, err := providers.ProviderJSONObject(raw, "OKSign")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := oksignErrorMessage(object)
		if message == "" {
			message = "OKSign request failed."
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secrets...)
	}
	if req.ActionID == "oksign.get_credits" {
		return oksignNormalizeCredits(object, secrets...)
	}
	if statusText := providers.ProviderOptionalString(object, "status"); statusText != "" && statusText != "OK" {
		message := oksignErrorMessage(object)
		if message == "" {
			message = "OKSign request failed."
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrInvalidInput, "%s", message), secrets...)
	}
	reason := object["reason"]
	if req.ActionID == "oksign.get_linked_document" && reason == "" {
		return map[string]any{"document": nil}, nil
	}
	if req.ActionID == "oksign.get_document_metadata" || req.ActionID == "oksign.get_linked_document" {
		document, ok := reason.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign document reason must be an object."), secrets...)
		}
		return map[string]any{"document": document}, nil
	}
	items, ok := reason.([]any)
	if !ok {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign reason must be an array."), secrets...)
	}
	key := "documents"
	if req.ActionID == "oksign.list_users" {
		key = "users"
	}
	return map[string]any{key: items}, nil
}

func oksignNormalizeCredits(object map[string]any, secrets ...string) (any, error) {
	if _, ok := object["account_size"].(float64); !ok {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign account_size must be an integer."), secrets...)
	}
	if _, ok := object["max_account_size"].(float64); !ok {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign max_account_size must be an integer."), secrets...)
	}
	if _, ok := object["quantity"].(float64); !ok {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign quantity must be an integer."), secrets...)
	}
	if _, ok := object["paid"].(bool); !ok {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign paid must be a boolean."), secrets...)
	}
	subscription := providers.ProviderOptionalString(object, "subscription")
	validUntil := providers.ProviderOptionalString(object, "validuntil")
	if subscription == "" || validUntil == "" {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "OKSign credits response is missing subscription or validuntil."), secrets...)
	}
	return map[string]any{
		"accountSize":    object["account_size"],
		"maxAccountSize": object["max_account_size"],
		"paid":           object["paid"],
		"quantity":       object["quantity"],
		"subscription":   subscription,
		"validUntil":     validUntil,
	}, nil
}

func oksignErrorMessage(object map[string]any) string {
	switch reason := object["reason"].(type) {
	case string:
		if strings.TrimSpace(reason) != "" {
			return strings.TrimSpace(reason)
		}
	case []any:
		for _, item := range reason {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return providers.ProviderOptionalString(object, "message")
}
