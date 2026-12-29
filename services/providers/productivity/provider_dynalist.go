package productivity

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dynalistBaseURL = "https://dynalist.io/api/v1"

var dynalistEndpoints = map[string]string{
	"dynalist.list_files": "/file/list", "dynalist.edit_files": "/file/edit",
	"dynalist.read_document": "/doc/read", "dynalist.check_for_updates": "/doc/check_for_updates",
	"dynalist.edit_document": "/doc/edit", "dynalist.add_to_inbox": "/inbox/add",
	"dynalist.get_preference": "/pref/get", "dynalist.set_preference": "/pref/set",
}

// DynalistExecutor implements Dynalist file, document, inbox and preference actions.
type DynalistExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDynalistExecutor() *DynalistExecutor { return &DynalistExecutor{} }

func (e *DynalistExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dynalistBaseURL
}

func (e *DynalistExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DynalistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := dynalistEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dynalist", providers.APIKeyJSONBody("token"))
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range req.Input {
		body[key] = value
	}
	body[auth.BodyName] = auth.BodyValue

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL() + path, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dynalist returned a non-JSON response (HTTP %d)", status)
	}
	code, _ := record["_code"].(string)
	message, _ := record["_msg"].(string)
	if code == "InvalidToken" {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Dynalist API secret token is invalid: %s", message), secret)
	}
	if status < 200 || status >= 300 || code != "OK" {
		detail := fmt.Sprintf("Dynalist %s: %s", code, message)
		if status >= 200 && status < 300 {
			status = http.StatusBadGateway
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, strings.TrimSpace(detail)), secret)
	}

	return record, nil
}
