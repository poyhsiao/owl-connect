package devtools

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const (
	datalustAcceptHeader = "application/vnd.datalust.seq.v14+json"
	datalustAPIKeyHeader = "X-Seq-ApiKey"
	datalustCLEFType     = "application/vnd.serilog.clef"
)

type datalustExecutor struct {
	client    *http.Client
	baseURL   string
	serverURL string
	resolve   func(string) ([]net.IP, error)
}

func NewDatalustExecutor() *datalustExecutor {
	return &datalustExecutor{client: http.DefaultClient}
}

var datalustActionNames = map[string]bool{
	"datalust.search_events":      true,
	"datalust.get_event":          true,
	"datalust.execute_query":      true,
	"datalust.ingest_event":       true,
	"datalust.ingest_events":      true,
	"datalust.list_signals":       true,
	"datalust.get_signal":         true,
	"datalust.create_signal":      true,
	"datalust.update_signal":      true,
	"datalust.delete_signal":      true,
	"datalust.list_saved_queries": true,
	"datalust.get_saved_query":    true,
	"datalust.create_saved_query": true,
	"datalust.update_saved_query": true,
	"datalust.delete_saved_query": true,
}

func (e *datalustExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !datalustActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Datalust Seq", providers.APIKeyHeader(datalustAPIKeyHeader, ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Datalust Seq Connection credential must be JSON with an apiKey and baseUrl.")
	}
	base, err := e.validateBaseURL(ctx, credential.BaseURL)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	client := providers.ProviderPolicyClientForContext(ctx, e.client, providers.AllowPrivateNetworkForContext(ctx), e.resolve)
	call := func(method, path string, query url.Values, body any, rawBody, contentType string) (int, []byte, error) {
		target := base + path
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		requestHeaders := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": datalustAcceptHeader}
		if contentType != "" {
			requestHeaders["content-type"] = contentType
		} else if body != nil {
			requestHeaders["content-type"] = "application/json"
		}
		raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method: method, URL: target, Headers: requestHeaders, Body: body, RawBody: rawBody,
		})
		if err != nil {
			return status, raw, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			message := datalustErrorMessage(raw, secret)
			return status, raw, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}

		return status, raw, nil
	}
	callJSON := func(method, path string, query url.Values, body any) (any, error) {
		_, raw, err := call(method, path, query, body, "", "")
		if err != nil {
			return nil, err
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}

		return payload, nil
	}

	input := req.Input
	switch req.ActionID {
	case "datalust.search_events":
		query := datalustQuery(input, "count", "filter", "signal", "startAtId", "afterId", "render", "fromDateUtc", "toDateUtc")
		payload, err := callJSON(http.MethodPost, "/api/events/signal", query, map[string]any{"Variables": input["variables"]})
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		events := make([]any, 0)
		if items, ok := record["Events"].([]any); ok {
			for _, item := range items {
				events = append(events, datalustNormalizeEvent(item))
			}
		}
		return map[string]any{"events": events, "statistics": record["Statistics"], "raw": payload}, nil
	case "datalust.get_event":
		id, err := providers.ProviderInputString(input, "eventId")
		if err != nil {
			return nil, err
		}
		query := datalustQuery(input, "render")
		payload, err := callJSON(http.MethodGet, "/api/events/"+providers.JSEncode(id), query, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"event": datalustNormalizeEvent(payload)}, nil
	case "datalust.execute_query":
		q, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		query := datalustQuery(input, "rangeStartUtc", "rangeEndUtc", "signal", "timeoutMs")
		query.Set("q", q)
		payload, err := callJSON(http.MethodPost, "/api/data", query, map[string]any{"Variables": input["variables"]})
		if err != nil {
			return nil, err
		}
		record := datalustObject(payload)
		arrayOrEmpty := func(key string) []any {
			if items, ok := record[key].([]any); ok {
				return items
			}
			return []any{}
		}
		objectOrEmpty := func(key string) map[string]any {
			if object, ok := record[key].(map[string]any); ok {
				return object
			}
			return map[string]any{}
		}
		return map[string]any{
			"columns": arrayOrEmpty("Columns"), "rows": arrayOrEmpty("Rows"), "slices": arrayOrEmpty("Slices"),
			"series": arrayOrEmpty("Series"), "variables": objectOrEmpty("Variables"), "error": record["Error"],
			"reasons": arrayOrEmpty("Reasons"), "suggestion": record["Suggestion"],
			"statistics": objectOrEmpty("Statistics"), "raw": record,
		}, nil
	case "datalust.ingest_event":
		event, err := datalustBuildCLEF(input, "")
		if err != nil {
			return nil, err
		}
		status, _, err := call(http.MethodPost, "/ingest/clef", nil, event, "", "application/json")
		if err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true, "status": status}, nil
	case "datalust.ingest_events":
		items, ok := input["events"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "events must be a non-empty array.")
		}
		lines := make([]string, 0, len(items))
		for i, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "events[%d] must be an object.", i)
			}
			event, err := datalustBuildCLEF(record, "events["+strconv.Itoa(i)+"]")
			if err != nil {
				return nil, err
			}
			raw, err := json.Marshal(event)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "events[%d] is not JSON serializable.", i)
			}
			lines = append(lines, string(raw))
		}
		status, _, err := call(http.MethodPost, "/ingest/clef", nil, nil, strings.Join(lines, "\n"), datalustCLEFType)
		if err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true, "status": status, "eventCount": len(lines)}, nil
	case "datalust.list_signals":
		payload, err := callJSON(http.MethodGet, "/api/signals", datalustQuery(input, "ownerId", "shared", "partial"), nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq signal list is not an array.")
		}
		signals := make([]any, 0, len(items))
		for _, item := range items {
			signals = append(signals, datalustNormalizeSignal(item))
		}
		return map[string]any{"signals": signals, "raw": items}, nil
	case "datalust.get_signal", "datalust.update_signal", "datalust.delete_signal":
		id, err := providers.ProviderInputString(input, "signalId")
		if err != nil {
			return nil, err
		}
		path := "/api/signals/" + providers.JSEncode(id)
		entity, err := callJSON(http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		record, ok := entity.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq signal response is not an object.")
		}
		switch req.ActionID {
		case "datalust.get_signal":
			query := datalustQuery(input, "partial")
			if len(query) > 0 {
				entity, err = callJSON(http.MethodGet, path, query, nil)
				if err != nil {
					return nil, err
				}
				if updated, ok := entity.(map[string]any); ok {
					record = updated
				}
			}
			return map[string]any{"signal": datalustNormalizeSignal(record)}, nil
		case "datalust.update_signal":
			updated, err := datalustApplySignalChanges(record, input)
			if err != nil {
				return nil, err
			}
			status, _, err := call(http.MethodPut, path, nil, updated, "", "")
			if err != nil {
				return nil, err
			}
			return map[string]any{"updated": true, "status": status}, nil
		default:
			status, _, err := call(http.MethodDelete, path, nil, record, "", "")
			if err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "status": status}, nil
		}
	case "datalust.create_signal":
		template, err := callJSON(http.MethodGet, "/api/signals/template", nil, nil)
		if err != nil {
			return nil, err
		}
		templateObject, ok := template.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq signal template is not an object.")
		}
		entity, err := datalustApplySignalChanges(templateObject, input)
		if err != nil {
			return nil, err
		}
		created, err := callJSON(http.MethodPost, "/api/signals", nil, entity)
		if err != nil {
			return nil, err
		}
		return map[string]any{"signal": datalustNormalizeSignal(created)}, nil
	case "datalust.list_saved_queries":
		payload, err := callJSON(http.MethodGet, "/api/sqlqueries", datalustQuery(input, "ownerId", "shared"), nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq saved query list is not an array.")
		}
		queries := make([]any, 0, len(items))
		for _, item := range items {
			queries = append(queries, datalustNormalizeSavedQuery(item))
		}
		return map[string]any{"savedQueries": queries, "raw": items}, nil
	case "datalust.get_saved_query", "datalust.update_saved_query", "datalust.delete_saved_query":
		id, err := providers.ProviderInputString(input, "queryId")
		if err != nil {
			return nil, err
		}
		path := "/api/sqlqueries/" + providers.JSEncode(id)
		entity, err := callJSON(http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		record, ok := entity.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq saved query response is not an object.")
		}
		switch req.ActionID {
		case "datalust.get_saved_query":
			return map[string]any{"savedQuery": datalustNormalizeSavedQuery(record)}, nil
		case "datalust.update_saved_query":
			updated, err := datalustApplySavedQueryChanges(record, input)
			if err != nil {
				return nil, err
			}
			status, _, err := call(http.MethodPut, path, nil, updated, "", "")
			if err != nil {
				return nil, err
			}
			return map[string]any{"updated": true, "status": status}, nil
		default:
			status, _, err := call(http.MethodDelete, path, nil, record, "", "")
			if err != nil {
				return nil, err
			}
			return map[string]any{"deleted": true, "status": status}, nil
		}
	case "datalust.create_saved_query":
		template, err := callJSON(http.MethodGet, "/api/sqlqueries/template", nil, nil)
		if err != nil {
			return nil, err
		}
		templateObject, ok := template.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq saved query template is not an object.")
		}
		entity, err := datalustApplySavedQueryChanges(templateObject, input)
		if err != nil {
			return nil, err
		}
		created, err := callJSON(http.MethodPost, "/api/sqlqueries", nil, entity)
		if err != nil {
			return nil, err
		}
		return map[string]any{"savedQuery": datalustNormalizeSavedQuery(created)}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

