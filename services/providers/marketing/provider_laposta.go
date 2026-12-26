package marketing

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lapostaAPIBaseURL = "https://api.laposta.nl"

// lapostaExecutor implements the Laposta list and member actions.
type lapostaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLapostaExecutor() *lapostaExecutor {
	return &lapostaExecutor{client: http.DefaultClient, baseURL: lapostaAPIBaseURL}
}

func (e *lapostaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Laposta", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	derived := base64.StdEncoding.EncodeToString([]byte(secret + ":"))
	input := req.Input

	var method, path, resource, queryKey string
	var formBody url.Values
	query := url.Values{}

	switch req.ActionID {
	case "laposta.list_lists":
		path, resource, queryKey = "/v2/list", "list", "lists"
	case "laposta.get_list":
		var id string
		id, err = providers.ProviderInputString(input, "list_id")
		path, resource = "/v2/list/"+providers.JSEncode(id), "list"
	case "laposta.create_list":
		method, path, resource = http.MethodPost, "/v2/list", "list"
		if name, ok := input["name"].(string); !ok || strings.TrimSpace(name) == "" {
			err = contract.Errorf(contract.ErrInvalidInput, "name is required.")
		} else {
			formBody = lapostaForm(input, "list_id")
		}
	case "laposta.update_list":
		var id string
		id, err = providers.ProviderInputString(input, "list_id")
		if err == nil {
			err = lapostaRequireUpdate(input, []string{"list_id"})
		}
		method, path, resource = http.MethodPost, "/v2/list/"+providers.JSEncode(id), "list"
		if err == nil {
			formBody = lapostaForm(input, "list_id")
		}
	case "laposta.list_members":
		var listID string
		listID, err = providers.ProviderInputString(input, "list_id")
		path, resource, queryKey = "/v2/member", "member", "members"
		query.Set("list_id", listID)
		if state := providers.ProviderOptionalString(input, "state"); state != "" {
			query.Set("state", state)
		}
	case "laposta.get_member":
		var listID, memberID string
		listID, err = providers.ProviderInputString(input, "list_id")
		if err == nil {
			memberID, err = providers.ProviderInputString(input, "member_id")
		}
		path, resource = "/v2/member/"+lapostaEncodeMemberID(memberID), "member"
		query.Set("list_id", listID)
	case "laposta.create_member":
		method, path, resource = http.MethodPost, "/v2/member", "member"
		for _, field := range []string{"list_id", "ip", "email"} {
			if _, e := providers.ProviderInputString(input, field); e != nil {
				err = e
				break
			}
		}
		if err == nil {
			formBody = lapostaForm(input, "member_id")
		}
	case "laposta.update_member":
		var memberID string
		_, err = providers.ProviderInputString(input, "list_id")
		if err == nil {
			memberID, err = providers.ProviderInputString(input, "member_id")
		}
		if err == nil {
			err = lapostaRequireUpdate(input, []string{"list_id", "member_id"})
		}
		method, path, resource = http.MethodPost, "/v2/member/"+lapostaEncodeMemberID(memberID), "member"
		if err == nil {
			formBody = lapostaForm(input, "member_id")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}
	if method == "" {
		method = http.MethodGet
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if formBody != nil {
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Form: formBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, lapostaRedact(providers.ProviderUpstreamError(raw, status, secret, "Laposta"), secret, derived)
	}

	payload, err := providers.ProviderJSONObject(raw, "Laposta response")
	if err != nil {
		return nil, lapostaRedact(err, secret, derived)
	}
	if queryKey != "" {
		items, ok := payload["data"].([]any)
		if !ok {
			return nil, lapostaRedact(contract.Errorf(contract.ErrProviderRequest, "Laposta collection response must contain data."), secret, derived)
		}
		resources := make([]any, 0, len(items))
		for _, item := range items {
			wrapper, ok := item.(map[string]any)
			if !ok {
				return nil, lapostaRedact(contract.Errorf(contract.ErrProviderRequest, "Laposta %s wrapper must be an object.", resource), secret, derived)
			}
			value, ok := wrapper[resource].(map[string]any)
			if !ok {
				return nil, lapostaRedact(contract.Errorf(contract.ErrProviderRequest, "Laposta %s must be an object.", resource), secret, derived)
			}
			resources = append(resources, value)
		}
		return map[string]any{queryKey: resources}, nil
	}
	value, ok := payload[resource].(map[string]any)
	if !ok {
		return nil, lapostaRedact(contract.Errorf(contract.ErrProviderRequest, "Laposta %s must be an object.", resource), secret, derived)
	}
	return map[string]any{resource: value}, nil
}

func lapostaRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}
	return err
}

func lapostaRequireUpdate(input map[string]any, excluded []string) error {
	skip := make(map[string]bool, len(excluded))
	for _, key := range excluded {
		skip[key] = true
	}
	for key, value := range input {
		if !skip[key] && value != nil {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "At least one field must be provided for update.")
}

func lapostaEncodeMemberID(value string) string {
	return strings.ReplaceAll(providers.JSEncode(value), "%2B", "%252B")
}

func lapostaForm(input map[string]any, excluded string) url.Values {
	form := url.Values{}
	for key, value := range input {
		if key == excluded || value == nil {
			continue
		}
		lapostaAppendForm(form, key, value)
	}
	return form
}

func lapostaAppendForm(form url.Values, key string, value any) {
	switch typed := value.(type) {
	case []any:
		if len(typed) == 0 {
			form.Set(key, "")
			return
		}
		for _, item := range typed {
			lapostaAppendForm(form, key+"[]", item)
		}
	case map[string]any:
		for childKey, childValue := range typed {
			lapostaAppendForm(form, fmt.Sprintf("%s[%s]", key, childKey), childValue)
		}
	default:
		form.Set(key, fmt.Sprint(typed))
	}
}
