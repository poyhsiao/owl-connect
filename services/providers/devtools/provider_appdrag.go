package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const appdragBaseURL = "https://appdrag.com"

const appdragAccept = "application/json, text/plain;q=0.9, */*;q=0.8"

// appdragExecutor implements the AppDrag Cloud Backend function action.
type appdragExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAppdragExecutor() *appdragExecutor {
	return &appdragExecutor{client: http.DefaultClient, baseURL: appdragBaseURL}
}

func (e *appdragExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "appdrag.execute_function" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, err := providers.ResolveAPIKey(req.Credentials, "AppDrag", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue

	folder, err := providers.ProviderInputString(req.Input, "folder")
	if err != nil {
		return nil, err
	}
	functionName, err := providers.ProviderInputString(req.Input, "functionName")
	if err != nil {
		return nil, err
	}
	method, err := appdragMethod(providers.ProviderOptionalString(req.Input, "method"))
	if err != nil {
		return nil, err
	}
	environment, err := appdragEnvironment(providers.ProviderOptionalString(req.Input, "environment"))
	if err != nil {
		return nil, err
	}
	rawResponse := req.Input["rawResponse"] == true

	parameters, err := appdragParameters(req.Input["parameters"], apiKey)
	if err != nil {
		return nil, err
	}
	route, err := appdragRoute(e.baseURL, folder, functionName, environment, method, parameters)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Method: method,
		URL:    route,
		Headers: map[string]string{
			"accept": appdragAccept,
		},
	}
	if method != http.MethodGet {
		call.Body = parameters
	}

	raw, status, err := providers.DoProviderCall(ctx, e.callClient(), call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	body, format, err := appdragResponseBody(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, appdragStatusError(status, body, apiKey)
	}

	safeRoute := appdragRedactedRoute(route, apiKey)
	if rawResponse {
		return map[string]any{
			"successful":     true,
			"rawBody":        body,
			"responseFormat": format,
			"route":          safeRoute,
		}, nil
	}

	wrapped, err := appdragWrappedResponse(body)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"successful":     true,
		"data":           wrapped,
		"responseFormat": format,
		"route":          safeRoute,
	}
	if message := appdragTopLevelError(body); message != "" {
		out["error"] = message
	}

	return out, nil
}

// callClient disables redirects so the APIKey in the body or query is never
// forwarded to a redirect target.
func (e *appdragExecutor) callClient() *http.Client {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	return &noRedirect
}

func appdragRedactedRoute(route, apiKey string) string {
	redacted := providers.ProviderRedactKey(route, apiKey)
	parsed, err := url.Parse(redacted)
	if err != nil {
		return redacted
	}
	query := parsed.Query()
	if !query.Has("APIKey") {
		return redacted
	}
	query.Del("APIKey")
	parsed.RawQuery = query.Encode()

	return parsed.String()
}

func appdragMethod(value string) (string, error) {
	if value == "" {
		return http.MethodPost, nil
	}
	switch method := strings.ToUpper(value); method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return method, nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "method must be GET, POST, PUT, PATCH, or DELETE.")
	}
}

func appdragEnvironment(value string) (string, error) {
	if value == "" {
		return "default", nil
	}
	switch environment := strings.ToLower(value); environment {
	case "default", "dev", "preprod", "prod":
		return environment, nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "environment must be default, dev, preprod, or prod.")
	}
}

func appdragParameters(value any, apiKey string) (map[string]any, error) {
	parameters := map[string]any{}
	if value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "parameters must be an object.")
		}
		for key, item := range record {
			parameters[key] = item
		}
	}
	if existing, ok := parameters["APIKey"].(string); ok && existing != apiKey {
		return nil, contract.Errorf(contract.ErrInvalidInput, "parameters.APIKey must match the connected AppDrag API key.")
	}
	parameters["APIKey"] = apiKey

	return parameters, nil
}

func appdragRoute(baseURL, folder, functionName, environment, method string, parameters map[string]any) (string, error) {
	route, err := url.Parse(strings.TrimRight(baseURL, "/") + "/api/" + url.PathEscape(folder) + "/" + url.PathEscape(functionName))
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "The AppDrag route is invalid.")
	}
	if environment != "default" {
		route.Path = "/" + environment + route.Path
	}
	if method == http.MethodGet {
		query := route.Query()
		for key, value := range parameters {
			appdragAppendQuery(query, key, value)
		}
		route.RawQuery = query.Encode()
	}

	return route.String(), nil
}

func appdragAppendQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		query.Set(key, "null")
	case string:
		query.Set(key, typed)
	case float64:
		query.Set(key, providers.ProviderStringValue(typed))
	case bool:
		query.Set(key, providers.ProviderStringValue(typed))
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return
		}
		query.Set(key, string(encoded))
	}
}

func appdragResponseBody(raw []byte) (any, string, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, "empty", nil
	}
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		return string(raw), "text", nil
	}

	return body, "json", nil
}

func appdragWrappedResponse(body any) (map[string]any, error) {
	record, ok := body.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AppDrag response did not return the expected JSON wrapper.")
	}
	status, statusOK := record["status"]
	_, boolStatus := status.(bool)
	_, stringStatus := status.(string)
	execTime, execTimeOK := record["execTime"].(float64)
	billedTime, billedTimeOK := record["billedTime"].(float64)
	payload, payloadOK := record["payload"]
	if (!boolStatus && !stringStatus) || !statusOK || !execTimeOK || !billedTimeOK || !payloadOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AppDrag response did not include status, execTime, billedTime, and payload.")
	}
	wrapped := map[string]any{
		"status":     status,
		"execTime":   execTime,
		"billedTime": billedTime,
		"payload":    payload,
	}
	if logs, ok := record["logs"]; ok && logs != nil {
		wrapped["logs"] = logs
	}
	if affectedRows := appdragAffectedRows(record["affectedRows"]); affectedRows != nil {
		wrapped["affectedRows"] = affectedRows
	}

	return wrapped, nil
}

func appdragAffectedRows(value any) any {
	switch typed := value.(type) {
	case string, float64:
		return typed
	default:
		return nil
	}
}

func appdragTopLevelError(body any) string {
	record, ok := body.(map[string]any)
	if !ok {
		return ""
	}
	message, _ := record["error"].(string)

	return message
}

func appdragStatusError(status int, body any, secret string) error {
	message := ""
	if record, ok := body.(map[string]any); ok {
		for _, key := range []string{"error", "message", "logs"} {
			if text, ok := record[key].(string); ok && text != "" {
				message = text
				break
			}
		}
	} else if text, ok := body.(string); ok {
		message = text
	}
	if message == "" {
		message = fmt.Sprintf("AppDrag request failed with status %d.", status)
	}
	message = providers.ProviderRedactKey(message, secret)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
