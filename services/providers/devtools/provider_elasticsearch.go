package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	elasticsearchCounterWindowNote    = "Search and get counters are cumulative since each node started and reset on restart. Compare them against node uptime before concluding an index is unused."
	elasticsearchNodeUptimeFilterPath = "nodes.*.name,nodes.*.jvm.uptime_in_millis"
	elasticsearchClusterNodesPath     = "cluster_name,nodes.*.name,nodes.*.roles,nodes.*.host,nodes.*.jvm.uptime_in_millis,nodes.*.jvm.mem.heap_used_percent,nodes.*.fs.total.total_in_bytes,nodes.*.fs.total.free_in_bytes,nodes.*.os.cpu.percent"
	elasticsearchIndexStatsMetrics    = "docs,store,search,indexing,get"
	elasticsearchLongRunningTimeout   = 55 * time.Second
	elasticsearchFailureChainDepth    = 4
)

var (
	elasticsearchIndexInfoColumns = []string{
		"health", "status", "index", "uuid", "pri", "rep", "docs.count", "docs.deleted",
		"store.size", "pri.store.size", "creation.date", "creation.date.string",
	}
	elasticsearchShardColumns = []string{
		"index", "shard", "prirep", "state", "docs", "store", "node", "unassigned.reason",
	}
	elasticsearchExpandWildcardValues = []string{"open", "closed", "hidden", "none", "all"}
)

type elasticsearchCredential struct {
	BaseURL  string `json:"baseUrl"`
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type elasticsearchContext struct {
	baseURL       string
	authorization string
	username      string
}

// elasticsearchExecutor implements the Elasticsearch index, document, search,
// cluster, alias and task actions, the _security/_authenticate identity query,
// and the Elasticsearch proxy.
type elasticsearchExecutor struct {
	client *http.Client
}

func NewElasticsearchExecutor() *elasticsearchExecutor {
	return &elasticsearchExecutor{client: http.DefaultClient}
}

func (e *elasticsearchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}

	switch strings.TrimPrefix(req.ActionID, "elasticsearch.") {
	case "ping_cluster":
		return e.pingCluster(ctx, credential)
	case "list_indices":
		return e.listIndices(ctx, credential, req.Input)
	case "get_index_schema":
		return e.getIndexSchema(ctx, credential, req.Input)
	case "query_index":
		return e.queryIndex(ctx, credential, req.Input)
	case "create_index":
		return e.createIndex(ctx, credential, req.Input)
	case "delete_index":
		return e.deleteIndices(ctx, credential, req.Input)
	case "update_index_mappings":
		return e.updateIndexMappings(ctx, credential, req.Input)
	case "get_index_stats":
		return e.getIndexStats(ctx, credential, req.Input)
	case "list_aliases":
		return e.listAliases(ctx, credential, req.Input)
	case "update_aliases":
		return e.updateAliases(ctx, credential, req.Input)
	case "get_cluster_health":
		return e.getClusterHealth(ctx, credential, req.Input)
	case "get_cluster_nodes":
		return e.getClusterNodes(ctx, credential)
	case "list_shards":
		return e.listShards(ctx, credential, req.Input)
	case "get_document":
		return e.getDocument(ctx, credential, req.Input)
	case "index_document":
		return e.indexDocument(ctx, credential, req.Input)
	case "delete_document":
		return e.deleteDocument(ctx, credential, req.Input)
	case "bulk_index_documents":
		return e.bulkIndexDocuments(ctx, credential, req.Input)
	case "count_documents":
		return e.countDocuments(ctx, credential, req.Input)
	case "delete_by_query":
		return e.deleteByQuery(ctx, credential, req.Input)
	case "reindex":
		return e.startReindex(ctx, credential, req.Input)
	case "get_task":
		return e.getTask(ctx, credential, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity authenticates with /_security/_authenticate and reports the
// Elasticsearch instance plus the API key id or authenticated username.
func (e *elasticsearchExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	credential, err := e.readCredential(ctx, credentials)
	if err != nil {
		return "", err
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method:   http.MethodGet,
		Path:     "/_security/_authenticate",
		Validate: true,
	})
	if err != nil {
		return "", err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch authentication response")
	if err != nil {
		return "", err
	}

	username := elasticsearchTrimmedString(payload["username"])
	instance := elasticsearchInstanceKey(credential.baseURL)
	if strings.HasPrefix(credential.authorization, "ApiKey ") {
		apiKeyMetadata, _ := payload["api_key"].(map[string]any)
		accountID := elasticsearchTrimmedString(apiKeyMetadata["id"])
		if accountID == "" {
			accountID = username
		}
		if accountID == "" {
			accountID = "api_key"
		}

		return "elasticsearch:" + instance + ":" + accountID, nil
	}
	if username == "" {
		username = credential.username
	}

	return "elasticsearch:" + instance + ":" + username, nil
}

func (e *elasticsearchExecutor) readCredential(ctx context.Context, credentials string) (elasticsearchContext, error) {
	if strings.TrimSpace(credentials) == "" {
		return elasticsearchContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection credential is required.")
	}
	var credential elasticsearchCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return elasticsearchContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(ctx, credential.BaseURL)
	if err != nil {
		return elasticsearchContext{}, err
	}
	if apiKey := strings.TrimSpace(credential.APIKey); apiKey != "" {
		return elasticsearchContext{baseURL: baseURL, authorization: "ApiKey " + apiKey}, nil
	}
	username := strings.TrimSpace(credential.Username)
	password := credential.Password
	if username == "" || password == "" {
		return elasticsearchContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection credential needs an apiKey or username and password.")
	}

	return elasticsearchContext{
		baseURL:       baseURL,
		authorization: "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password)),
		username:      username,
	}, nil
}

// normalizeBaseURL accepts an http(s) Elasticsearch endpoint without embedded
// credentials, keeping any proxy path, and blocks private addresses unless the
// deployment opts in.
func (e *elasticsearchExecutor) normalizeBaseURL(ctx context.Context, value string) (string, error) {
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection baseUrl must use http or https.")
	}
	if parsed.Scheme != "https" && !allowPrivate {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection baseUrl must use HTTPS.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection baseUrl must not include credentials.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection baseUrl must not target a private address.")
		}
	}

	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

type elasticsearchCall struct {
	Method        string
	Path          string
	Query         url.Values
	Body          any
	RawBody       string
	AllowNotFound bool
	Timeout       time.Duration
	Validate      bool
}

func (e *elasticsearchExecutor) request(ctx context.Context, credential elasticsearchContext, call elasticsearchCall) ([]byte, int, error) {
	target := credential.baseURL + call.Path
	if len(call.Query) > 0 {
		parsed, err := url.Parse(target)
		if err != nil {
			return nil, 0, contract.Errorf(contract.ErrInvalidInput, "The Elasticsearch request URL is invalid.")
		}
		query := parsed.Query()
		for key, values := range call.Query {
			for _, value := range values {
				query.Add(key, value)
			}
		}
		parsed.RawQuery = query.Encode()
		target = parsed.String()
	}
	headers := map[string]string{"authorization": credential.authorization}
	if call.RawBody != "" {
		headers["content-type"] = "application/x-ndjson"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  call.Method,
		URL:     target,
		Body:    call.Body,
		RawBody: call.RawBody,
		Headers: headers,
		Timeout: call.Timeout,
	})
	if err != nil {
		return nil, 0, err
	}
	if (status >= 200 && status < 300) || (call.AllowNotFound && status == http.StatusNotFound) {
		return raw, status, nil
	}

	return nil, status, elasticsearchError(status, raw, call.Validate)
}

func elasticsearchError(status int, raw []byte, validate bool) error {
	message := elasticsearchErrorMessage(raw, status)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func elasticsearchErrorMessage(raw []byte, status int) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return fmt.Sprintf("elasticsearch request failed with %d", status)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}
	if message := elasticsearchTrimmedString(payload["error"]); message != "" {
		return message
	}
	errorObject, _ := payload["error"].(map[string]any)
	var rootCause map[string]any
	if causes, ok := errorObject["root_cause"].([]any); ok && len(causes) > 0 {
		rootCause, _ = causes[0].(map[string]any)
	}
	reason := elasticsearchFirstNonEmpty(
		elasticsearchTrimmedString(errorObject["reason"]),
		elasticsearchTrimmedString(rootCause["reason"]),
		elasticsearchTrimmedString(payload["message"]),
	)
	errorType := elasticsearchFirstNonEmpty(
		elasticsearchTrimmedString(errorObject["type"]),
		elasticsearchTrimmedString(rootCause["type"]),
	)
	switch {
	case reason != "" && errorType != "":
		return reason + " (" + errorType + ")"
	case reason != "":
		return reason
	default:
		return text
	}
}

