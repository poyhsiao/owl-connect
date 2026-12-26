package ai

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const faradayBaseURL = "https://api.faraday.ai/v1"

type faradayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFaradayExecutor() *faradayExecutor {
	return &faradayExecutor{client: http.DefaultClient, baseURL: faradayBaseURL}
}

type faradayRoute struct {
	path    string
	idField string
	key     string
	array   bool
}

var faradayActions = map[string]faradayRoute{
	"faraday.get_current_account": {path: "/accounts/current", key: "account"},
	"faraday.list_accounts":       {path: "/accounts", key: "accounts", array: true},
	"faraday.get_account":         {path: "/accounts/", idField: "account_id", key: "account"},
	"faraday.list_scopes":         {path: "/scopes", key: "scopes", array: true},
	"faraday.get_scope":           {path: "/scopes/", idField: "scope_id", key: "scope"},
	"faraday.list_datasets":       {path: "/datasets", key: "datasets", array: true},
	"faraday.get_dataset":         {path: "/datasets/", idField: "dataset_id", key: "dataset"},
	"faraday.list_traits":         {path: "/traits", key: "traits", array: true},
	"faraday.get_trait":           {path: "/traits/", idField: "trait_id", key: "trait"},
	"faraday.list_targets":        {path: "/targets", key: "targets", array: true},
	"faraday.get_target":          {path: "/targets/", idField: "target_id", key: "target"},
	"faraday.list_usages":         {path: "/usages", key: "usages", array: true},
}

func (e *faradayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := faradayActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Faraday", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := route.path
	if route.idField != "" {
		id, err := providers.ProviderInputString(req.Input, route.idField)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, faradayErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Faraday returned invalid JSON."), secret)
	}
	if route.array {
		if _, ok := value.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Faraday returned an unexpected array payload.")
		}
	}
	return map[string]any{route.key: value, "raw": value}, nil
}

func faradayErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
