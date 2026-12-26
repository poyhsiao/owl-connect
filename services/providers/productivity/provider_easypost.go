package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const easypostAPIBaseURL = "https://api.easypost.com/v2"

type easypostExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEasypostExecutor() *easypostExecutor {
	return &easypostExecutor{client: http.DefaultClient, baseURL: easypostAPIBaseURL}
}

func (e *easypostExecutor) request(ctx context.Context, apiKey, method, path string, query url.Values, body any) (map[string]any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{"authorization": authorization},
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
	payload, err := providers.ProviderJSONObject(raw, "EasyPost")
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost returned a non-object JSON response.")
	}

	return payload, nil
}

func (e *easypostExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "EasyPost", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "easypost.create_address":
		address := map[string]any{}
		for key, value := range req.Input {
			switch key {
			case "verify", "verify_strict", "verify_carrier":
				continue
			default:
				address[key] = value
			}
		}
		body = map[string]any{"address": address}
		if verify, ok, err := providers.ProviderOptionalBool(req.Input, "verify"); err != nil {
			return nil, err
		} else if ok && verify {
			body.(map[string]any)["verify"] = true
		}
		if verify, ok, err := providers.ProviderOptionalBool(req.Input, "verify_strict"); err != nil {
			return nil, err
		} else if ok && verify {
			body.(map[string]any)["verify_strict"] = true
		}
		if verify, ok, err := providers.ProviderOptionalBool(req.Input, "verify_carrier"); err != nil {
			return nil, err
		} else if ok {
			body.(map[string]any)["verify_carrier"] = verify
		}
		method, path = http.MethodPost, "/addresses"
		payload, err := e.request(ctx, apiKey, method, path, query, body)
		if err != nil {
			return nil, err
		}
		record, ok := payload["address"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost response is missing address.")
		}

		return map[string]any{"address": record}, nil
	case "easypost.get_address":
		id, err := providers.ProviderInputString(req.Input, "address_id")
		if err != nil {
			return nil, err
		}
		path = "/addresses/" + providers.JSEncode(id)
		payload, err := e.request(ctx, apiKey, http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload["address"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost response is missing address.")
		}

		return map[string]any{"address": record}, nil
	case "easypost.create_tracker":
		if _, err := providers.ProviderInputString(req.Input, "tracking_code"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/trackers", map[string]any{"tracker": req.Input}
	case "easypost.get_tracker":
		id, err := providers.ProviderInputString(req.Input, "tracker_id")
		if err != nil {
			return nil, err
		}
		path = "/trackers/" + providers.JSEncode(id)
	case "easypost.list_trackers":
		path = "/trackers"
		query = url.Values{}
		keys := make([]string, 0, len(req.Input))
		for key := range req.Input {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := req.Input[key]
			if value == nil || value == "" {
				continue
			}
			if key == "tracking_codes" {
				codes, ok := value.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "tracking_codes must be an array of strings.")
				}
				for _, code := range codes {
					text, ok := code.(string)
					if !ok || text == "" {
						return nil, contract.Errorf(contract.ErrInvalidInput, "tracking_codes must contain non-empty strings.")
					}
					query.Add("tracking_codes[]", text)
				}
				continue
			}
			query.Set(key, fmt.Sprint(value))
		}
	case "easypost.list_carrier_types":
		path = "/carrier_types"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown EasyPost action %q.", req.ActionID)
	}

	payload, err := e.request(ctx, apiKey, method, path, query, body)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "easypost.create_tracker":
		record, ok := payload["tracker"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost response is missing tracker.")
		}

		return map[string]any{"tracker": record}, nil
	case "easypost.get_tracker":
		record, ok := payload["tracker"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost response is missing tracker.")
		}

		return map[string]any{"tracker": record}, nil
	case "easypost.list_trackers":
		items, ok := payload["trackers"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost response is missing trackers.")
		}

		return map[string]any{
			"trackers": items,
			"hasMore":  payload["has_more"] == true,
			"raw":      payload,
		}, nil
	case "easypost.list_carrier_types":
		if items, ok := payload["carrier_types"].([]any); ok {
			return map[string]any{"carrierTypes": items}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "EasyPost response is missing carrier_types.")
	}

	return payload, nil
}

type easypostProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEasypostProxy() *easypostProxy {
	return &easypostProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: easypostAPIBaseURL,
	}
}

func (p *easypostProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "EasyPost", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))}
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
