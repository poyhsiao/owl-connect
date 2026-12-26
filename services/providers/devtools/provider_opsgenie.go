package devtools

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

const (
	opsgenieUSAPIBaseURL = "https://api.opsgenie.com"
	opsgenieEUAPIBaseURL = "https://api.eu.opsgenie.com"
)

type opsgenieExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpsgenieExecutor() *opsgenieExecutor {
	return &opsgenieExecutor{client: http.DefaultClient, baseURL: opsgenieUSAPIBaseURL}
}

type opsgenieCredential struct {
	APIKey      string `json:"apiKey"`
	Environment string `json:"environment"`
}

func (e *opsgenieExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential opsgenieCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Opsgenie Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if credential.Environment != "" && credential.Environment != "us" && credential.Environment != "eu" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Opsgenie Connection environment must be us or eu.")
	}
	baseURL := e.baseURL
	if e.baseURL == opsgenieUSAPIBaseURL && credential.Environment == "eu" {
		baseURL = opsgenieEUAPIBaseURL
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "opsgenie.get_current_account":
		path = "/v2/account"
	case "opsgenie.list_alerts":
		path = "/v2/alerts"
		for _, key := range []string{"query", "searchIdentifier", "searchIdentifierType", "sort", "order"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		for _, key := range []string{"offset", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
	case "opsgenie.get_alert":
		id, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		path = "/v2/alerts/" + providers.JSEncode(id)
		opsgenieIdentifierQuery(query, req.Input)
	case "opsgenie.create_alert":
		message, err := providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v2/alerts"
		body = opsgenieCompactBody(req.Input)
		body["message"] = message
	case "opsgenie.acknowledge_alert", "opsgenie.close_alert":
		id, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		suffix := "acknowledge"
		if req.ActionID == "opsgenie.close_alert" {
			suffix = "close"
		}
		method, path = http.MethodPost, "/v2/alerts/"+providers.JSEncode(id)+"/"+suffix
		opsgenieIdentifierQuery(query, req.Input)
		body = opsgenieCompactBody(map[string]any{
			"user": req.Input["user"], "source": req.Input["source"], "note": req.Input["note"],
		})
	case "opsgenie.get_request_status":
		id, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		path = "/v2/alerts/requests/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "GenieKey " + apiKey}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "Opsgenie")
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("Opsgenie", apiKey, status, payload), apiKey)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, apiKey)
	}

	switch req.ActionID {
	case "opsgenie.get_current_account":
		account, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Opsgenie account response data is missing.")
		}
		return map[string]any{"account": account}, nil
	case "opsgenie.list_alerts":
		alerts, ok := payload["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Opsgenie alerts response data is missing.")
		}
		requestID, _ := payload["requestId"].(string)
		return map[string]any{"alerts": alerts, "pagination": opsgeniePagination(payload["paging"]), "requestId": requestID}, nil
	case "opsgenie.get_alert":
		alert, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Opsgenie alert response data is missing.")
		}
		requestID, _ := payload["requestId"].(string)
		return map[string]any{"alert": alert, "requestId": requestID}, nil
	default:
		return payload, nil
	}
}

func opsgenieIdentifierQuery(query url.Values, input map[string]any) {
	if value := providers.ProviderOptionalString(input, "identifierType"); value != "" {
		query.Set("identifierType", value)
	}
}

func opsgenieCompactBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func opsgeniePagination(value any) map[string]any {
	paging, _ := value.(map[string]any)
	if paging == nil {
		paging = map[string]any{}
	}
	return map[string]any{
		"offset": opsgenieInt(paging["offset"]), "limit": opsgenieInt(paging["limit"]), "count": opsgenieInt(paging["count"]),
	}
}

func opsgenieInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	}

	return 0
}
