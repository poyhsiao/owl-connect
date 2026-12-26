package devtools

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	openstatusAPIBaseURL     = "https://api.openstatus.dev"
	openstatusMonitorService = "openstatus.monitor.v1.MonitorService"
)

type openstatusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenstatusExecutor() *openstatusExecutor {
	return &openstatusExecutor{client: http.DefaultClient, baseURL: openstatusAPIBaseURL}
}

func (e *openstatusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenStatus", providers.APIKeyHeader("x-openstatus-key", ""))
	if err != nil {
		return nil, err
	}

	var method string
	var body map[string]any
	switch req.ActionID {
	case "openstatus.list_monitors":
		method = "ListMonitors"
		body = openstatusCompact(map[string]any{"limit": req.Input["limit"], "offset": req.Input["offset"]})
	case "openstatus.get_monitor", "openstatus.get_monitor_status", "openstatus.trigger_monitor", "openstatus.delete_monitor":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method = map[string]string{
			"openstatus.get_monitor": "GetMonitor", "openstatus.get_monitor_status": "GetMonitorStatus",
			"openstatus.trigger_monitor": "TriggerMonitor", "openstatus.delete_monitor": "DeleteMonitor",
		}[req.ActionID]
		body = map[string]any{"id": id}
	case "openstatus.get_monitor_summary":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method = "GetMonitorSummary"
		body = openstatusCompact(map[string]any{
			"id": id, "timeRange": req.Input["timeRange"], "regions": req.Input["regions"],
		})
	case "openstatus.list_http_response_logs":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method = "ListMonitorHTTPResponseLogs"
		body = openstatusCompact(map[string]any{
			"id": id, "fromTimestamp": req.Input["fromTimestamp"], "toTimestamp": req.Input["toTimestamp"],
			"limit": req.Input["limit"], "offset": req.Input["offset"],
		})
	case "openstatus.create_http_monitor":
		method = "CreateHTTPMonitor"
		monitor, err := openstatusMonitorBody(req.Input, false)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"monitor": monitor}
	case "openstatus.update_http_monitor":
		method = "UpdateHTTPMonitor"
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		monitor, err := openstatusMonitorBody(req.Input, true)
		if err != nil {
			return nil, err
		}
		body = map[string]any{"id": id, "monitor": monitor}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + "/rpc/" + openstatusMonitorService + "/" + method
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-openstatus-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("OpenStatus", secret, status, payload), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenStatus returned a non-object response.")
	}

	switch method {
	case "ListMonitors":
		return map[string]any{
			"httpMonitors": openstatusArray(record["httpMonitors"]),
			"tcpMonitors":  openstatusArray(record["tcpMonitors"]),
			"dnsMonitors":  openstatusArray(record["dnsMonitors"]),
			"totalSize":    openstatusInt(record["totalSize"]),
		}, nil
	case "GetMonitor", "CreateHTTPMonitor", "UpdateHTTPMonitor":
		monitor, ok := record["monitor"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenStatus monitor is missing.")
		}
		return map[string]any{"monitor": monitor}, nil
	case "GetMonitorStatus":
		id, _ := record["id"].(string)
		if id == "" {
			id, _ = req.Input["id"].(string)
		}
		return map[string]any{"id": id, "regions": openstatusArray(record["regions"])}, nil
	case "GetMonitorSummary":
		return map[string]any{"summary": record}, nil
	case "ListMonitorHTTPResponseLogs":
		pagination, _ := record["pagination"].(map[string]any)
		return map[string]any{"logs": openstatusArray(record["logs"]), "pagination": pagination}, nil
	case "TriggerMonitor", "DeleteMonitor":
		return map[string]any{"success": record["success"] == true}, nil
	}

	return record, nil
}

func openstatusCompact(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}

	return body
}

func openstatusMonitorBody(input map[string]any, partial bool) (map[string]any, error) {
	monitor := openstatusCompact(map[string]any{
		"name": reqStringOrNil(input["name"]), "url": reqStringOrNil(input["url"]),
		"periodicity": reqStringOrNil(input["periodicity"]), "method": reqStringOrNil(input["method"]),
		"body": reqStringOrNil(input["body"]), "timeout": input["timeout"], "degradedAt": input["degradedAt"],
		"retry": input["retry"], "followRedirects": input["followRedirects"],
		"headers":              openstatusArrayOrNil(input["headers"]),
		"statusCodeAssertions": openstatusArrayOrNil(input["statusCodeAssertions"]),
		"bodyAssertions":       openstatusArrayOrNil(input["bodyAssertions"]),
		"headerAssertions":     openstatusArrayOrNil(input["headerAssertions"]),
		"description":          reqStringOrNil(input["description"]), "active": input["active"], "public": input["public"],
		"regions": openstatusArrayOrNil(input["regions"]), "openTelemetry": input["openTelemetry"],
	})
	if !partial {
		for _, key := range []string{"name", "url", "periodicity"} {
			if _, err := providers.ProviderInputString(input, key); err != nil {
				return nil, err
			}
		}
	}

	return monitor, nil
}

func reqStringOrNil(value any) any {
	text, ok := value.(string)
	if !ok || text == "" {
		return nil
	}

	return text
}

func openstatusArray(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}

	return items
}

func openstatusArrayOrNil(value any) any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}

	return items
}

func openstatusInt(value any) int {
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
