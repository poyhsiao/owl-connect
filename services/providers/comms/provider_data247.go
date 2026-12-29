package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const data247APIBaseURL = "https://api.data247.com/v3.0"

type data247Executor struct {
	client  *http.Client
	baseURL string
}

func NewData247Executor() *data247Executor {
	return &data247Executor{client: http.DefaultClient, baseURL: data247APIBaseURL}
}

var data247ActionAPIs = map[string]string{
	"data247.check_balance":    "B",
	"data247.get_carrier_type": "CT",
	"data247.verify_phone":     "VP",
	"data247.check_dnc":        "DC",
	"data247.append_gender":    "AG",
}

func (e *data247Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	api, supported := data247ActionAPIs[req.ActionID]
	if !supported {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Data247", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("api", api)
	switch req.ActionID {
	case "data247.get_carrier_type", "data247.verify_phone", "data247.check_dnc":
		phone, err := providers.ProviderInputString(req.Input, "phone")
		if err != nil {
			return nil, err
		}
		query.Set("phone", phone)
	case "data247.append_gender":
		fname, err := providers.ProviderInputString(req.Input, "fname")
		if err != nil {
			return nil, err
		}
		query.Set("fname", fname)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "?" + query.Encode(),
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
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(http.StatusBadGateway, "Data247 returned a non-object response."), secret)
	}
	response, ok := record["response"].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(http.StatusBadGateway, "Data247 response is missing the response object."), secret)
	}
	responseStatus, _ := response["status"].(string)
	if status >= 400 || status < 200 || responseStatus != "OK" {
		message, _ := response["message"].(string)
		if message == "" {
			message = responseStatus
		}
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = "Data247 request failed."
		}
		code := status
		if responseStatus == "D247_INVALID_API_KEY" || responseStatus == "D247_INVALID_API" || code < 400 {
			code = http.StatusBadRequest
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(code, message), secret)
	}

	message, hasMessage := response["message"].(string)
	if req.ActionID == "data247.check_dnc" {
		phone, _ := response["phone"].(string)
		dnc, _ := response["dnc"].(string)
		if phone == "" || dnc == "" {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Data247 DNC response is incomplete."), secret)
		}
		out := map[string]any{"status": responseStatus, "phone": phone, "dnc": dnc}
		if hasMessage {
			out["message"] = message
		}
		return out, nil
	}
	results, ok := response["results"].([]any)
	if !ok {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(http.StatusBadGateway, "Data247 response is missing results."), secret)
	}

	out := map[string]any{"status": responseStatus, "results": results}
	if hasMessage {
		out["message"] = message
	}
	return out, nil
}
