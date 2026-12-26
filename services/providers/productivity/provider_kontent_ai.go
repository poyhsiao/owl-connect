package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kontentAIAPIBaseURL = "https://manage.kontent.ai/v2"

// kontentAIExecutor implements the Kontent.ai Management API read actions.
type kontentAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKontentAIExecutor() *kontentAIExecutor {
	return &kontentAIExecutor{client: http.DefaultClient, baseURL: kontentAIAPIBaseURL}
}

func (e *kontentAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Kontent.ai", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		EnvironmentID string `json:"environmentId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kontent.ai Connection credential must be JSON with environmentId.")
	}
	environmentID := strings.TrimSpace(credential.EnvironmentID)
	if environmentID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kontent.ai Connection credential needs an environmentId.")
	}

	var family, collection, key string
	switch req.ActionID {
	case "kontent_ai.list_content_items":
		family, collection, key = "items", "items", "items"
	case "kontent_ai.get_content_item":
		family, key = "items", "item"
	case "kontent_ai.list_content_types":
		family, collection, key = "types", "types", "types"
	case "kontent_ai.get_content_type":
		family, key = "types", "type"
	case "kontent_ai.list_languages":
		family, collection, key = "languages", "languages", "languages"
	case "kontent_ai.get_language":
		family, key = "languages", "language"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	path := "/projects/" + url.PathEscape(environmentID) + "/" + family
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"content-type":  "application/json",
	}
	if collection != "" {
		if token := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "continuationToken")); token != "" {
			headers["x-continuation"] = token
		}
	} else {
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		identifierType := providers.ProviderOptionalString(req.Input, "identifierType")
		if identifierType == "" {
			identifierType = "id"
		}
		switch identifierType {
		case "id":
			path += "/" + url.PathEscape(identifier)
		case "codename":
			path += "/codename/" + url.PathEscape(identifier)
		case "externalId":
			path += "/external-id/" + url.PathEscape(identifier)
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "identifierType must be id, codename, or externalId.")
		}
	}

	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            strings.TrimRight(e.baseURL, "/") + path,
		Headers:        headers,
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Kontent.ai")
	}
	payload, err := providers.ProviderJSONObject(raw, "Kontent.ai")
	if err != nil {
		return nil, err
	}

	continuation := responseHeaders.Get("x-continuation")
	if continuation == "" {
		continuation = providers.ProviderOptionalString(payload, "continuationToken")
	}
	if collection != "" {
		items, _ := payload[collection].([]any)
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Kontent.ai returned an invalid %s entry.", collection)
			}
			normalized = append(normalized, kontentAINormalize(record, family == "languages"))
		}
		result := map[string]any{key: normalized, "raw": payload}
		if continuation != "" {
			result["continuationToken"] = continuation
		} else {
			result["continuationToken"] = nil
		}
		return result, nil
	}
	return map[string]any{key: kontentAINormalize(payload, family == "languages"), "raw": payload}, nil
}

func kontentAINormalize(record map[string]any, language bool) map[string]any {
	out := map[string]any{
		"id":         providers.ProviderNullableString(record["id"]),
		"name":       providers.ProviderNullableString(record["name"]),
		"codename":   providers.ProviderNullableString(record["codename"]),
		"externalId": providers.ProviderNullableString(record["external_id"]),
		"raw":        record,
	}
	if language {
		out["isActive"] = providers.ProviderNullableBool(record["is_active"])
		out["isDefault"] = providers.ProviderNullableBool(record["is_default"])
	}

	return out
}