func (e *elasticsearchExecutor) pingCluster(ctx context.Context, credential elasticsearchContext) (any, error) {
	raw, status, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   "/_cluster/health",
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch cluster health")
	if err != nil {
		return nil, err
	}
	clusterStatus := elasticsearchTrimmedString(payload["status"])
	clusterName := elasticsearchTrimmedString(payload["cluster_name"])
	message := "Elasticsearch cluster is reachable."
	if clusterStatus != "" {
		message = fmt.Sprintf("Elasticsearch cluster is reachable with %s health.", clusterStatus)
	}

	return map[string]any{
		"isRunning":   true,
		"statusCode":  status,
		"status":      elasticsearchNullableString(clusterStatus),
		"clusterName": elasticsearchNullableString(clusterName),
		"message":     message,
	}, nil
}

func (e *elasticsearchExecutor) listIndices(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	index := elasticsearchTrimmedString(input["index"])
	path := "/_cat/indices"
	if index != "" {
		path += "/" + elasticsearchEscapeSegment(index)
	}
	query := url.Values{}
	query.Set("format", "json")
	query.Set("h", strings.Join(elasticsearchIndexInfoColumns, ","))
	elasticsearchSetQuery(query, "health", elasticsearchTrimmedString(input["health"]))
	elasticsearchSetQuery(query, "s", elasticsearchTrimmedString(input["sortBy"]))
	elasticsearchSetQuery(query, "expand_wildcards", elasticsearchExpandWildcards(input["expandWildcards"]))
	if includePrimary, _ := input["includePrimaryShardsOnly"].(bool); includePrimary {
		query.Set("pri", "true")
	}

	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   path,
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	indices := []any{}
	if rows, ok := value.([]any); ok {
		for _, row := range rows {
			indices = append(indices, elasticsearchIndexInfo(elasticsearchRecord(row)))
		}
	}

	return map[string]any{"indices": indices}, nil
}

func (e *elasticsearchExecutor) getIndexSchema(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("features", "aliases,mappings,settings")
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   "/" + elasticsearchEscapeSegment(indexName),
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch index schema")
	if err != nil {
		return nil, err
	}
	indexPayload, _ := payload[indexName].(map[string]any)
	if indexPayload == nil {
		indexPayload = elasticsearchFirstObject(payload)
	}
	if indexPayload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "elasticsearch index schema response is empty")
	}
	aliases, _ := indexPayload["aliases"].(map[string]any)
	if aliases == nil {
		aliases = map[string]any{}
	}
	mappings, _ := indexPayload["mappings"].(map[string]any)
	if mappings == nil {
		mappings = map[string]any{}
	}
	settings, _ := indexPayload["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
	}

	return map[string]any{
		"indexName": indexName,
		"schema": map[string]any{
			"aliases":  aliases,
			"mappings": mappings,
			"settings": settings,
		},
		"statistics": elasticsearchMappingStatistics(mappings),
	}, nil
}

func (e *elasticsearchExecutor) queryIndex(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	from := elasticsearchIntWithDefault(input["from"], 0)
	size := elasticsearchIntWithDefault(input["size"], 10)
	body, err := elasticsearchSearchBody(input, from, size)
	if err != nil {
		return nil, err
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodPost,
		Path:   "/" + elasticsearchEscapeSegment(indexName) + "/_search",
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch search response")
	if err != nil {
		return nil, err
	}

	return elasticsearchSearchResponse(indexName, payload, from, size), nil
}

func (e *elasticsearchExecutor) createIndex(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for _, key := range []string{"mappings", "settings", "aliases"} {
		if value, ok := input[key].(map[string]any); ok {
			body[key] = value
		}
	}
	call := elasticsearchCall{
		Method: http.MethodPut,
		Path:   "/" + elasticsearchEncodeIndexPattern(indexName),
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, _, err := e.request(ctx, credential, call)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch index creation response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"indexName":          indexName,
		"acknowledged":       elasticsearchBool(payload["acknowledged"]),
		"shardsAcknowledged": elasticsearchBool(payload["shards_acknowledged"]),
	}, nil
}

func (e *elasticsearchExecutor) deleteIndices(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indices := elasticsearchStringArray(input["indices"])
	if len(indices) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "indices is required")
	}
	expectedCount, ok := elasticsearchOptionalInt(input["expectedCount"])
	if !ok || expectedCount != len(indices) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "expectedCount must equal the number of indices supplied")
	}
	seen := map[string]bool{}
	for _, index := range indices {
		if seen[index] || index == "_all" || strings.ContainsAny(index, "*?,") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "indices must contain unique exact index names and must not target _all")
		}
		seen[index] = true
	}
	encoded := make([]string, len(indices))
	for position, index := range indices {
		encoded[position] = elasticsearchEscapeSegment(index)
	}
	query := url.Values{}
	ignoreUnavailable, _ := input["ignoreUnavailable"].(bool)
	query.Set("ignore_unavailable", strconv.FormatBool(ignoreUnavailable))
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodDelete,
		Path:   "/" + strings.Join(encoded, ","),
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch index deletion response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"acknowledged":   elasticsearchBool(payload["acknowledged"]),
		"deletedIndices": indices,
	}, nil
}

func (e *elasticsearchExecutor) updateIndexMappings(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	if indexName == "_all" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "indexName must not target _all")
	}
	properties, ok := input["properties"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "properties is required")
	}
	body := map[string]any{"properties": properties}
	if dynamic := elasticsearchTrimmedString(input["dynamic"]); dynamic != "" {
		body["dynamic"] = dynamic
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodPut,
		Path:   "/" + elasticsearchEncodeIndexPattern(indexName) + "/_mapping",
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch mapping update response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"indexName":    indexName,
		"acknowledged": elasticsearchBool(payload["acknowledged"]),
	}, nil
}