var datalustIdentitySpec = credentials.IdentitySpec{
	Label:     "Datalust Seq",
	Path:      "/api/signals",
	Injection: providers.APIKeyHeader(datalustAPIKeyHeader, ""),
	ErrorMessage: func(raw []byte) string {
		return datalustErrorMessage(raw, "")
	},
	Record: func(payload any) (map[string]any, error) {
		if _, ok := payload.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Seq connection check response is not an array.")
		}
		return map[string]any{}, nil
	},
	AllowMissingIdentity: true,
}

// QueryIdentity checks that the Seq API key has Read permission before a
// Connection is saved or rotated.
func (e *datalustExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	var config struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credential), &config); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Datalust Seq Connection credential must be JSON with an apiKey and baseUrl.")
	}
	base, err := e.validateBaseURL(ctx, config.BaseURL)
	if err != nil {
		return "", err
	}

	return providers.NewIdentityRunner(
		providers.ProviderPolicyClientForContext(ctx, e.client, providers.AllowPrivateNetworkForContext(ctx), e.resolve), base, datalustIdentitySpec,
	).QueryIdentity(ctx, credential)
}

func (e *datalustExecutor) validateBaseURL(ctx context.Context, value string) (string, error) {
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl is required for Datalust Seq connections.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a Seq instance root URL without credentials, query or fragment.")
	}
	if parsed.Scheme != "https" && !(allowPrivate && parsed.Scheme == "http") {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must use HTTPS.")
	}
	if err := providers.CheckProviderTarget(parsed.Hostname(), allowPrivate, e.resolve); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must not target a blocked address.")
	}

	return strings.TrimRight(parsed.String(), "/"), nil
}

func datalustQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		switch typed := input[key].(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		}
	}

	return query
}

func datalustBuildCLEF(input map[string]any, prefix string) (map[string]any, error) {
	field := func(name string) string {
		if prefix != "" {
			return prefix + "." + name
		}
		return name
	}
	timestamp, err := providers.ProviderInputString(input, "timestamp")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field("timestamp"))
	}
	event := make(map[string]any)
	if properties, ok := input["properties"].(map[string]any); ok {
		for key, value := range properties {
			if strings.HasPrefix(key, "@") && !strings.HasPrefix(key, "@@") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not contain reserved CLEF property %s", field("properties"), key)
			}
			event[key] = value
		}
	}
	event["@t"] = timestamp
	for inputKey, clefKey := range map[string]string{
		"message": "@m", "messageTemplate": "@mt", "level": "@l", "exception": "@x", "eventType": "@i",
	} {
		switch value := input[inputKey].(type) {
		case string:
			event[clefKey] = value
		case float64:
			if clefKey == "@i" {
				event[clefKey] = value
			} else {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", field(inputKey))
			}
		case nil:
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a string.", field(inputKey))
		}
	}

	return event, nil
}

func datalustApplySignalChanges(entity, input map[string]any) (map[string]any, error) {
	updated := datalustObject(entity)
	if value, ok := input["title"]; ok {
		text, err := datalustRequiredString(value, "title")
		if err != nil {
			return nil, err
		}
		updated["Title"] = text
	}
	if value, ok := input["description"]; ok {
		if value != nil {
			if _, ok := value.(string); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "description must be a string or null.")
			}
		}
		updated["Description"] = value
	}
	if value, ok := input["filters"]; ok {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an array.")
		}
		filters := make([]any, 0, len(items))
		for i, item := range items {
			record := datalustObject(item)
			filterText, err := datalustRequiredString(record["filter"], "filters["+strconv.Itoa(i)+"].filter")
			if err != nil {
				return nil, err
			}
			filter := map[string]any{"Filter": filterText}
			if v, present := record["description"]; present {
				filter["Description"] = v
			}
			if v, present := record["descriptionIsExcluded"]; present {
				filter["DescriptionIsExcluded"] = v
			}
			if v, present := record["filterNonStrict"]; present {
				filter["FilterNonStrict"] = v
			}
			filters = append(filters, filter)
		}
		updated["Filters"] = filters
	}
	if value, ok := input["columns"]; ok {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "columns must be an array.")
		}
		columns := make([]any, 0, len(items))
		for i, item := range items {
			expression, err := datalustRequiredString(datalustObject(item)["expression"], "columns["+strconv.Itoa(i)+"].expression")
			if err != nil {
				return nil, err
			}
			columns = append(columns, map[string]any{"Expression": expression})
		}
		updated["Columns"] = columns
	}
	for inputKey, outputKey := range map[string]string{"isProtected": "IsProtected", "isIndexSuppressed": "IsIndexSuppressed"} {
		if value, ok := input[inputKey]; ok {
			flag, ok := value.(bool)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", inputKey)
			}
			updated[outputKey] = flag
		}
	}
	if value, ok := input["grouping"]; ok {
		grouping, err := datalustRequiredString(value, "grouping")
		if err != nil {
			return nil, err
		}
		if grouping != "Inferred" && grouping != "Explicit" && grouping != "None" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "grouping must be one of Inferred, Explicit, None.")
		}
		updated["Grouping"] = grouping
	}
	if value, ok := input["explicitGroupName"]; ok {
		if value != nil {
			if _, ok := value.(string); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "explicitGroupName must be a string or null.")
			}
		}
		updated["ExplicitGroupName"] = value
	}
	if value, ok := input["ownerId"]; ok {
		if value != nil {
			text, err := datalustRequiredString(value, "ownerId")
			if err != nil {
				return nil, err
			}
			updated["OwnerId"] = text
		} else {
			updated["OwnerId"] = nil
		}
	}

	return updated, nil
}

