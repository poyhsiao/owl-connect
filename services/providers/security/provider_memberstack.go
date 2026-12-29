package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const memberstackAPIBaseURL = "https://admin.memberstack.com"

type memberstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMemberstackExecutor() *memberstackExecutor {
	return &memberstackExecutor{client: http.DefaultClient, baseURL: memberstackAPIBaseURL}
}

func (e *memberstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "memberstack.list_members", "memberstack.get_member", "memberstack.create_member",
		"memberstack.update_member", "memberstack.delete_member", "memberstack.add_free_plan",
		"memberstack.remove_free_plan", "memberstack.verify_member_token":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Memberstack", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body map[string]any
	emptySuccess := false
	switch req.ActionID {
	case "memberstack.list_members":
		method, path = http.MethodGet, "/members"
		query = url.Values{}
		for _, field := range []string{"after", "first", "limit", "order", "includeJSON"} {
			if text := memberstackScalarString(req.Input[field]); text != "" {
				query.Set(field, text)
			}
		}
		if _, ok := req.Input["first"]; ok {
			query.Del("limit")
		}
	case "memberstack.get_member":
		idOrEmail, err := providers.ProviderInputString(req.Input, "idOrEmail")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/members/"+providers.JSEncode(idOrEmail)
		query = url.Values{}
		if enabled, ok, err := memberstackOptionalBool(req.Input, "includeTeams"); err != nil {
			return nil, err
		} else if ok && enabled {
			query.Set("include", "teams")
		}
	case "memberstack.create_member":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/members"
		body = memberstackCopyFields(req.Input, []string{
			"password", "plans", "customFields", "metaData", "json", "loginRedirect",
		})
		body["email"] = email
	case "memberstack.update_member":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, "/members/"+providers.JSEncode(id)
		body = memberstackCopyFields(req.Input, []string{
			"email", "customFields", "metaData", "json", "loginRedirect", "verified", "profileImage",
		})
	case "memberstack.delete_member":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/members/"+providers.JSEncode(id)
		body = memberstackCopyFields(req.Input, []string{"deleteStripeCustomer", "cancelStripeSubscriptions"})
	case "memberstack.add_free_plan", "memberstack.remove_free_plan":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		planID, err := providers.ProviderInputString(req.Input, "planId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/members/"+providers.JSEncode(id)
		if req.ActionID == "memberstack.add_free_plan" {
			path += "/add-plan"
		} else {
			path += "/remove-plan"
		}
		body = map[string]any{"planId": planID}
		emptySuccess = true
	default:
		token, err := providers.ProviderInputString(req.Input, "token")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/members/verify-token"
		body = map[string]any{"token": token}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, memberstackErrorMessage(raw)), secret)
	}
	if emptySuccess {
		return map[string]any{"success": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Memberstack returned an invalid payload.")
	}
	return object, nil
}

func memberstackErrorMessage(raw []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		for _, key := range []string{"message", "error"} {
			if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Memberstack request failed."
}

func memberstackCopyFields(input map[string]any, fields []string) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			out[field] = value
		}
	}
	return out
}

func memberstackScalarString(value any) string {
	if value == nil {
		return ""
	}
	raw, ok := value.(string)
	if !ok {
		raw = memberstackJSONString(value)
	}
	return raw
}

func memberstackOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func memberstackJSONString(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}