func (e *elasticsearchExecutor) getIndexStats(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	index := elasticsearchTrimmedString(input["index"])
	path := "/_stats/" + elasticsearchIndexStatsMetrics
	if index != "" {
		path = "/" + elasticsearchEncodeIndexPattern(index) + path
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   path,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch index statistics")
	if err != nil {
		return nil, err
	}
	indicesPayload, _ := payload["indices"].(map[string]any)
	indices := make([]any, 0, len(indicesPayload))
	for name, value := range indicesPayload {
		indices = append(indices, elasticsearchIndexStatsEntry(name, elasticsearchRecord(value)))
	}
	sort.Slice(indices, func(left, right int) bool {
		return indices[left].(map[string]any)["index"].(string) < indices[right].(map[string]any)["index"].(string)
	})

	includeCounterWindow := true
	if value, ok := input["includeCounterWindow"].(bool); ok {
		includeCounterWindow = value
	}
	if !includeCounterWindow {
		return map[string]any{"indices": indices, "counterWindow": nil}, nil
	}

	query := url.Values{}
	query.Set("filter_path", elasticsearchNodeUptimeFilterPath)
	raw, _, err = e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   "/_nodes/stats/jvm",
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	nodesPayload, err := providers.ProviderJSONObject(raw, "Elasticsearch node statistics")
	if err != nil {
		return nil, err
	}
	nodesObject, _ := nodesPayload["nodes"].(map[string]any)
	nodes := make([]any, 0, len(nodesObject))
	for _, value := range nodesObject {
		node := elasticsearchRecord(value)
		jvm := elasticsearchRecord(node["jvm"])
		nodes = append(nodes, map[string]any{
			"name":     elasticsearchTrimmedString(node["name"]),
			"uptimeMs": elasticsearchNullableInt(jvm["uptime_in_millis"]),
		})
	}
	sort.Slice(nodes, func(left, right int) bool {
		return nodes[left].(map[string]any)["name"].(string) < nodes[right].(map[string]any)["name"].(string)
	})

	return map[string]any{
		"indices": indices,
		"counterWindow": map[string]any{
			"note":  elasticsearchCounterWindowNote,
			"nodes": nodes,
		},
	}, nil
}

func (e *elasticsearchExecutor) listAliases(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	alias := elasticsearchTrimmedString(input["alias"])
	index := elasticsearchTrimmedString(input["index"])
	indexPrefix := ""
	if index != "" {
		indexPrefix = "/" + elasticsearchEncodeIndexPattern(index)
	}
	aliasSuffix := ""
	if alias != "" {
		aliasSuffix = "/" + elasticsearchEncodeIndexPattern(alias)
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   indexPrefix + "/_alias" + aliasSuffix,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch alias list")
	if err != nil {
		return nil, err
	}
	aliases := []any{}
	for indexName, indexValue := range payload {
		indexEntry := elasticsearchRecord(indexValue)
		for aliasName, aliasValue := range elasticsearchRecord(indexEntry["aliases"]) {
			aliases = append(aliases, elasticsearchAliasEntry(aliasName, indexName, elasticsearchRecord(aliasValue)))
		}
	}
	sort.Slice(aliases, func(left, right int) bool {
		leftEntry := aliases[left].(map[string]any)
		rightEntry := aliases[right].(map[string]any)
		if leftEntry["alias"].(string) != rightEntry["alias"].(string) {
			return leftEntry["alias"].(string) < rightEntry["alias"].(string)
		}
		return leftEntry["index"].(string) < rightEntry["index"].(string)
	})

	return map[string]any{"aliases": aliases}, nil
}

func (e *elasticsearchExecutor) updateAliases(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	actionsInput := elasticsearchObjectArray(input["actions"])
	actions := make([]any, 0, len(actionsInput))
	for _, action := range actionsInput {
		built, err := elasticsearchAliasAction(action)
		if err != nil {
			return nil, err
		}
		actions = append(actions, built)
	}
	if len(actions) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "actions is required")
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodPost,
		Path:   "/_aliases",
		Body:   map[string]any{"actions": actions},
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch alias update response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"acknowledged":   elasticsearchBool(payload["acknowledged"]),
		"appliedActions": len(actions),
	}, nil
}

func (e *elasticsearchExecutor) getClusterHealth(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	index := elasticsearchTrimmedString(input["index"])
	level := elasticsearchTrimmedString(input["level"])
	if level == "" {
		level = "cluster"
	}
	path := "/_cluster/health"
	if index != "" {
		path += "/" + elasticsearchEncodeIndexPattern(index)
	}
	query := url.Values{}
	query.Set("level", level)
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   path,
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch cluster health")
	if err != nil {
		return nil, err
	}
	indicesPayload, hasIndices := payload["indices"].(map[string]any)
	var indices any
	if level != "cluster" && hasIndices {
		rows := make([]any, 0, len(indicesPayload))
		for name, value := range indicesPayload {
			rows = append(rows, elasticsearchClusterHealthIndex(name, elasticsearchRecord(value)))
		}
		sort.Slice(rows, func(left, right int) bool {
			return rows[left].(map[string]any)["index"].(string) < rows[right].(map[string]any)["index"].(string)
		})
		indices = rows
	}

	return map[string]any{
		"clusterName":             elasticsearchTrimmedString(payload["cluster_name"]),
		"status":                  elasticsearchTrimmedString(payload["status"]),
		"timedOut":                elasticsearchBool(payload["timed_out"]),
		"numberOfNodes":           elasticsearchInt(payload["number_of_nodes"]),
		"numberOfDataNodes":       elasticsearchInt(payload["number_of_data_nodes"]),
		"activePrimaryShards":     elasticsearchInt(payload["active_primary_shards"]),
		"activeShards":            elasticsearchInt(payload["active_shards"]),
		"relocatingShards":        elasticsearchInt(payload["relocating_shards"]),
		"initializingShards":      elasticsearchInt(payload["initializing_shards"]),
		"unassignedShards":        elasticsearchInt(payload["unassigned_shards"]),
		"delayedUnassignedShards": elasticsearchInt(payload["delayed_unassigned_shards"]),
		"numberOfPendingTasks":    elasticsearchInt(payload["number_of_pending_tasks"]),
		"activeShardsPercent":     elasticsearchNullableNumber(payload["active_shards_percent_as_number"]),
		"indices":                 indices,
	}, nil
}

func (e *elasticsearchExecutor) getClusterNodes(ctx context.Context, credential elasticsearchContext) (any, error) {
	query := url.Values{}
	query.Set("filter_path", elasticsearchClusterNodesPath)
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   "/_nodes/stats",
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch cluster nodes")
	if err != nil {
		return nil, err
	}
	nodesObject, _ := payload["nodes"].(map[string]any)
	nodes := make([]any, 0, len(nodesObject))
	for id, value := range nodesObject {
		nodes = append(nodes, elasticsearchClusterNode(id, elasticsearchRecord(value)))
	}
	sort.Slice(nodes, func(left, right int) bool {
		return nodes[left].(map[string]any)["name"].(string) < nodes[right].(map[string]any)["name"].(string)
	})

	return map[string]any{
		"clusterName": elasticsearchNullableString(elasticsearchTrimmedString(payload["cluster_name"])),
		"nodes":       nodes,
	}, nil
}

func (e *elasticsearchExecutor) listShards(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	index := elasticsearchTrimmedString(input["index"])
	state := elasticsearchTrimmedString(input["state"])
	path := "/_cat/shards"
	if index != "" {
		path += "/" + elasticsearchEncodeIndexPattern(index)
	}
	query := url.Values{}
	query.Set("format", "json")
	query.Set("h", strings.Join(elasticsearchShardColumns, ","))
	elasticsearchSetQuery(query, "s", elasticsearchTrimmedString(input["sortBy"]))
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodGet,
		Path:   path,
		Query:  query,
	})
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	shards := []any{}
	if rows, ok := value.([]any); ok {
		for _, row := range rows {
			entry := elasticsearchShardEntry(elasticsearchRecord(row))
			if state != "" && entry["state"] != state {
				continue
			}
			shards = append(shards, entry)
		}
	}

	return map[string]any{"shards": shards}, nil
}