func datalustApplySavedQueryChanges(entity, input map[string]any) (map[string]any, error) {
	updated := datalustObject(entity)
	if value, ok := input["title"]; ok {
		text, err := datalustRequiredString(value, "title")
		if err != nil {
			return nil, err
		}
		updated["Title"] = text
	}
	if value, ok := input["description"]; ok {
		if value != nil {
			if _, ok := value.(string); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "description must be a string or null.")
			}
		}
		updated["Description"] = value
	}
	if value, ok := input["sql"]; ok {
		text, ok := value.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sql must be a string.")
		}
		updated["Sql"] = text
	}
	if value, ok := input["isProtected"]; ok {
		flag, ok := value.(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "isProtected must be a boolean.")
		}
		updated["IsProtected"] = flag
	}
	if value, ok := input["ownerId"]; ok {
		if value == nil {
			updated["OwnerId"] = nil
		} else {
			text, err := datalustRequiredString(value, "ownerId")
			if err != nil {
				return nil, err
			}
			updated["OwnerId"] = text
		}
	}

	return updated, nil
}

func datalustNormalizeEvent(value any) map[string]any {
	record := datalustObject(value)
	properties := make([]any, 0)
	if items, ok := record["Properties"].([]any); ok {
		for _, item := range items {
			property := datalustObject(item)
			properties = append(properties, map[string]any{"name": property["Name"], "value": property["Value"]})
		}
	}
	out := map[string]any{
		"id": record["Id"], "timestamp": record["Timestamp"], "start": record["Start"],
		"properties": properties, "eventType": record["EventType"], "level": record["Level"],
		"exception": record["Exception"], "renderedMessage": record["RenderedMessage"],
		"traceId": record["TraceId"], "spanId": record["SpanId"], "parentId": record["ParentId"],
		"spanKind": record["SpanKind"], "raw": record,
	}
	if out["start"] == nil {
		out["start"] = nil
	}

	return out
}

func datalustNormalizeSignal(value any) map[string]any {
	record := datalustObject(value)
	flag := func(key string) bool {
		enabled, _ := record[key].(bool)
		return enabled
	}

	return map[string]any{
		"id": record["Id"], "title": record["Title"], "description": record["Description"],
		"filters": record["Filters"], "columns": record["Columns"],
		"isProtected": flag("IsProtected"), "isIndexSuppressed": flag("IsIndexSuppressed"),
		"grouping": record["Grouping"], "explicitGroupName": record["ExplicitGroupName"],
		"ownerId": record["OwnerId"], "raw": record,
	}
}

func datalustNormalizeSavedQuery(value any) map[string]any {
	record := datalustObject(value)
	isProtected, _ := record["IsProtected"].(bool)

	return map[string]any{
		"id": record["Id"], "title": record["Title"], "description": record["Description"],
		"sql": record["Sql"], "isProtected": isProtected, "ownerId": record["OwnerId"], "raw": record,
	}
}

func datalustObject(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func datalustRequiredString(value any, name string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return text, nil
}

func datalustErrorMessage(raw []byte, secret string) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err == nil {
		if record, ok := payload.(map[string]any); ok {
			for _, key := range []string{"Error", "Message", "error", "message"} {
				if value, ok := record[key].(string); ok && value != "" {
					return providers.ProviderRedactKey(value, secret)
				}
			}
		}
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return providers.ProviderRedactKey(text, secret)
		}
	}

	return providers.ProviderRedactKey(strings.TrimSpace(string(raw)), secret)
}
