package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const metabaseAPIPathPrefix = "/api"

type metabaseExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMetabaseExecutor() *metabaseExecutor {
	return &metabaseExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *metabaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "metabase.get_current_user", "metabase.list_databases", "metabase.get_database",
		"metabase.list_collections", "metabase.get_collection", "metabase.list_cards",
		"metabase.get_card", "metabase.list_dashboards", "metabase.get_dashboard", "metabase.search",
		"metabase.construct_query", "metabase.construct_native_query", "metabase.query",
		"metabase.execute_query", "metabase.execute_sql", "metabase.execute_question",
		"metabase.create_question", "metabase.update_question", "metabase.create_metric",
		"metabase.update_metric", "metabase.create_dashboard", "metabase.update_dashboard",
		"metabase.create_collection", "metabase.list_mcp_tools", "metabase.list_mcp_resources",
		"metabase.read_mcp_resource", "metabase.read_resource", "metabase.search_content":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Metabase", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.metabaseBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "metabase.get_current_user":
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/user/current", nil, "user")
	case "metabase.list_databases":
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{
			"include": "include", "includeAnalytics": "include_analytics", "saved": "saved",
			"includeEditableDataModel": "include_editable_data_model",
			"excludeUneditableDetails": "exclude_uneditable_details",
			"includeOnlyUploadable":    "include_only_uploadable", "routerDatabaseId": "router_database_id",
			"canQuery": "can-query", "canWriteMetadata": "can-write-metadata",
		})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/database", query, "databases")
	case "metabase.get_database":
		id, err := metabasePathSegment(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{
			"include": "include", "includeEditableDataModel": "include_editable_data_model",
			"excludeUneditableDetails": "exclude_uneditable_details",
		})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/database/"+id, query, "database")
	case "metabase.list_collections":
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{
			"archived": "archived", "excludeOtherUserCollections": "exclude-other-user-collections",
			"namespace": "namespace", "personalOnly": "personal-only",
		})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/collection", query, "collections")
	case "metabase.get_collection":
		id, err := metabasePathSegment(req.Input, "id")
		if err != nil {
			return nil, err
		}
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/collection/"+id, nil, "collection")
	case "metabase.list_cards":
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{"filter": "f", "modelId": "model_id"})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/card", query, "cards")
	case "metabase.get_card":
		id, err := metabasePathSegment(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{"legacyMbql": "legacy-mbql"})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/card/"+id, query, "card")
	case "metabase.list_dashboards":
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{"filter": "f"})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/dashboard", query, "dashboards")
	case "metabase.get_dashboard":
		id, err := metabasePathSegment(req.Input, "id")
		if err != nil {
			return nil, err
		}
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/dashboard/"+id, nil, "dashboard")
	case "metabase.search":
		query := url.Values{}
		metabaseAddQuery(query, req.Input, map[string]string{
			"query": "q", "context": "context", "archived": "archived", "collectionId": "collection",
			"tableDatabaseId": "table_db_id", "models": "models",
			"includeDashboardQuestions": "include_dashboard_questions", "includeMetadata": "include_metadata",
		})
		return e.rest(ctx, baseURL, auth.HeaderValue, secret, "/search", query, "results")
	}

	return e.mcp(ctx, baseURL, auth.HeaderValue, secret, req.ActionID, req.Input)
}