func (e *elasticsearchExecutor) getDocument(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	documentID, err := elasticsearchRequiredString(input, "documentId")
	if err != nil {
		return nil, err
	}
	fields := elasticsearchStringArray(input["fields"])
	query := url.Values{}
	if len(fields) > 0 {
		query.Set("_source_includes", strings.Join(fields, ","))
	}
	raw, status, err := e.request(ctx, credential, elasticsearchCall{
		Method:        http.MethodGet,
		Path:          "/" + elasticsearchEscapeSegment(indexName) + "/_doc/" + elasticsearchEscapeSegment(documentID),
		Query:         query,
		AllowNotFound: true,
	})
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return map[string]any{
			"index":   indexName,
			"id":      documentID,
			"found":   false,
			"version": nil,
			"source":  nil,
		}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch document response")
	if err != nil {
		return nil, err
	}
	index := elasticsearchTrimmedString(payload["_index"])
	if index == "" {
		index = indexName
	}
	documentIDOutput := elasticsearchTrimmedString(payload["_id"])
	if documentIDOutput == "" {
		documentIDOutput = documentID
	}
	var source any
	if sourceObject, ok := payload["_source"].(map[string]any); ok {
		source = sourceObject
	}

	return map[string]any{
		"index":   index,
		"id":      documentIDOutput,
		"found":   elasticsearchBool(payload["found"]),
		"version": elasticsearchNullableInt(payload["_version"]),
		"source":  source,
	}, nil
}

func (e *elasticsearchExecutor) indexDocument(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	document, ok := input["document"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "document is required")
	}
	documentID := elasticsearchTrimmedString(input["documentId"])
	opType := elasticsearchTrimmedString(input["opType"])
	if opType == "" {
		opType = "index"
	}
	method, path := elasticsearchIndexDocumentTarget(indexName, documentID, opType)
	refresh := elasticsearchTrimmedString(input["refresh"])
	if refresh == "" {
		refresh = "false"
	}
	query := url.Values{}
	query.Set("refresh", refresh)
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: method,
		Path:   path,
		Query:  query,
		Body:   document,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch index document response")
	if err != nil {
		return nil, err
	}
	shards := elasticsearchRecord(payload["_shards"])
	index := elasticsearchTrimmedString(payload["_index"])
	if index == "" {
		index = indexName
	}
	id := elasticsearchTrimmedString(payload["_id"])
	if id == "" {
		id = documentID
	}

	return map[string]any{
		"index":            index,
		"id":               id,
		"result":           elasticsearchTrimmedString(payload["result"]),
		"version":          elasticsearchNullableInt(payload["_version"]),
		"successfulShards": elasticsearchNullableInt(shards["successful"]),
		"failedShards":     elasticsearchNullableInt(shards["failed"]),
	}, nil
}

func (e *elasticsearchExecutor) deleteDocument(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	documentID, err := elasticsearchRequiredString(input, "documentId")
	if err != nil {
		return nil, err
	}
	refresh := elasticsearchTrimmedString(input["refresh"])
	if refresh == "" {
		refresh = "false"
	}
	query := url.Values{}
	query.Set("refresh", refresh)
	raw, status, err := e.request(ctx, credential, elasticsearchCall{
		Method:        http.MethodDelete,
		Path:          "/" + elasticsearchEscapeSegment(indexName) + "/_doc/" + elasticsearchEscapeSegment(documentID),
		Query:         query,
		AllowNotFound: true,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch delete document response")
	if err != nil {
		return nil, err
	}
	result := elasticsearchTrimmedString(payload["result"])
	if result == "" && status == http.StatusNotFound {
		result = "not_found"
	}
	index := elasticsearchTrimmedString(payload["_index"])
	if index == "" {
		index = indexName
	}
	id := elasticsearchTrimmedString(payload["_id"])
	if id == "" {
		id = documentID
	}

	return map[string]any{
		"index":   index,
		"id":      id,
		"result":  result,
		"version": elasticsearchNullableInt(payload["_version"]),
	}, nil
}

func (e *elasticsearchExecutor) bulkIndexDocuments(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	operations := elasticsearchObjectArray(input["operations"])
	if len(operations) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "operations is required")
	}
	ndjson, err := elasticsearchBulkNDJSON(operations)
	if err != nil {
		return nil, err
	}
	refresh := elasticsearchTrimmedString(input["refresh"])
	if refresh == "" {
		refresh = "false"
	}
	query := url.Values{}
	query.Set("refresh", refresh)
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method:  http.MethodPost,
		Path:    "/_bulk",
		Query:   query,
		RawBody: ndjson,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch bulk response")
	if err != nil {
		return nil, err
	}
	itemsPayload, _ := payload["items"].([]any)
	items := make([]any, 0, len(itemsPayload))
	for position, item := range itemsPayload {
		var operation map[string]any
		if position < len(operations) {
			operation = operations[position]
		}
		items = append(items, elasticsearchBulkItem(elasticsearchRecord(item), operation))
	}
	failureCount := 0
	for _, item := range items {
		if item.(map[string]any)["error"] != nil {
			failureCount++
		}
	}
	errors, ok := payload["errors"].(bool)
	if !ok {
		errors = failureCount > 0
	}

	return map[string]any{
		"took":         elasticsearchNullableInt(payload["took"]),
		"errors":       errors,
		"successCount": len(items) - failureCount,
		"failureCount": failureCount,
		"items":        items,
	}, nil
}

func (e *elasticsearchExecutor) countDocuments(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	query, err := elasticsearchFilteredQuery(input)
	if err != nil {
		return nil, err
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodPost,
		Path:   "/" + elasticsearchEncodeIndexPattern(indexName) + "/_count",
		Body:   map[string]any{"query": query},
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch count response")
	if err != nil {
		return nil, err
	}
	shards := elasticsearchRecord(payload["_shards"])
	count := elasticsearchInt(payload["count"])
	if count < 0 {
		count = 0
	}

	return map[string]any{
		"indexName":        indexName,
		"count":            count,
		"successfulShards": elasticsearchNullableInt(shards["successful"]),
		"failedShards":     elasticsearchNullableInt(shards["failed"]),
	}, nil
}

func (e *elasticsearchExecutor) deleteByQuery(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	indexName, err := elasticsearchRequiredString(input, "indexName")
	if err != nil {
		return nil, err
	}
	if indexName == "_all" || strings.ContainsAny(indexName, "*?,") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "indexName must be one exact index name and must not target _all")
	}
	query, err := elasticsearchFilteredQuery(input)
	if err != nil {
		return nil, err
	}
	if elasticsearchIsMatchAll(query) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "delete_by_query requires at least one of query, termFilters, rangeFilters, or timeFilter.")
	}
	queryParams := url.Values{}
	if maxDocs, ok := elasticsearchOptionalInt(input["maxDocs"]); ok {
		queryParams.Set("max_docs", strconv.Itoa(maxDocs))
	}
	conflicts := elasticsearchTrimmedString(input["conflicts"])
	if conflicts == "" {
		conflicts = "abort"
	}
	queryParams.Set("conflicts", conflicts)
	refresh, _ := input["refresh"].(bool)
	queryParams.Set("refresh", strconv.FormatBool(refresh))
	queryParams.Set("wait_for_completion", "true")
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method:  http.MethodPost,
		Path:    "/" + elasticsearchEscapeSegment(indexName) + "/_delete_by_query",
		Query:   queryParams,
		Body:    map[string]any{"query": query},
		Timeout: elasticsearchLongRunningTimeout,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch delete by query response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"indexName":        indexName,
		"took":             elasticsearchNullableInt(payload["took"]),
		"timedOut":         elasticsearchNullableBool(payload["timed_out"]),
		"total":            elasticsearchNullableInt(payload["total"]),
		"deleted":          elasticsearchNullableInt(payload["deleted"]),
		"batches":          elasticsearchNullableInt(payload["batches"]),
		"versionConflicts": elasticsearchNullableInt(payload["version_conflicts"]),
		"failures":         elasticsearchFailureMessages(payload["failures"]),
	}, nil
}

