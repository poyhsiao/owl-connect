package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const simplybookMeAPIBaseURL = "https://user-api.simplybook.me"

type simplybookMeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSimplybookMeExecutor() *simplybookMeExecutor {
	return &simplybookMeExecutor{client: http.DefaultClient, baseURL: simplybookMeAPIBaseURL}
}

type simplybookMeCredential struct {
	apiKey       string
	companyLogin string
}

func simplybookMeResolveCredential(credentials string) (simplybookMeCredential, string, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "SimplyBook.me")
	if err != nil {
		return simplybookMeCredential{}, "", err
	}
	var extra struct {
		CompanyLogin string `json:"companyLogin"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return simplybookMeCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The SimplyBook.me Connection credential must be JSON with an apiKey and companyLogin.")
	}
	companyLogin := strings.TrimSpace(extra.CompanyLogin)
	if companyLogin == "" {
		return simplybookMeCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The SimplyBook.me Connection credential needs a companyLogin.")
	}
	return simplybookMeCredential{apiKey: apiKey, companyLogin: companyLogin}, apiKey, nil
}

func (e *simplybookMeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, secret, err := simplybookMeResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(e.baseURL, "/")
	token, err := simplybookMeRPC(ctx, e.client, base+"/login", "getToken", []any{credential.companyLogin, credential.apiKey}, "", "", secret)
	if err != nil {
		return nil, err
	}
	tokenText, ok := token.(string)
	if !ok || tokenText == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me token response is invalid.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var method string
	var params []any
	var transform func(any) (any, error)

	switch req.ActionID {
	case "simplybook_me.get_company_info":
		method, params = "getCompanyInfo", []any{}
		transform = func(result any) (any, error) {
			object, ok := result.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me company info response is invalid.")
			}
			return map[string]any{"company": object}, nil
		}
	case "simplybook_me.list_services", "simplybook_me.list_performers":
		method = "getEventList"
		if req.ActionID == "simplybook_me.list_performers" {
			method = "getUnitList"
		}
		visible := true
		if value, ok, err := providers.OptionalBool(input, "isVisibleOnly"); err != nil {
			return nil, err
		} else if ok {
			visible = value
		}
		methodKey := "services"
		label := "service"
		if req.ActionID == "simplybook_me.list_performers" {
			methodKey, label = "performers", "performer"
		}
		params = []any{visible, true}
		transform = func(result any) (any, error) {
			items, err := simplybookMeObjectList(result, label)
			if err != nil {
				return nil, err
			}
			return map[string]any{methodKey: items}, nil
		}
	case "simplybook_me.get_available_units":
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		dateTime, err := providers.ProviderInputString(input, "dateTime")
		if err != nil {
			return nil, err
		}
		count := 1
		if value, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
			return nil, err
		} else if ok && value > 0 {
			count = value
		}
		method, params = "getAvailableUnits", []any{serviceID, dateTime, count}
		transform = func(result any) (any, error) {
			items, ok := result.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me available units response is invalid.")
			}
			ids := make([]any, 0, len(items))
			for _, item := range items {
				number, ok := item.(float64)
				if !ok || number != float64(int(number)) {
					return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me available units response is invalid.")
				}
				ids = append(ids, number)
			}
			return map[string]any{"performerIds": ids}, nil
		}
	case "simplybook_me.get_start_time_matrix":
		from, err := providers.ProviderInputString(input, "from")
		if err != nil {
			return nil, err
		}
		to, err := providers.ProviderInputString(input, "to")
		if err != nil {
			return nil, err
		}
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return nil, err
		}
		performerID, err := providers.ProviderInputString(input, "performerId")
		if err != nil {
			return nil, err
		}
		count := 1
		if value, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
			return nil, err
		} else if ok && value > 0 {
			count = value
		}
		method, params = "getStartTimeMatrix", []any{from, to, serviceID, performerID, count}
		transform = func(result any) (any, error) {
			object, ok := result.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me start time matrix response is invalid.")
			}
			matrix := map[string]any{}
			for date, value := range object {
				times, ok := value.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me start times response is invalid.")
				}
				list := make([]string, 0, len(times))
				for _, item := range times {
					list = append(list, providers.ProviderStringValue(item))
				}
				matrix[date] = list
			}
			return map[string]any{"timesByDate": matrix}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	result, err := simplybookMeRPC(ctx, e.client, base, method, params, credential.companyLogin, tokenText, secret)
	if err != nil {
		return nil, err
	}
	out, err := transform(result)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func simplybookMeRPC(ctx context.Context, client *http.Client, endpoint, method string, params []any, companyLogin, token, secret string) (any, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params, "id": 1})
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The SimplyBook.me request is invalid.")
	}
	headers := map[string]string{
		"accept":       "application/json",
		"content-type": "application/json",
		"user-agent":   providers.ProviderUserAgent,
	}
	if companyLogin != "" && token != "" {
		headers["X-Company-Login"] = companyLogin
		headers["X-Token"] = token
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: endpoint, Headers: headers, RawBody: string(body),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	envelope, err := providers.ProviderJSONObject(raw, "SimplyBook.me")
	if err != nil {
		if status >= 400 {
			return nil, providers.ProviderUpstreamError(raw, status, secret, "SimplyBook.me")
		}
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		message := ""
		if rpcError, ok := envelope["error"].(map[string]any); ok {
			message, _ = rpcError["message"].(string)
		}
		if message == "" {
			message = providers.ProviderErrorMessage(raw)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if rpcError, ok := envelope["error"].(map[string]any); ok {
		message, _ := rpcError["message"].(string)
		if message == "" {
			message = "SimplyBook.me JSON-RPC request failed"
		}
		code, _ := rpcError["code"].(float64)
		if code == -33001 || code == -33002 {
			return nil, providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}, secret)
		}
		if code == -32602 || code == -32080 || code == -32085 || code == -32001 {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
		return nil, providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}, secret)
	}
	return envelope["result"], nil
}

func simplybookMeObjectList(value any, label string) ([]any, error) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me %s list response is invalid.", label)
			}
		}
		return typed, nil
	case map[string]any:
		items := make([]any, 0, len(typed))
		for _, item := range typed {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me %s list response is invalid.", label)
			}
			items = append(items, item)
		}
		return items, nil
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "SimplyBook.me %s list response is invalid.", label)
	}
}