func (e *metabaseExecutor) metabaseBaseURL(credentials string) (string, error) {
	var credential struct {
		InstanceURL string `json:"instanceUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Metabase Connection credential needs an instanceUrl.")
	}
	raw := strings.TrimSpace(credential.InstanceURL)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Metabase Connection credential needs an instanceUrl.")
	}
	if e.baseURL != "" && e.AllowPrivateNetwork {
		return strings.TrimRight(e.baseURL, "/"), nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must be a public https URL without credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "instanceUrl must be a public https URL.")
		}
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	path := strings.TrimRight(parsed.Path, "/")
	if path == "" {
		path = metabaseAPIPathPrefix
	} else if !strings.HasSuffix(path, metabaseAPIPathPrefix) {
		path = strings.TrimSuffix(path, metabaseAPIPathPrefix) + metabaseAPIPathPrefix
	}
	parsed.Path = path
	return strings.TrimRight(parsed.String(), "/"), nil
}

func (e *metabaseExecutor) rest(ctx context.Context, baseURL, apiKey, secret, path string, query url.Values, key string) (any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, metabaseErrorMessage(payload)), secret)
	}
	rawObject := map[string]any{}
	list := []any{}
	switch typed := payload.(type) {
	case map[string]any:
		rawObject = typed
	case []any:
		list = typed
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase response was not an object or array.")
	}
	if key == "user" || key == "database" || key == "collection" || key == "card" || key == "dashboard" {
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase %s response was not an object.", key)
		}
		return map[string]any{key: object, "raw": rawObject}, nil
	}
	if list == nil {
		if data, ok := rawObject["data"].([]any); ok {
			list = data
		}
	}
	items := []any{}
	for _, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			object = map[string]any{"value": item}
		}
		items = append(items, object)
	}
	return map[string]any{key: items, "raw": rawObject}, nil
}

func (e *metabaseExecutor) mcp(ctx context.Context, baseURL, apiKey, secret, actionID string, input map[string]any) (any, error) {
	client := providers.MCPClient{
		Client:   e.client,
		Endpoint: baseURL + "/metabase-mcp",
		Headers:  map[string]string{"x-api-key": apiKey},
		Label:    "Metabase MCP",
	}
	out, err := client.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		switch actionID {
		case "metabase.list_mcp_tools":
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := []any{}
			for _, tool := range result.Tools {
				tools = append(tools, map[string]any{
					"name": tool.Name, "title": tool.Title, "description": tool.Description,
					"inputSchema": tool.InputSchema, "outputSchema": tool.OutputSchema, "annotations": tool.Annotations,
				})
			}
			return map[string]any{"tools": tools, "raw": map[string]any{"tools": tools}}, nil
		case "metabase.list_mcp_resources":
			result, err := session.ListResources(ctx, nil)
			if err != nil {
				return nil, err
			}
			resources := []any{}
			for _, resource := range result.Resources {
				resources = append(resources, map[string]any{
					"uri": resource.URI, "name": resource.Name, "title": resource.Title,
					"description": resource.Description, "mimeType": resource.MIMEType,
				})
			}
			return map[string]any{"resources": resources, "raw": map[string]any{"resources": resources}}, nil
		case "metabase.read_mcp_resource":
			uri, err := providers.ProviderInputString(input, "uri")
			if err != nil {
				return nil, err
			}
			if !strings.HasPrefix(uri, "metabase://docs/") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Only metabase://docs/ documentation resources are supported.")
			}
			result, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
			if err != nil {
				return nil, err
			}
			contents := []any{}
			for _, content := range result.Contents {
				contents = append(contents, map[string]any{
					"uri": content.URI, "mimeType": content.MIMEType, "text": content.Text,
				})
			}
			return map[string]any{"contents": contents, "raw": map[string]any{"contents": contents}}, nil
		default:
			name, args, err := metabaseToolRequest(actionID, input)
			if err != nil {
				return nil, err
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil {
				return nil, err
			}
			if result.IsError {
				return nil, providers.MCPToolError("Metabase MCP", name, result)
			}
			body, err := metabaseToolBody(result)
			if err != nil {
				return nil, err
			}
			if body["status"] == "failed" {
				message := metabaseErrorMessage(body)
				if message == "" {
					message = "Metabase MCP " + name + " query failed."
				}
				return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
			}
			raw := map[string]any{"structuredContent": result.StructuredContent}
			return metabaseToolOutput(actionID, body, raw)
		}
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func metabaseToolRequest(actionID string, input map[string]any) (string, map[string]any, error) {
	copyFields := func(fields ...string) map[string]any {
		out := map[string]any{}
		for _, field := range fields {
			if value, ok := input[field]; ok && value != nil {
				out[field] = value
			}
		}
		return out
	}
	switch actionID {
	case "metabase.search_content":
		return "search", copyFields("termQueries", "semanticQueries"), nil
	case "metabase.read_resource":
		return "read_resource", copyFields("uris"), nil
	case "metabase.construct_query":
		return "construct_query", copyFields("query", "prompt"), nil
	case "metabase.construct_native_query":
		return "construct_native_query", map[string]any{"database_id": input["databaseId"], "sql": input["sql"]}, nil
	case "metabase.query":
		count := 0
		for _, field := range []string{"query", "queryHandle", "continuationToken"} {
			if input[field] != nil {
				count++
			}
		}
		if count != 1 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "Supply exactly one of query, queryHandle, or continuationToken.")
		}
		return "query", copyFieldsMapped(input, map[string]string{"query": "query", "queryHandle": "query_handle", "continuationToken": "continuation_token"}), nil
	case "metabase.execute_query":
		count := 0
		for _, field := range []string{"query", "queryHandle"} {
			if input[field] != nil {
				count++
			}
		}
		if count != 1 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "Supply exactly one of query or queryHandle.")
		}
		return "execute_query", copyFieldsMapped(input, map[string]string{"query": "query", "queryHandle": "query_handle"}), nil
	case "metabase.execute_sql":
		return "execute_sql", map[string]any{"database_id": input["databaseId"], "sql": input["sql"]}, nil
	case "metabase.execute_question":
		return "execute_question", copyFields("id"), nil
	case "metabase.create_question", "metabase.update_question", "metabase.create_metric", "metabase.update_metric":
		return strings.TrimPrefix(actionID, "metabase."), copyFieldsMapped(input, map[string]string{
			"id": "id", "name": "name", "queryHandle": "query", "display": "display",
			"description": "description", "collectionId": "collection_id",
			"visualizationSettings": "visualization_settings", "archived": "archived",
		}), nil
	case "metabase.create_dashboard":
		return "create_dashboard", copyFieldsMapped(input, map[string]string{
			"name": "name", "description": "description", "collectionId": "collection_id", "questionIds": "question_ids",
		}), nil
	case "metabase.update_dashboard":
		args := copyFieldsMapped(input, map[string]string{
			"id": "id", "name": "name", "description": "description",
			"collectionId": "collection_id", "archived": "archived",
		})
		if raw, ok := input["dashcards"].([]any); ok {
			cards := []any{}
			for _, item := range raw {
				mutation, ok := item.(map[string]any)
				if !ok {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "dashcards entries must be objects.")
				}
				cards = append(cards, copyFieldsMapped(mutation, map[string]string{
					"action": "action", "cardId": "card_id", "dashcardId": "dashcard_id",
					"displaySize": "display_size", "position": "position",
				}))
			}
			args["dashcards"] = cards
		}
		return "update_dashboard", args, nil
	case "metabase.create_collection":
		return "create_collection", copyFieldsMapped(input, map[string]string{
			"name": "name", "description": "description", "parentCollectionId": "parent_collection_id",
		}), nil
	}
	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
}

func copyFieldsMapped(input map[string]any, fields map[string]string) map[string]any {
	out := map[string]any{}
	for inputName, argName := range fields {
		if value, ok := input[inputName]; ok && value != nil {
			out[argName] = value
		}
	}
	return out
}

func metabaseToolBody(result *mcp.CallToolResult) (map[string]any, error) {
	if result.StructuredContent != nil {
		object, ok := result.StructuredContent.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP result payload was not an object.")
		}
		return object, nil
	}
	text := providers.MCPContentText(result)
	if text == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP result had no content.")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP returned malformed JSON text.")
	}
	return body, nil
}

func metabaseToolOutput(actionID string, body, raw map[string]any) (any, error) {
	switch actionID {
	case "metabase.construct_query", "metabase.construct_native_query":
		handle, _ := body["query_handle"].(string)
		if handle == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP response omitted query_handle.")
		}
		return map[string]any{"queryHandle": handle, "raw": raw}, nil
	case "metabase.query", "metabase.execute_query", "metabase.execute_sql", "metabase.execute_question":
		if body["status"] != "completed" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP query did not return a completed status.")
		}
		data, _ := body["data"].(map[string]any)
		cols := []any{}
		for _, item := range metabaseSlice(data["cols"]) {
			col, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP columns must be objects.")
			}
			cols = append(cols, map[string]any{
				"name": col["name"], "displayName": col["display_name"],
				"baseType": col["base_type"], "effectiveType": col["effective_type"],
			})
		}
		rows, ok := data["rows"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP query rows must be an array of arrays.")
		}
		for _, row := range rows {
			if _, ok := row.([]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP query rows must be an array of arrays.")
			}
		}
		out := map[string]any{"status": "completed", "columns": cols, "rows": rows, "raw": raw}
		if count, ok := metabaseIntegerValue(body["row_count"]); ok {
			out["rowCount"] = count
		}
		if runtimeMs, ok := metabaseIntegerValue(body["running_time"]); ok {
			out["runningTime"] = runtimeMs
		}
		if token, ok := body["continuation_token"].(string); ok {
			out["continuationToken"] = token
		}
		return out, nil
	case "metabase.create_question", "metabase.update_question", "metabase.create_metric", "metabase.update_metric":
		out := metabaseSavedEntity(body)
		out["display"] = body["display"]
		if strings.Contains(actionID, "update_") {
			out["archived"] = body["archived"]
		} else {
			out["url"] = body["url"]
		}
		out["raw"] = raw
		return out, nil
	case "metabase.create_dashboard", "metabase.update_dashboard":
		dashcards, ok := body["dashcard_ids"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP dashcard_ids must be an array.")
		}
		out := metabaseSavedEntity(body)
		normalized := make([]any, len(dashcards))
		for i, card := range dashcards {
			normalized[i] = metabaseNormalizeNumber(card)
		}
		out["dashcardIds"] = normalized
		if actionID == "metabase.update_dashboard" {
			out["archived"] = body["archived"]
		} else {
			out["url"] = body["url"]
		}
		out["raw"] = raw
		return out, nil
	case "metabase.create_collection":
		return map[string]any{
			"id": metabaseNormalizeNumber(body["id"]), "name": body["name"], "parentId": metabaseNormalizeNumber(body["parent_id"]),
			"location": body["location"], "description": body["description"], "raw": raw,
		}, nil
	case "metabase.search_content":
		results := []any{}
		for _, item := range metabaseSlice(body["data"]) {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP search data must contain objects.")
			}
			results = append(results, map[string]any{
				"id": metabaseNormalizeNumber(object["id"]), "type": object["type"], "name": object["name"],
				"displayName": object["display_name"], "description": object["description"],
				"databaseId": metabaseNormalizeNumber(object["database_id"]), "databaseSchema": object["database_schema"],
			})
		}
		return map[string]any{"results": results, "totalCount": metabaseNormalizeNumber(body["total_count"]), "raw": raw}, nil
	case "metabase.read_resource":
		resources := []any{}
		for _, item := range metabaseSlice(body["resources"]) {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Metabase MCP resources must contain objects.")
			}
			resource := map[string]any{"uri": object["uri"]}
			if _, ok := object["content"]; ok {
				resource["content"] = object["content"]
			}
			if errValue, ok := object["error"]; ok {
				resource["error"] = errValue
			}
			resources = append(resources, resource)
		}
		return map[string]any{"resources": resources, "output": body["output"], "raw": raw}, nil
	}
	return body, nil
}

func metabaseSavedEntity(body map[string]any) map[string]any {
	return map[string]any{
		"id": metabaseNormalizeNumber(body["id"]), "name": body["name"], "collectionId": metabaseNormalizeNumber(body["collection_id"]),
		"collectionPath": body["collection_path"], "description": body["description"],
	}
}

func metabaseNormalizeNumber(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if number, ok := metabaseIntegerValue(typed); ok {
			return number
		}
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	case string:
		if number, err := strconv.Atoi(typed); err == nil {
			return number
		}
	}

	return value
}

func metabaseIntegerValue(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		if err == nil {
			return int(parsed), true
		}
	case string:
		parsed, err := strconv.Atoi(typed)
		if err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func metabaseSlice(value any) []any {
	array, _ := value.([]any)
	return array
}

func metabasePathSegment(input map[string]any, name string) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	segment := ""
	switch typed := value.(type) {
	case string:
		segment = typed
	case float64:
		segment = strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		segment = strconv.Itoa(typed)
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a number or string.", name)
	}
	if segment == "" || strings.ContainsAny(segment, "/?#\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a Metabase path segment.", name)
	}
	return providers.JSEncode(segment), nil
}

func metabaseAddQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputName, queryName := range fields {
		value, ok := input[inputName]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(queryName, typed)
			}
		case bool:
			query.Set(queryName, strconv.FormatBool(typed))
		case float64:
			query.Set(queryName, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(queryName, strconv.Itoa(typed))
		case []any:
			items := []string{}
			for _, item := range typed {
				if text, ok := item.(string); ok && text != "" {
					items = append(items, text)
				}
			}
			if len(items) > 0 {
				query.Set(queryName, strings.Join(items, ","))
			}
		}
	}
}

func metabaseErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return "Metabase request failed."
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if errors, ok := object["errors"].([]any); ok && len(errors) > 0 {
		if errObject, ok := errors[0].(map[string]any); ok {
			if text, ok := errObject["message"].(string); ok {
				return text
			}
		}
	}
	return "Metabase request failed."
}