func (e *elasticsearchExecutor) startReindex(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	sourceIndex, err := elasticsearchRequiredString(input, "sourceIndex")
	if err != nil {
		return nil, err
	}
	destIndex, err := elasticsearchRequiredString(input, "destIndex")
	if err != nil {
		return nil, err
	}
	query, err := elasticsearchFilteredQuery(input)
	if err != nil {
		return nil, err
	}
	source := map[string]any{"index": sourceIndex}
	if !elasticsearchIsMatchAll(query) {
		source["query"] = query
	}
	dest := map[string]any{"index": destIndex}
	if opType := elasticsearchTrimmedString(input["opType"]); opType != "" {
		dest["op_type"] = opType
	}
	body := map[string]any{"source": source, "dest": dest}
	if conflicts := elasticsearchTrimmedString(input["conflicts"]); conflicts != "" {
		body["conflicts"] = conflicts
	}
	if maxDocs, ok := elasticsearchOptionalInt(input["maxDocs"]); ok {
		body["max_docs"] = maxDocs
	}
	queryParams := url.Values{}
	queryParams.Set("wait_for_completion", "false")
	if requestsPerSecond, ok := elasticsearchOptionalInt(input["requestsPerSecond"]); ok {
		queryParams.Set("requests_per_second", strconv.Itoa(requestsPerSecond))
	}
	raw, _, err := e.request(ctx, credential, elasticsearchCall{
		Method: http.MethodPost,
		Path:   "/_reindex",
		Query:  queryParams,
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch reindex response")
	if err != nil {
		return nil, err
	}
	taskID := elasticsearchTrimmedString(payload["task"])
	if taskID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "elasticsearch reindex response did not include a task id")
	}

	return map[string]any{"taskId": taskID, "sourceIndex": sourceIndex, "destIndex": destIndex}, nil
}

func (e *elasticsearchExecutor) getTask(ctx context.Context, credential elasticsearchContext, input map[string]any) (any, error) {
	taskID, err := elasticsearchRequiredString(input, "taskId")
	if err != nil {
		return nil, err
	}
	raw, status, err := e.request(ctx, credential, elasticsearchCall{
		Method:        http.MethodGet,
		Path:          "/_tasks/" + elasticsearchEscapeSegment(taskID),
		AllowNotFound: true,
	})
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return elasticsearchMissingTask(taskID, raw), nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Elasticsearch task response")
	if err != nil {
		return nil, err
	}
	task := elasticsearchRecord(payload["task"])
	response, hasResponse := payload["response"].(map[string]any)
	completed := elasticsearchBool(payload["completed"])
	failuresValue := payload["failures"]
	if hasResponse {
		if value, ok := response["failures"]; ok && value != nil {
			failuresValue = value
		}
	}
	failures := elasticsearchFailureMessages(failuresValue)
	var errorMessage any
	if payload["error"] != nil {
		errorMessage = elasticsearchFailureMessage(payload["error"])
		failures = append([]any{errorMessage}, failures...)
	}
	progressSource := response
	if !hasResponse {
		progressSource = elasticsearchRecord(task["status"])
	}
	runningTime := any(nil)
	if nanos, ok := elasticsearchOptionalNumber(task["running_time_in_nanos"]); ok {
		runningTime = int(nanos / 1_000_000)
	}

	return map[string]any{
		"taskId":        taskID,
		"state":         elasticsearchTaskState(completed, errorMessage, failures),
		"completed":     completed,
		"action":        elasticsearchNullableString(elasticsearchTrimmedString(task["action"])),
		"description":   elasticsearchNullableString(elasticsearchTrimmedString(task["description"])),
		"startTimeMs":   elasticsearchNullableInt(task["start_time_in_millis"]),
		"runningTimeMs": runningTime,
		"progress": map[string]any{
			"total":            elasticsearchNullableInt(progressSource["total"]),
			"created":          elasticsearchNullableInt(progressSource["created"]),
			"updated":          elasticsearchNullableInt(progressSource["updated"]),
			"deleted":          elasticsearchNullableInt(progressSource["deleted"]),
			"batches":          elasticsearchNullableInt(progressSource["batches"]),
			"versionConflicts": elasticsearchNullableInt(progressSource["version_conflicts"]),
			"noops":            elasticsearchNullableInt(progressSource["noops"]),
		},
		"failures": failures,
	}, nil
}

// elasticsearchProxy forwards caller requests to the Elasticsearch instance
// with the credential's authorization header, reusing the bounded generic
// proxy.
type elasticsearchProxy struct {
	executor *elasticsearchExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewElasticsearchProxy() *elasticsearchProxy {
	return &elasticsearchProxy{
		executor: NewElasticsearchExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(authorization string) map[string]string {
				return map[string]string{"authorization": authorization}
			},
		},
	}
}

func (p *elasticsearchProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := p.executor.readCredential(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": credential.baseURL, "apiKey": credential.authorization})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Elasticsearch Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}

func elasticsearchSearchBody(input map[string]any, from, size int) (map[string]any, error) {
	query, err := elasticsearchFilteredQuery(input)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"from":  from,
		"size":  size,
		"query": query,
	}
	fields := elasticsearchStringArray(input["fields"])
	if len(fields) > 0 {
		body["_source"] = fields
	}
	sortFields, err := elasticsearchSortFields(input["sort"])
	if err != nil {
		return nil, err
	}
	if sortFields != nil {
		body["sort"] = sortFields
	}
	if highlight, _ := input["highlight"].(bool); highlight {
		highlightFields := fields
		if len(highlightFields) == 0 {
			highlightFields = []string{"*"}
		}
		fieldsObject := map[string]any{}
		for _, field := range highlightFields {
			fieldsObject[field] = map[string]any{}
		}
		body["highlight"] = map[string]any{"fields": fieldsObject}
	}
	aggregations, err := elasticsearchAggregations(input["aggregations"])
	if err != nil {
		return nil, err
	}
	if aggregations != nil {
		body["aggs"] = aggregations
	}

	return body, nil
}

// elasticsearchFilteredQuery is shared by query_index, count_documents,
// delete_by_query, and reindex.
func elasticsearchFilteredQuery(input map[string]any) (map[string]any, error) {
	query := elasticsearchTrimmedString(input["query"])
	termFilters, err := elasticsearchTermFilters(input["termFilters"])
	if err != nil {
		return nil, err
	}
	rangeFilters, err := elasticsearchRangeFilters(input["rangeFilters"])
	if err != nil {
		return nil, err
	}
	filters := append(termFilters, rangeFilters...)
	if filter, ok := input["timeFilter"].(map[string]any); ok {
		normalized, err := elasticsearchRangeFilter(filter, "timeFilter.field")
		if err != nil {
			return nil, err
		}
		filters = append(filters, normalized)
	}

	must := []any{}
	if query != "" {
		must = append(must, map[string]any{"query_string": map[string]any{"query": query}})
	}
	if len(must) > 0 || len(filters) > 0 {
		boolQuery := map[string]any{}
		if len(must) > 0 {
			boolQuery["must"] = must
		}
		if len(filters) > 0 {
			boolQuery["filter"] = filters
		}

		return map[string]any{"bool": boolQuery}, nil
	}

	return map[string]any{"match_all": map[string]any{}}, nil
}

func elasticsearchTermFilters(value any) ([]any, error) {
	filters := []any{}
	for _, item := range elasticsearchObjectArray(value) {
		field := elasticsearchTrimmedString(item["field"])
		if field == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "termFilters.field is required")
		}
		filters = append(filters, map[string]any{"term": map[string]any{field: item["value"]}})
	}

	return filters, nil
}

func elasticsearchRangeFilters(value any) ([]any, error) {
	filters := []any{}
	for _, item := range elasticsearchObjectArray(value) {
		filter, err := elasticsearchRangeFilter(item, "rangeFilters.field")
		if err != nil {
			return nil, err
		}
		filters = append(filters, filter)
	}

	return filters, nil
}

