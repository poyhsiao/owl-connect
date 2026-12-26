package devtools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const komariRPCPath = "/api/rpc2"

type komariOperation struct {
	name        string
	rpcMethod   string
	resultMode  string
	resultKey   string
	paramsField string
	stringify   []string
	required    []string
}

// komariOperations maps all 71 upstream actions onto their JSON-RPC 2.0 methods.
var komariOperations = []komariOperation{
	{"get_current_user", "public:getMe", "", "", "", nil, nil},
	{"list_nodes", "public:getNodesInformation", "safe_nodes", "", "", nil, nil},
	{"get_public_settings", "public:getPublicSettings", "", "", "", nil, nil},
	{"get_version", "public:getVersion", "", "", "", nil, nil},
	{"get_recent_metrics", "public:getClientRecentRecords", "", "records", "", nil, []string{"uuid"}},
	{"get_load_history", "public:getRecordsByUUID", "load_history", "", "", []string{"hours"}, []string{"uuid"}},
	{"get_ping_history", "public:getPingRecords", "ping_history", "", "", []string{"task_id", "hours"}, nil},
	{"list_public_ping_tasks", "public:getPublicPingTasks", "", "tasks", "", nil, nil},
	{"list_public_metric_definitions", "public:listMetricDefinitions", "", "metrics", "", nil, nil},
	{"query_metrics", "public:queryMetrics", "", "", "", nil, []string{"metric_keys"}},
	{"get_ping_metric_stats", "public:getPingMetricStats", "", "", "", nil, nil},
	{"record_visitor_event", "public:recordVisitorEvent", "", "", "", nil, []string{"event"}},
	{"add_client", "admin:addClient", "", "", "", nil, nil},
	{"edit_client", "admin:editClient", "success", "", "", nil, []string{"uuid"}},
	{"remove_client", "admin:removeClient", "success", "", "", nil, []string{"uuid"}},
	{"get_client", "admin:getClient", "safe_admin_node", "client", "", nil, []string{"uuid"}},
	{"list_clients", "admin:listClients", "safe_admin_nodes", "clients", "", nil, nil},
	{"get_client_token", "admin:getClientToken", "", "", "", nil, []string{"uuid"}},
	{"clear_records", "admin:clearRecords", "success", "", "", nil, nil},
	{"get_clipboard", "admin:getClipboard", "", "", "", []string{"id"}, []string{"id"}},
	{"list_clipboard", "admin:listClipboard", "", "entries", "", nil, nil},
	{"create_clipboard", "admin:createClipboard", "", "", "", nil, nil},
	{"update_clipboard", "admin:updateClipboard", "success", "", "", []string{"id"}, []string{"id"}},
	{"delete_clipboard", "admin:deleteClipboard", "success", "", "", []string{"id"}, []string{"id"}},
	{"batch_delete_clipboard", "admin:batchDeleteClipboard", "success", "", "", nil, []string{"ids"}},
	{"get_database_size", "admin:getDatabaseSize", "", "", "", nil, nil},
	{"vacuum_database", "admin:vacuumDatabase", "", "", "", nil, nil},
	{"list_metric_definitions", "admin:listMetricDefinitions", "", "metrics", "", nil, nil},
	{"update_metric_definition", "admin:updateMetricDefinition", "", "", "", nil, []string{"name", "retention_days"}},
	{"get_metric_migration_status", "admin:getMetricMigrationStatus", "", "", "", nil, nil},
	{"start_metric_migration", "admin:startMetricMigration", "", "", "", nil, nil},
	{"cancel_metric_migration", "admin:cancelMetricMigration", "", "", "", nil, nil},
	{"list_sessions", "admin:getSessions", "safe_sessions", "", "", nil, nil},
	{"delete_session", "admin:deleteSession", "success", "", "", nil, []string{"session_id"}},
	{"delete_all_sessions", "admin:deleteAllSessions", "success", "", "", nil, nil},
	{"get_settings", "admin:getSettings", "", "", "", nil, nil},
	{"edit_settings", "admin:editSettings", "success", "", "", nil, nil},
	{"clear_all_records", "admin:clearAllRecords", "success", "", "", nil, nil},
	{"order_clients", "admin:orderClients", "success", "", "", nil, nil},
	{"add_load_notification", "admin:addLoadNotification", "", "", "", nil, []string{"clients", "metric", "threshold", "ratio", "interval"}},
	{"delete_load_notification", "admin:deleteLoadNotification", "success", "", "", nil, []string{"id"}},
	{"edit_load_notification", "admin:editLoadNotification", "success", "", "", nil, nil},
	{"list_load_notifications", "admin:getAllLoadNotifications", "", "notifications", "", nil, nil},
	{"list_offline_notifications", "admin:listOfflineNotifications", "", "notifications", "", nil, nil},
	{"edit_offline_notifications", "admin:editOfflineNotification", "success", "", "notifications", nil, []string{"notifications"}},
	{"enable_offline_notifications", "admin:enableOfflineNotification", "success", "", "clients", nil, []string{"clients"}},
	{"disable_offline_notifications", "admin:disableOfflineNotification", "success", "", "clients", nil, []string{"clients"}},
	{"list_traffic_report_notifications", "admin:listTrafficReportNotifications", "", "notifications", "", nil, nil},
	{"edit_traffic_report_notifications", "admin:editTrafficReportNotifications", "success", "", "notifications", nil, []string{"notifications"}},
	{"enable_traffic_report_notifications", "admin:enableTrafficReportNotifications", "success", "", "clients", nil, []string{"clients"}},
	{"disable_traffic_report_notifications", "admin:disableTrafficReportNotifications", "success", "", "clients", nil, []string{"clients"}},
	{"add_ping_task", "admin:addPingTask", "", "", "", nil, []string{"name", "target", "type", "interval"}},
	{"delete_ping_tasks", "admin:deletePingTask", "success", "", "", nil, []string{"id"}},
	{"edit_ping_tasks", "admin:editPingTask", "success", "", "", nil, []string{"tasks"}},
	{"list_ping_tasks", "admin:getAllPingTasks", "", "tasks", "", nil, nil},
	{"order_ping_tasks", "admin:orderPingTask", "success", "", "", nil, nil},
	{"get_message_sender_provider", "admin:getMessageSenderProvider", "", "data", "", nil, nil},
	{"set_message_sender_provider", "admin:setMessageSenderProvider", "", "", "", nil, []string{"name"}},
	{"get_oidc_provider", "admin:getOidcProvider", "", "data", "", nil, nil},
	{"set_oidc_provider", "admin:setOidcProvider", "", "", "", nil, []string{"name"}},
	{"list_audit_logs", "admin:getLogs", "", "", "", []string{"limit", "page"}, nil},
	{"execute_command", "admin:exec", "", "", "", nil, []string{"command", "clients"}},
	{"test_message_sender", "admin:testSendMessage", "success", "", "", nil, nil},
	{"test_geoip", "admin:testGeoip", "", "", "", nil, nil},
	{"list_execution_tasks", "admin:getTasks", "", "tasks", "", nil, nil},
	{"get_execution_task", "admin:getTaskById", "", "", "", nil, []string{"task_id"}},
	{"list_client_execution_tasks", "admin:getTasksByClientId", "", "tasks", "", nil, []string{"uuid"}},
	{"get_client_task_result", "admin:getSpecificTaskResult", "", "", "", nil, []string{"task_id", "uuid"}},
	{"list_task_results", "admin:getTaskResultsByTaskId", "", "results", "", nil, []string{"task_id"}},
	{"get_terminal_settings", "admin:getXtermjsSettings", "", "", "", nil, nil},
	{"set_terminal_settings", "admin:setXtermjsSettings", "", "", "", nil, nil},
}

