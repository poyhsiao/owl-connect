package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type salesmateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSalesmateExecutor() *salesmateExecutor {
	return &salesmateExecutor{client: http.DefaultClient}
}

type salesmateCredential struct {
	APIKey   string `json:"apiKey"`
	LinkName string `json:"linkName"`
}

type salesmateRoute struct {
	method   string
	path     string
	output   string
	idKey    string
	idInt    bool
	body     bool
	custom   bool
	arrayOut bool
	success  bool
}

var salesmateRoutes = map[string]salesmateRoute{
	"salesmate.create_company":   {method: http.MethodPost, path: "/apis/company/v4", output: "company", body: true, custom: true},
	"salesmate.get_company":      {path: "/apis/company/v4/", output: "company", idKey: "companyId", idInt: true},
	"salesmate.create_product":   {method: http.MethodPost, path: "/apis/v1/products", output: "product", body: true},
	"salesmate.delete_product":   {method: http.MethodDelete, path: "/apis/v1/products/", idKey: "productId", idInt: true, success: true},
	"salesmate.list_modules":     {path: "/apis/module/v4/modules/internal_name", output: "modules", arrayOut: true},
	"salesmate.get_active_users": {path: "/apis/core/v4/users?status=active", output: "users", arrayOut: true},
}

func (e *salesmateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := salesmateRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Salesmate Connection has no api_key credential.")
	}
	var credential salesmateCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Salesmate Connection credential must be JSON with an apiKey and linkName.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	linkName := salesmateNormalizeLinkName(credential.LinkName)
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://" + linkName
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idKey != "" {
		if route.idInt {
			id, err := providers.ProviderRequiredInt(input, route.idKey)
			if err != nil {
				return nil, err
			}
			path += strconv.Itoa(id)
		} else {
			id, err := providers.ProviderInputString(input, route.idKey)
			if err != nil {
				return nil, err
			}
			path += url.PathEscape(id)
		}
	}
	call := providers.ProviderCall{
		Method: route.method,
		URL:    baseURL + path,
		Headers: map[string]string{
			"accessToken": secret,
			"x-linkname":  linkName,
		},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body {
		body := map[string]any{}
		for key, value := range input {
			if key == "customFields" || value == nil {
				continue
			}
			body[key] = value
		}
		if custom, ok, err := providers.ProviderOptionalObject(input, "customFields"); err != nil {
			return nil, err
		} else if ok {
			for key, value := range custom {
				body[key] = value
			}
		}
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Salesmate")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Salesmate"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Salesmate"), secret)
	}
	if route.success {
		return map[string]any{"success": salesmateSuccessFlag(payload), "raw": payload}, nil
	}
	if route.arrayOut {
		items := []any{}
		for _, key := range []string{"data", "Data", "users", "modules", "records"} {
			if array, ok := payload[key].([]any); ok {
				items = array
				break
			}
		}
		return map[string]any{route.output: items, "raw": payload}, nil
	}
	result := payload
	for _, key := range []string{"data", "record", "company", "product"} {
		if nested, ok := payload[key].(map[string]any); ok {
			result = nested
			break
		}
	}
	return map[string]any{route.output: result, "raw": payload}, nil
}

func salesmateNormalizeLinkName(value string) string {
	link := strings.ToLower(strings.TrimSpace(value))
	link = strings.TrimPrefix(strings.TrimPrefix(link, "https://"), "http://")
	link = strings.TrimSuffix(link, "/")
	if strings.HasSuffix(link, ".salesmate.io") {
		return link
	}
	return link + ".salesmate.io"
}

func salesmateSuccessFlag(payload map[string]any) bool {
	if flag, ok := payload["success"].(bool); ok {
		return flag
	}
	if flag, ok := payload["status"].(bool); ok {
		return flag
	}
	if text, ok := payload["status"].(string); ok {
		switch strings.ToLower(text) {
		case "success", "ok", "true":
			return true
		}
		return false
	}
	return true
}