func elasticsearchRangeFilter(filter map[string]any, fieldName string) (map[string]any, error) {
	field := elasticsearchTrimmedString(filter["field"])
	if field == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", fieldName)
	}
	rangeValues := map[string]any{}
	for _, key := range []string{"gt", "gte", "lt", "lte"} {
		if value, ok := filter[key]; ok && value != nil {
			rangeValues[key] = value
		}
	}
	if len(rangeValues) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s requires at least one range bound", fieldName)
	}

	return map[string]any{"range": map[string]any{field: rangeValues}}, nil
}

func elasticsearchSortFields(value any) ([]any, error) {
	items := elasticsearchObjectArray(value)
	if len(items) == 0 {
		return nil, nil
	}
	sortFields := make([]any, 0, len(items))
	for _, item := range items {
		field := elasticsearchTrimmedString(item["field"])
		if field == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sort.field is required")
		}
		order := elasticsearchTrimmedString(item["order"])
		if order == "" {
			order = "asc"
		}
		sortFields = append(sortFields, map[string]any{field: map[string]any{"order": order}})
	}

	return sortFields, nil
}

func elasticsearchAggregations(value any) (map[string]any, error) {
	requests := elasticsearchObjectArray(value)
	if len(requests) == 0 {
		return nil, nil
	}
	aggregations := map[string]any{}
	for _, request := range requests {
		name := elasticsearchTrimmedString(request["name"])
		if name == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "aggregations.name is required")
		}
		aggregation, err := elasticsearchAggregation(request)
		if err != nil {
			return nil, err
		}
		aggregations[name] = aggregation
	}

	return aggregations, nil
}

func elasticsearchAggregation(request map[string]any) (map[string]any, error) {
	aggregationType := elasticsearchTrimmedString(request["type"])
	field := elasticsearchTrimmedString(request["field"])
	if aggregationType == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "aggregations.type is required")
	}
	if field == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "aggregations.field is required")
	}
	switch aggregationType {
	case "terms":
		order := elasticsearchTrimmedString(request["order"])
		if order == "" {
			order = "desc"
		}
		return map[string]any{
			"terms": map[string]any{
				"field": field,
				"size":  elasticsearchIntWithDefault(request["size"], 10),
				"order": map[string]any{"_count": order},
			},
		}, nil
	case "date_histogram":
		interval := elasticsearchTrimmedString(request["interval"])
		if interval == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "aggregations.interval is required when type is date_histogram")
		}
		intervalKey := "calendar_interval"
		if elasticsearchTrimmedString(request["intervalType"]) == "fixed" {
			intervalKey = "fixed_interval"
		}
		return map[string]any{
			"date_histogram": map[string]any{
				"field":     field,
				intervalKey: interval,
			},
		}, nil
	default:
		return map[string]any{aggregationType: map[string]any{"field": field}}, nil
	}
}

func elasticsearchSearchResponse(indexName string, payload map[string]any, from, size int) map[string]any {
	hitsContainer := elasticsearchRecord(payload["hits"])
	hitsPayload, _ := hitsContainer["hits"].([]any)
	hits := make([]any, 0, len(hitsPayload))
	for _, item := range hitsPayload {
		hits = append(hits, elasticsearchSearchHit(elasticsearchRecord(item)))
	}
	totalHits := elasticsearchTotalHits(hitsContainer["total"])
	output := map[string]any{
		"indexName": indexName,
		"totalHits": totalHits,
		"hits":      hits,
		"pagination": map[string]any{
			"from":     from,
			"size":     size,
			"returned": len(hits),
			"hasMore":  from+len(hits) < totalHits,
		},
		"took":     elasticsearchNullableInt(payload["took"]),
		"timedOut": elasticsearchNullableBool(payload["timed_out"]),
		"maxScore": elasticsearchNullableNumber(hitsContainer["max_score"]),
	}
	if aggregations, ok := payload["aggregations"].(map[string]any); ok {
		names := make([]string, 0, len(aggregations))
		for name := range aggregations {
			names = append(names, name)
		}
		sort.Strings(names)
		results := make([]any, 0, len(names))
		for _, name := range names {
			results = append(results, map[string]any{
				"name":   name,
				"result": elasticsearchRecord(aggregations[name]),
			})
		}
		output["aggregations"] = results
	}

	return output
}

func elasticsearchSearchHit(payload map[string]any) map[string]any {
	source, _ := payload["_source"].(map[string]any)
	if source == nil {
		source = map[string]any{}
	}
	hit := map[string]any{
		"index":  elasticsearchTrimmedString(payload["_index"]),
		"id":     elasticsearchTrimmedString(payload["_id"]),
		"score":  elasticsearchNullableNumber(payload["_score"]),
		"source": source,
	}
	if highlight, ok := payload["highlight"].(map[string]any); ok {
		highlightFields := map[string]any{}
		for key, value := range highlight {
			if items, ok := value.([]any); ok && len(items) > 0 {
				strings := make([]any, 0, len(items))
				for _, item := range items {
					strings = append(strings, fmt.Sprint(item))
				}
				highlightFields[key] = strings
			}
		}
		hit["highlight"] = highlightFields
	}

	return hit
}

func elasticsearchTotalHits(value any) int {
	if number, ok := elasticsearchOptionalNumber(value); ok {
		return max(0, int(number))
	}
	object := elasticsearchRecord(value)
	if number, ok := elasticsearchOptionalNumber(object["value"]); ok {
		return max(0, int(number))
	}

	return 0
}

func elasticsearchMappingStatistics(mappings map[string]any) map[string]any {
	fieldTypes := map[string]any{}
	totalFields := 0
	var visit func(value any)
	visit = func(value any) {
		properties, ok := value.(map[string]any)
		if !ok {
			return
		}
		for _, field := range properties {
			fieldObject, ok := field.(map[string]any)
			if !ok {
				continue
			}
			totalFields++
			fieldType := elasticsearchTrimmedString(fieldObject["type"])
			if fieldType == "" {
				fieldType = "object"
			}
			count, _ := fieldTypes[fieldType].(int)
			fieldTypes[fieldType] = count + 1
			visit(fieldObject["properties"])
		}
	}
	visit(mappings["properties"])

	return map[string]any{"totalFields": totalFields, "fieldTypes": fieldTypes}
}

func elasticsearchIndexInfo(payload map[string]any) map[string]any {
	return map[string]any{
		"index":              elasticsearchTrimmedString(payload["index"]),
		"health":             elasticsearchNullableString(elasticsearchTrimmedString(payload["health"])),
		"status":             elasticsearchNullableString(elasticsearchTrimmedString(payload["status"])),
		"uuid":               elasticsearchNullableString(elasticsearchTrimmedString(payload["uuid"])),
		"primaryShards":      elasticsearchNullableString(elasticsearchTrimmedString(payload["pri"])),
		"replicaShards":      elasticsearchNullableString(elasticsearchTrimmedString(payload["rep"])),
		"docsCount":          elasticsearchNullableString(elasticsearchTrimmedString(payload["docs.count"])),
		"docsDeleted":        elasticsearchNullableString(elasticsearchTrimmedString(payload["docs.deleted"])),
		"storeSize":          elasticsearchNullableString(elasticsearchTrimmedString(payload["store.size"])),
		"primaryStoreSize":   elasticsearchNullableString(elasticsearchTrimmedString(payload["pri.store.size"])),
		"creationDate":       elasticsearchNullableString(elasticsearchTrimmedString(payload["creation.date"])),
		"creationDateString": elasticsearchNullableString(elasticsearchTrimmedString(payload["creation.date.string"])),
	}
}