var komariSafeNodeFields = []string{
	"uuid", "name", "cpu_name", "virtualization", "arch", "cpu_cores", "cpu_physical_cores",
	"os", "kernel_version", "gpu_name", "region", "public_remark", "mem_total", "swap_total",
	"disk_total", "weight", "group", "tags", "hidden", "traffic_limit", "traffic_limit_type",
	"created_at", "updated_at",
}

var komariSafeAdminNodeFields = append(append([]string{}, komariSafeNodeFields...),
	"ipv4", "ipv6", "remark", "version", "price", "billing_cycle", "auto_renewal",
	"currency", "expired_at",
)

// komariExecutor implements the Komari JSON-RPC 2.0 actions.
type komariExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewKomariExecutor() *komariExecutor {
	return &komariExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *komariExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Komari", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Komari Connection credential must be JSON with baseUrl.")
	}
	baseURL, err := komariBaseURL(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}

	var op *komariOperation
	for i := range komariOperations {
		if "komari."+komariOperations[i].name == req.ActionID {
			op = &komariOperations[i]
			break
		}
	}
	if op == nil {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	for _, field := range op.required {
		value, ok := req.Input[field]
		if !ok || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
			}
		case []any:
			if len(typed) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
			}
		case float64, int, bool, map[string]any:
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}

	if op.name == "delete_session" {
		return e.deleteSession(ctx, auth, secret, baseURL, req.Input)
	}

	params := any(req.Input)
	if op.paramsField != "" {
		params = req.Input[op.paramsField]
	} else if req.Input != nil {
		copied := make(map[string]any, len(req.Input))
		for key, value := range req.Input {
			copied[key] = value
		}
		for _, field := range op.stringify {
			if value, ok := copied[field]; ok {
				copied[field] = komariStringify(value)
			}
		}
		params = copied
	}
	result, err := e.rpc(ctx, auth, secret, baseURL, op.rpcMethod, params)
	if err != nil {
		return nil, err
	}

	return komariShape(op, result, req.Input)
}

