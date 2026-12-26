package finance

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ecologiAPIBaseURL = "https://public.ecologi.com"

var ecologiPurchasePaths = map[string]string{
	"ecologi.purchase_trees":               "/impact/trees",
	"ecologi.purchase_local_trees":         "/impact/local-trees",
	"ecologi.purchase_carbon_avoidance":    "/impact/carbon",
	"ecologi.purchase_carbon_removal":      "/impact/carbon-removal",
	"ecologi.purchase_habitat_restoration": "/impact/habitat-restoration",
}

var ecologiReportPaths = map[string]string{
	"ecologi.get_tree_totals":                "trees",
	"ecologi.get_carbon_offset_totals":       "carbon-offset",
	"ecologi.get_carbon_removal_totals":      "carbon-removal",
	"ecologi.get_habitat_restoration_totals": "habitat-restoration",
	"ecologi.get_total_impact":               "impact",
}

type ecologiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEcologiExecutor() *ecologiExecutor {
	return &ecologiExecutor{client: http.DefaultClient, baseURL: ecologiAPIBaseURL}
}

func (e *ecologiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if path, ok := ecologiPurchasePaths[req.ActionID]; ok {
		return e.purchase(ctx, req, path)
	}
	if suffix, ok := ecologiReportPaths[req.ActionID]; ok {
		return e.report(ctx, req, suffix)
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Ecologi action %q.", req.ActionID)
}

func (e *ecologiExecutor) purchase(ctx context.Context, req contract.ExecuteRequest, path string) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Ecologi", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	number, ok, err := providers.ProviderOptionalNumber(req.Input, "number")
	if err != nil {
		return nil, err
	}
	if !ok || number <= 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "number must be a positive number.")
	}
	for _, name := range []string{"name", "idempotencyKey"} {
		if value, present := req.Input[name]; present {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be blank.", name)
			}
		}
	}
	if req.ActionID == "ecologi.purchase_carbon_avoidance" {
		minimum := 1.0
		if providers.ProviderOptionalString(req.Input, "units") == "Tonnes" {
			minimum = 0.001
		}
		if number < minimum {
			return nil, contract.Errorf(contract.ErrInvalidInput, "number must be at least %v for carbon avoidance.", minimum)
		}
	}
	if req.ActionID == "ecologi.purchase_habitat_restoration" && math.Abs(number*10-math.Round(number*10)) > 1e-9 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "number must use no more than one decimal place.")
	}
	if req.ActionID == "ecologi.purchase_local_trees" {
		if _, err := providers.ProviderInputString(req.Input, "country"); err != nil {
			return nil, err
		}
	}

	body := map[string]any{"number": number}
	for inputName, field := range map[string]string{
		"country": "country", "units": "units", "name": "name", "recipientEmail": "recipientEmail",
	} {
		if text := providers.ProviderOptionalString(req.Input, inputName); text != "" {
			body[field] = text
		}
	}
	if test, ok, err := providers.ProviderOptionalBool(req.Input, "test"); err != nil {
		return nil, err
	} else if ok {
		body["test"] = test
	}
	headers := map[string]string{"authorization": "Bearer " + apiKey}
	if key := providers.ProviderOptionalString(req.Input, "idempotencyKey"); key != "" {
		headers["Idempotency-Key"] = key
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	return providers.ProviderJSONValue(raw)
}

func (e *ecologiExecutor) report(ctx context.Context, req contract.ExecuteRequest, suffix string) (any, error) {
	username, err := providers.ProviderInputString(req.Input, "username")
	if err != nil {
		return nil, err
	}
	path := "/users/" + providers.JSEncode(username) + "/" + suffix
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: e.baseURL + path,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return providers.ProviderJSONValue(raw)
}

type ecologiProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEcologiProxy() *ecologiProxy {
	return &ecologiProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: ecologiAPIBaseURL,
	}
}

func (p *ecologiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Ecologi", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"authorization": "Bearer " + apiKey}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