func elasticsearchIndexStatsEntry(index string, payload map[string]any) map[string]any {
	total := elasticsearchRecord(payload["total"])
	docs := elasticsearchRecord(total["docs"])
	store := elasticsearchRecord(total["store"])
	search := elasticsearchRecord(total["search"])
	get := elasticsearchRecord(total["get"])
	indexing := elasticsearchRecord(total["indexing"])

	return map[string]any{
		"index":               index,
		"health":              elasticsearchNullableString(elasticsearchTrimmedString(payload["health"])),
		"status":              elasticsearchNullableString(elasticsearchTrimmedString(payload["status"])),
		"uuid":                elasticsearchNullableString(elasticsearchTrimmedString(payload["uuid"])),
		"docsCount":           elasticsearchNullableInt(docs["count"]),
		"docsDeleted":         elasticsearchNullableInt(docs["deleted"]),
		"storeSizeBytes":      elasticsearchNullableInt(store["size_in_bytes"]),
		"searchQueryTotal":    elasticsearchNullableInt(search["query_total"]),
		"searchQueryTimeMs":   elasticsearchNullableInt(search["query_time_in_millis"]),
		"searchFetchTotal":    elasticsearchNullableInt(search["fetch_total"]),
		"getTotal":            elasticsearchNullableInt(get["total"]),
		"getTimeMs":           elasticsearchNullableInt(get["time_in_millis"]),
		"indexingIndexTotal":  elasticsearchNullableInt(indexing["index_total"]),
		"indexingDeleteTotal": elasticsearchNullableInt(indexing["delete_total"]),
	}
}

func elasticsearchClusterHealthIndex(index string, payload map[string]any) map[string]any {
	return map[string]any{
		"index":               index,
		"status":              elasticsearchTrimmedString(payload["status"]),
		"numberOfShards":      elasticsearchInt(payload["number_of_shards"]),
		"numberOfReplicas":    elasticsearchInt(payload["number_of_replicas"]),
		"activePrimaryShards": elasticsearchInt(payload["active_primary_shards"]),
		"activeShards":        elasticsearchInt(payload["active_shards"]),
		"relocatingShards":    elasticsearchInt(payload["relocating_shards"]),
		"initializingShards":  elasticsearchInt(payload["initializing_shards"]),
		"unassignedShards":    elasticsearchInt(payload["unassigned_shards"]),
	}
}

func elasticsearchClusterNode(id string, payload map[string]any) map[string]any {
	jvm := elasticsearchRecord(payload["jvm"])
	jvmMemory := elasticsearchRecord(jvm["mem"])
	fileSystemTotal := elasticsearchRecord(elasticsearchRecord(payload["fs"])["total"])
	cpu := elasticsearchRecord(elasticsearchRecord(payload["os"])["cpu"])
	roles := []any{}
	if items, ok := payload["roles"].([]any); ok {
		for _, role := range items {
			roles = append(roles, fmt.Sprint(role))
		}
	}

	return map[string]any{
		"id":              id,
		"name":            elasticsearchTrimmedString(payload["name"]),
		"host":            elasticsearchNullableString(elasticsearchTrimmedString(payload["host"])),
		"roles":           roles,
		"uptimeMs":        elasticsearchNullableInt(jvm["uptime_in_millis"]),
		"heapUsedPercent": elasticsearchNullableInt(jvmMemory["heap_used_percent"]),
		"cpuPercent":      elasticsearchNullableInt(cpu["percent"]),
		"diskTotalBytes":  elasticsearchNullableInt(fileSystemTotal["total_in_bytes"]),
		"diskFreeBytes":   elasticsearchNullableInt(fileSystemTotal["free_in_bytes"]),
	}
}

func elasticsearchShardEntry(payload map[string]any) map[string]any {
	return map[string]any{
		"index":            elasticsearchCatValue(payload["index"]),
		"shard":            elasticsearchCatValue(payload["shard"]),
		"prirep":           elasticsearchCatValue(payload["prirep"]),
		"state":            elasticsearchCatValue(payload["state"]),
		"docs":             elasticsearchCatValue(payload["docs"]),
		"store":            elasticsearchCatValue(payload["store"]),
		"node":             elasticsearchCatValue(payload["node"]),
		"unassignedReason": elasticsearchCatValue(payload["unassigned.reason"]),
	}
}

// The _cat API returns a literal "-" for missing values; normalize it to null.
func elasticsearchCatValue(value any) any {
	if value == nil {
		return nil
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" || text == "-" {
		return nil
	}

	return text
}

func elasticsearchAliasEntry(alias, index string, payload map[string]any) map[string]any {
	var isWriteIndex any
	if value, ok := payload["is_write_index"].(bool); ok {
		isWriteIndex = value
	}
	var filter any
	if value, ok := payload["filter"].(map[string]any); ok {
		filter = value
	}

	return map[string]any{
		"alias":         alias,
		"index":         index,
		"isWriteIndex":  isWriteIndex,
		"filter":        filter,
		"indexRouting":  elasticsearchNullableString(elasticsearchTrimmedString(payload["index_routing"])),
		"searchRouting": elasticsearchNullableString(elasticsearchTrimmedString(payload["search_routing"])),
	}
}

func elasticsearchAliasAction(action map[string]any) (any, error) {
	actionType, err := elasticsearchRequiredString(action, "type")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "actions.type is required")
	}
	index, err := elasticsearchRequiredString(action, "index")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "actions.index is required")
	}
	alias, err := elasticsearchRequiredString(action, "alias")
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "actions.alias is required")
	}
	if actionType == "remove" {
		return map[string]any{"remove": map[string]any{"index": index, "alias": alias}}, nil
	}
	add := map[string]any{"index": index, "alias": alias}
	if isWriteIndex, ok := action["isWriteIndex"].(bool); ok {
		add["is_write_index"] = isWriteIndex
	}
	if filter, ok := action["filter"].(map[string]any); ok {
		add["filter"] = filter
	}
	if indexRouting := elasticsearchTrimmedString(action["indexRouting"]); indexRouting != "" {
		add["index_routing"] = indexRouting
	}
	if searchRouting := elasticsearchTrimmedString(action["searchRouting"]); searchRouting != "" {
		add["search_routing"] = searchRouting
	}

	return map[string]any{"add": add}, nil
}

func elasticsearchIndexDocumentTarget(indexName, documentID, opType string) (string, string) {
	encodedIndex := elasticsearchEscapeSegment(indexName)
	if documentID == "" {
		return http.MethodPost, "/" + encodedIndex + "/_doc"
	}
	if opType == "create" {
		return http.MethodPut, "/" + encodedIndex + "/_create/" + elasticsearchEscapeSegment(documentID)
	}

	return http.MethodPut, "/" + encodedIndex + "/_doc/" + elasticsearchEscapeSegment(documentID)
}

func elasticsearchBulkNDJSON(operations []map[string]any) (string, error) {
	lines := make([]string, 0, len(operations)*2)
	for _, operation := range operations {
		action, err := elasticsearchRequiredString(operation, "action")
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "operations.action is required")
		}
		indexName, err := elasticsearchRequiredString(operation, "indexName")
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "operations.indexName is required")
		}
		documentID := elasticsearchTrimmedString(operation["documentId"])
		document, hasDocument := operation["document"].(map[string]any)
		if action == "delete" && documentID == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "documentId is required for delete operations")
		}
		if action != "delete" && !hasDocument {
			return "", contract.Errorf(contract.ErrInvalidInput, "document is required for index, create, and update operations")
		}
		meta, err := json.Marshal(map[string]any{
			action: struct {
				Index string `json:"_index"`
				ID    string `json:"_id,omitempty"`
			}{Index: indexName, ID: documentID},
		})
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "The bulk operation is not JSON serializable.")
		}
		lines = append(lines, string(meta))
		if action == "delete" {
			continue
		}
		var documentLine []byte
		if action == "update" {
			documentLine, err = json.Marshal(map[string]any{"doc": document})
		} else {
			documentLine, err = json.Marshal(document)
		}
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "The bulk document is not JSON serializable.")
		}
		lines = append(lines, string(documentLine))
	}

	return strings.Join(lines, "\n") + "\n", nil
}