func (e *komariExecutor) rpc(ctx context.Context, auth providers.APIKeyAuth, secret, baseURL, method string, params any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    baseURL + komariRPCPath,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"content-type":  "application/json",
		},
		Body: map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Komari")
	}
	envelope, err := providers.ProviderJSONObject(raw, "Komari JSON-RPC response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if errorObject, ok := envelope["error"].(map[string]any); ok {
		message, _ := errorObject["message"].(string)
		if message == "" {
			message = "Komari JSON-RPC request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(komariRPCErrorStatus(errorObject["code"]), message), secret)
	}
	result, ok := envelope["result"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Komari returned a JSON-RPC response without a result.")
	}

	return result, nil
}

func komariRPCErrorStatus(code any) int {
	number, ok := code.(float64)
	if !ok {
		return http.StatusBadGateway
	}
	switch int(number) {
	case -32602:
		return http.StatusBadRequest
	case -32010, -32021, -32045:
		return http.StatusConflict
	case -32011:
		return http.StatusGatewayTimeout
	case -32022:
		return http.StatusBadRequest
	case -32040:
		return http.StatusUnauthorized
	case -32041:
		return http.StatusForbidden
	case -32044:
		return http.StatusNotFound
	case -32050:
		return http.StatusNotImplemented
	case -32051:
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadGateway
	}
}