func elasticsearchBulkItem(item, operation map[string]any) map[string]any {
	var responseAction string
	var detail map[string]any
	for action, value := range item {
		responseAction = action
		detail = elasticsearchRecord(value)
		break
	}
	if detail == nil {
		detail = map[string]any{}
	}
	status, hasStatus := elasticsearchOptionalInt(detail["status"])
	result := elasticsearchTrimmedString(detail["result"])
	var errorMessage any
	if detail["error"] != nil {
		errorMessage = elasticsearchFailureMessage(detail["error"])
	} else if result == "" && hasStatus && status >= 400 {
		errorMessage = fmt.Sprintf("elasticsearch bulk operation failed with %d", status)
	}
	action := responseAction
	if action == "" {
		action = elasticsearchTrimmedString(operation["action"])
	}
	index := elasticsearchTrimmedString(detail["_index"])
	if index == "" {
		index = elasticsearchTrimmedString(operation["indexName"])
	}
	id := elasticsearchTrimmedString(detail["_id"])
	if id == "" {
		id = elasticsearchTrimmedString(operation["documentId"])
	}
	var statusValue any
	if hasStatus {
		statusValue = status
	}

	return map[string]any{
		"action": action,
		"index":  index,
		"id":     id,
		"status": statusValue,
		"result": elasticsearchNullableString(result),
		"error":  errorMessage,
	}
}

func elasticsearchTaskState(completed bool, errorMessage any, failures []any) string {
	if !completed {
		return "running"
	}
	if errorMessage != nil || len(failures) > 0 {
		return "failed"
	}

	return "completed"
}

func elasticsearchMissingTask(taskID string, raw []byte) map[string]any {
	payload := map[string]any{}
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		payload = elasticsearchRecord(value)
	}
	detail := "it may have finished and been cleaned up, or the node running it may have restarted"
	if payload["error"] != nil {
		detail = elasticsearchFailureMessage(payload["error"])
	}

	return map[string]any{
		"taskId":        taskID,
		"state":         "failed",
		"completed":     true,
		"action":        nil,
		"description":   nil,
		"startTimeMs":   nil,
		"runningTimeMs": nil,
		"progress": map[string]any{
			"total":            nil,
			"created":          nil,
			"updated":          nil,
			"deleted":          nil,
			"batches":          nil,
			"versionConflicts": nil,
			"noops":            nil,
		},
		"failures": []any{"elasticsearch task " + taskID + " is no longer available: " + detail},
	}
}

func elasticsearchFailureMessages(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	messages := make([]any, 0, len(items))
	for _, item := range items {
		messages = append(messages, elasticsearchFailureMessage(item))
	}

	return messages
}

func elasticsearchFailureMessage(value any) string {
	if text := elasticsearchTrimmedString(value); text != "" {
		return text
	}
	failure, ok := value.(map[string]any)
	if !ok {
		return "unknown elasticsearch failure"
	}
	segments := []string{}
	current := elasticsearchUnwrapFailure(failure)
	for depth := 0; depth < elasticsearchFailureChainDepth && current != nil; depth++ {
		if segment := elasticsearchDescribeFailure(current); segment != "" {
			segments = append(segments, segment)
		}
		next, ok := current["caused_by"].(map[string]any)
		if !ok {
			break
		}
		current = elasticsearchUnwrapFailure(next)
	}
	if len(segments) > 0 {
		return strings.Join(segments, "; caused by: ")
	}
	encoded, err := json.Marshal(failure)
	if err != nil {
		return "unknown elasticsearch failure"
	}

	return string(encoded)
}

// unwrapElasticsearchFailure finds the exception object that carries reason
// and type: the failure itself, its cause, or an object reason.
func elasticsearchUnwrapFailure(failure map[string]any) map[string]any {
	if elasticsearchTrimmedString(failure["reason"]) != "" {
		return failure
	}
	if cause, ok := failure["cause"].(map[string]any); ok {
		return cause
	}
	if reason, ok := failure["reason"].(map[string]any); ok {
		return reason
	}

	return failure
}

func elasticsearchDescribeFailure(failure map[string]any) string {
	reason := elasticsearchTrimmedString(failure["reason"])
	failureType := elasticsearchTrimmedString(failure["type"])
	if reason != "" && failureType != "" {
		return reason + " (" + failureType + ")"
	}
	if reason != "" {
		return reason
	}

	return failureType
}

func elasticsearchExpandWildcards(value any) string {
	raw := elasticsearchTrimmedString(value)
	if raw == "" {
		return ""
	}
	parts := []string{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !elasticsearchContains(elasticsearchExpandWildcardValues, part) {
			return ""
		}
		parts = append(parts, part)
	}

	return strings.Join(parts, ",")
}

func elasticsearchEncodeIndexPattern(value string) string {
	parts := []string{}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		parts = append(parts, elasticsearchEscapeSegment(part))
	}

	return strings.Join(parts, ",")
}

// elasticsearchEscapeSegment matches encodeURIComponent so request paths are
// byte-for-byte equivalent to the upstream executor.
func elasticsearchEscapeSegment(value string) string {
	const unreserved = "-_.!~*'()"
	var builder strings.Builder
	for position := range len(value) {
		character := value[position]
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			strings.IndexByte(unreserved, character) >= 0 {
			builder.WriteByte(character)
			continue
		}
		fmt.Fprintf(&builder, "%%%02X", character)
	}

	return builder.String()
}

func elasticsearchInstanceKey(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return baseURL
	}
	if parsed.Path == "" || parsed.Path == "/" {
		return parsed.Host
	}

	return parsed.Host + parsed.Path
}

func elasticsearchRequiredString(input map[string]any, name string) (string, error) {
	value := elasticsearchTrimmedString(input[name])
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}

	return value, nil
}

func elasticsearchTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func elasticsearchNullableString(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func elasticsearchBool(value any) bool {
	boolean, _ := value.(bool)

	return boolean
}

func elasticsearchNullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func elasticsearchOptionalNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func elasticsearchNullableNumber(value any) any {
	if number, ok := elasticsearchOptionalNumber(value); ok {
		return number
	}

	return nil
}

func elasticsearchOptionalInt(value any) (int, bool) {
	number, ok := elasticsearchOptionalNumber(value)
	if !ok {
		return 0, false
	}

	return int(number), true
}

func elasticsearchInt(value any) int {
	number, _ := elasticsearchOptionalInt(value)

	return number
}

func elasticsearchIntWithDefault(value any, fallback int) int {
	if number, ok := elasticsearchOptionalInt(value); ok {
		return number
	}

	return fallback
}

func elasticsearchNullableInt(value any) any {
	if number, ok := elasticsearchOptionalInt(value); ok {
		return number
	}

	return nil
}

func elasticsearchRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}

	return record
}

func elasticsearchObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func elasticsearchStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	stringsOut := make([]string, 0, len(items))
	for _, item := range items {
		if text := elasticsearchTrimmedString(item); text != "" {
			stringsOut = append(stringsOut, text)
		}
	}
	if len(stringsOut) == 0 {
		return nil
	}

	return stringsOut
}

func elasticsearchSetQuery(query url.Values, key, value string) {
	if value != "" {
		query.Set(key, value)
	}
}

func elasticsearchFirstObject(value map[string]any) map[string]any {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if object, ok := value[key].(map[string]any); ok {
			return object
		}
	}

	return nil
}

func elasticsearchFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

func elasticsearchContains(values []string, candidate string) bool {
	for _, value := range values {
		if value == candidate {
			return true
		}
	}

	return false
}

func elasticsearchIsMatchAll(query map[string]any) bool {
	_, ok := query["match_all"]

	return ok
}