func komariShape(op *komariOperation, result any, input map[string]any) (any, error) {
	switch op.resultMode {
	case "success":
		return map[string]any{"success": true}, nil
	case "safe_node", "safe_admin_node":
		record, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari client response.")
		}
		fields := komariSafeNodeFields
		if op.resultMode == "safe_admin_node" {
			fields = komariSafeAdminNodeFields
		}
		node := komariPick(record, fields)
		if op.resultKey != "" {
			return map[string]any{op.resultKey: node}, nil
		}
		return node, nil
	case "safe_nodes", "safe_admin_nodes":
		items, ok := result.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari client list response.")
		}
		fields := komariSafeNodeFields
		if op.resultMode == "safe_admin_nodes" {
			fields = komariSafeAdminNodeFields
		}
		nodes := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari client entry.")
			}
			nodes = append(nodes, komariPick(record, fields))
		}
		key := op.resultKey
		if key == "" {
			key = "nodes"
		}
		return map[string]any{key: nodes}, nil
	case "safe_sessions":
		record, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari session list.")
		}
		currentToken, _ := record["current"].(string)
		items, _ := record["data"].([]any)
		sessions := make([]any, 0, len(items))
		var currentID any
		if currentToken != "" {
			currentID = komariSessionID(currentToken)
		}
		for _, item := range items {
			session, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari session entry.")
			}
			token, _ := session["session"].(string)
			summary := map[string]any{"session_id": komariSessionID(token), "current": token != "" && token == currentToken}
			for _, field := range []string{"uuid", "login_method", "latest_online", "expires", "created_at"} {
				if value, ok := session[field]; ok {
					summary[field] = value
				}
			}
			sessions = append(sessions, summary)
		}
		return map[string]any{"current_session_id": currentID, "sessions": sessions}, nil
	case "load_history":
		record, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari load history.")
		}
		out := map[string]any{"count": komariNumber(record["count"]), "records": komariRecords(record["records"])}
		if loadType := providers.ProviderOptionalString(record, "load_type"); loadType != "" {
			out["load_type"] = loadType
		} else if loadType := providers.ProviderOptionalString(input, "load_type"); loadType != "" {
			out["load_type"] = loadType
		}
		if gpu, ok := record["has_gpu_data"].(bool); ok {
			out["has_gpu_data"] = gpu
		}
		if devices, ok := record["gpu_devices"].(map[string]any); ok {
			out["gpu_devices"] = devices
		}
		return out, nil
	case "ping_history":
		record, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari ping history.")
		}
		return map[string]any{
			"count":      komariNumber(record["count"]),
			"records":    komariRecords(record["records"]),
			"basic_info": komariRecords(record["basic_info"]),
			"tasks":      komariRecords(record["tasks"]),
		}, nil
	}
	if op.name == "get_version" {
		record, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari version response.")
		}
		version, _ := record["version"].(string)
		return map[string]any{"version": version, "hash": providers.ProviderNullableString(record["hash"])}, nil
	}
	if op.resultKey != "" {
		return map[string]any{op.resultKey: result}, nil
	}

	return result, nil
}

func (e *komariExecutor) deleteSession(ctx context.Context, auth providers.APIKeyAuth, secret, baseURL string, input map[string]any) (any, error) {
	sessionID, err := providers.ProviderInputString(input, "session_id")
	if err != nil {
		return nil, err
	}
	result, err := e.rpc(ctx, auth, secret, baseURL, "admin:getSessions", map[string]any{})
	if err != nil {
		return nil, err
	}
	record, ok := result.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Komari session list.")
	}
	items, _ := record["data"].([]any)
	for _, item := range items {
		session, ok := item.(map[string]any)
		if !ok {
			continue
		}
		token, _ := session["session"].(string)
		if token != "" && komariSessionID(token) == sessionID {
			if _, err := e.rpc(ctx, auth, secret, baseURL, "admin:deleteSession", map[string]any{"session": token}); err != nil {
				return nil, err
			}
			return map[string]any{"success": true}, nil
		}
	}

	return nil, providers.ProviderStatusError(http.StatusNotFound, "Komari session was not found.")
}

func komariSessionID(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

func komariPick(record map[string]any, fields []string) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		if value, ok := record[field]; ok {
			out[field] = value
		}
	}

	return out
}

func komariRecords(value any) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func komariNumber(value any) float64 {
	number, _ := value.(float64)

	return number
}

func komariStringify(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return fmt.Sprint(typed)
	case int:
		return fmt.Sprint(typed)
	default:
		return ""
	}
}

func komariBaseURL(value string, allowPrivate bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Komari Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Komari Connection baseUrl must be an absolute http or https URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Komari Connection baseUrl must not include credentials.")
	}
	if !allowPrivate {
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Komari Connection baseUrl must use HTTPS.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Komari Connection baseUrl must not target a private address.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/api/rpc2") {
		path = strings.TrimSuffix(path, "/api/rpc2")
	} else if strings.HasSuffix(path, "/api") {
		path = strings.TrimSuffix(path, "/api")
	}

	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host+path, "/"), nil
}
