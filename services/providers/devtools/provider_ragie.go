package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const ragieDefaultBaseURL = "https://api.ragie.ai"

type ragieExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRagieExecutor() *ragieExecutor {
	return &ragieExecutor{client: http.DefaultClient, baseURL: ragieDefaultBaseURL}
}

type ragieRoute struct {
	method     string
	path       string
	pathKey    string
	pathSuffix string
	queryKeys  map[string]string
	bodyKeys   map[string]string
	headerKeys []string
	required   []string
}

var ragieRoutes = map[string]ragieRoute{
	"ragie.retrieve": {
		method: http.MethodPost, path: "/retrievals",
		queryKeys: map[string]string{},
		bodyKeys:  map[string]string{"query": "query", "topK": "top_k", "filter": "filter", "rerank": "rerank", "partition": "partition", "recencyBias": "recency_bias", "maxChunksPerDocument": "max_chunks_per_document"},
		required:  []string{"query"},
	},
	"ragie.list_documents": {
		path:       "/documents",
		queryKeys:  map[string]string{"cursor": "cursor", "filter": "filter", "pageSize": "page_size"},
		headerKeys: []string{"partition"},
	},
	"ragie.get_document": {
		path: "/documents/", pathKey: "documentId",
		headerKeys: []string{"partition"},
		required:   []string{"documentId"},
	},
	"ragie.create_document_raw": {
		method: http.MethodPost, path: "/documents/raw",
		bodyKeys: map[string]string{"data": "data", "name": "name", "metadata": "metadata", "partition": "partition", "externalId": "external_id"},
		required: []string{"data"},
	},
	"ragie.create_document_from_url": {
		method: http.MethodPost, path: "/documents/url",
		bodyKeys: map[string]string{"url": "url", "mode": "mode", "name": "name", "metadata": "metadata", "partition": "partition", "externalId": "external_id"},
		required: []string{"url"},
	},
	"ragie.patch_document_metadata": {
		method: http.MethodPatch, path: "/documents/", pathKey: "documentId", pathSuffix: "/metadata",
		bodyKeys:   map[string]string{"metadata": "metadata", "async": "async"},
		headerKeys: []string{"partition"},
		required:   []string{"documentId", "metadata"},
	},
	"ragie.get_document_content": {
		path: "/documents/", pathKey: "documentId", pathSuffix: "/content",
		queryKeys:  map[string]string{"mediaType": "media_type", "download": "download"},
		headerKeys: []string{"partition", "range"},
		required:   []string{"documentId"},
	},
	"ragie.get_document_summary": {
		path: "/documents/", pathKey: "documentId", pathSuffix: "/summary",
		headerKeys: []string{"partition"},
		required:   []string{"documentId"},
	},
	"ragie.get_document_chunks": {
		path: "/documents/", pathKey: "documentId", pathSuffix: "/chunks",
		queryKeys:  map[string]string{"cursor": "cursor", "pageSize": "page_size", "startIndex": "start_index", "endIndex": "end_index"},
		headerKeys: []string{"partition"},
		required:   []string{"documentId"},
	},
	"ragie.delete_document": {
		method: http.MethodDelete, path: "/documents/", pathKey: "documentId",
		queryKeys:  map[string]string{"async": "async"},
		headerKeys: []string{"partition"},
		required:   []string{"documentId"},
	},
	"ragie.list_partitions": {
		path:      "/partitions",
		queryKeys: map[string]string{"cursor": "cursor", "pageSize": "page_size"},
	},
	"ragie.get_partition": {
		path: "/partitions/", pathKey: "partitionId",
		required: []string{"partitionId"},
	},
	"ragie.create_partition": {
		method: http.MethodPost, path: "/partitions",
		bodyKeys: ragiePartitionBodyKeys(),
		required: []string{"name"},
	},
	"ragie.update_partition": {
		method: http.MethodPatch, path: "/partitions/", pathKey: "partitionId",
		bodyKeys: map[string]string{"description": "description", "contextAware": "context_aware", "metadataSchema": "metadata_schema"},
		required: []string{"partitionId"},
	},
	"ragie.set_partition_limits": {
		method: http.MethodPut, path: "/partitions/", pathKey: "partitionId", pathSuffix: "/limits",
		bodyKeys: ragieLimitBodyKeys(),
		required: []string{"partitionId"},
	},
	"ragie.delete_partition": {
		method: http.MethodDelete, path: "/partitions/", pathKey: "partitionId",
		queryKeys: map[string]string{"asyncDeletion": "async_deletion"},
		required:  []string{"partitionId"},
	},
	"ragie.list_connection_source_types": {
		path: "/connections/source-type",
	},
	"ragie.list_connections": {
		path:       "/connections",
		queryKeys:  map[string]string{"cursor": "cursor", "filter": "filter", "pageSize": "page_size"},
		headerKeys: []string{"partition"},
	},
	"ragie.create_oauth_redirect_url": {
		method: http.MethodPost, path: "/connections/oauth",
		bodyKeys: map[string]string{
			"redirectUri": "redirect_uri", "sourceType": "source_type", "theme": "theme",
			"config": "config", "metadata": "metadata", "partition": "partition",
			"pageLimit": "page_limit", "mode": "mode", "authenticatorId": "authenticator_id",
		},
		required: []string{"redirectUri"},
	},
}

func ragieLimitBodyKeys() map[string]string {
	return map[string]string{
		"mediaHostedLimitMax":        "media_hosted_limit_max",
		"pagesHostedLimitMax":        "pages_hosted_limit_max",
		"mediaStreamedLimitMax":      "media_streamed_limit_max",
		"audioProcessedLimitMax":     "audio_processed_limit_max",
		"pagesProcessedLimitMax":     "pages_processed_limit_max",
		"videoProcessedLimitMax":     "video_processed_limit_max",
		"mediaHostedLimitMonthly":    "media_hosted_limit_monthly",
		"pagesHostedLimitMonthly":    "pages_hosted_limit_monthly",
		"mediaStreamedLimitMonthly":  "media_streamed_limit_monthly",
		"audioProcessedLimitMonthly": "audio_processed_limit_monthly",
		"pagesProcessedLimitMonthly": "pages_processed_limit_monthly",
		"videoProcessedLimitMonthly": "video_processed_limit_monthly",
	}
}

func ragiePartitionBodyKeys() map[string]string {
	keys := map[string]string{
		"name": "name", "description": "description",
		"contextAware": "context_aware", "metadataSchema": "metadata_schema",
	}
	for inputKey, bodyKey := range ragieLimitBodyKeys() {
		keys[inputKey] = bodyKey
	}
	return keys
}

func (e *ragieExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ragieRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ragie", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if name == "metadata" {
			if _, ok, err := providers.ProviderOptionalObject(input, name); err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "metadata must be an object.")
			}
			continue
		}
		if name == "data" {
			if _, present := input[name]; !present || input[name] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "data is required.")
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, _ := providers.ProviderInputString(input, route.pathKey)
		path += providers.JSEncode(id)
	}
	path += route.pathSuffix
	query := url.Values{}
	for inputKey, queryKey := range route.queryKeys {
		value, present := input[inputKey]
		if !present || value == nil {
			continue
		}
		if inputKey == "download" || inputKey == "async" || inputKey == "asyncDeletion" {
			flag, ok := value.(bool)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", inputKey)
			}
			query.Set(queryKey, strconv.FormatBool(flag))
			continue
		}
		switch typed := value.(type) {
		case float64:
			query.Set(queryKey, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(queryKey, strconv.Itoa(typed))
		case string:
			query.Set(queryKey, typed)
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar value.", inputKey)
		}
	}
	headers := map[string]string{"Authorization": auth.HeaderValue}
	for _, key := range route.headerKeys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			if key == "range" {
				headers["range"] = value
			} else {
				headers[key] = value
			}
		}
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	var body map[string]any
	if len(route.bodyKeys) > 0 {
		body = map[string]any{}
		for inputKey, bodyKey := range route.bodyKeys {
			if value, present := input[inputKey]; present && value != nil {
				body[bodyKey] = value
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Ragie")
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Ragie")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Ragie returned invalid JSON."), secret)
	}
	return ragieNormalizeResponse(req.ActionID, payload), nil
}

var ragiePreserveKeys = map[string]bool{
	"metadata": true, "metadata_schema": true, "metadataSchema": true,
	"source": true, "links": true, "config": true, "filter": true,
	"document_metadata": true, "documentMetadata": true,
}

func ragieNormalizeResponse(action string, payload map[string]any) map[string]any {
	out := ragieCamelizeMap(payload, false).(map[string]any)
	switch action {
	case "ragie.retrieve":
		if _, ok := out["scoredChunks"]; !ok {
			out["scoredChunks"] = []any{}
		}
	case "ragie.list_documents":
		ragieEnsureListAndPagination(out, "documents")
	case "ragie.get_document_chunks":
		ragieEnsureListAndPagination(out, "chunks")
	case "ragie.list_partitions":
		ragieEnsureListAndPagination(out, "partitions")
	case "ragie.list_connections":
		ragieEnsureListAndPagination(out, "connections")
	case "ragie.list_connection_source_types":
		if _, ok := out["connectors"]; !ok {
			out["connectors"] = []any{}
		}
	}

	return out
}

func ragieEnsureListAndPagination(out map[string]any, listKey string) {
	if _, ok := out[listKey]; !ok {
		out[listKey] = []any{}
	}
	pagination, _ := out["pagination"].(map[string]any)
	if pagination == nil {
		pagination = map[string]any{}
	}
	if _, ok := pagination["nextCursor"]; !ok {
		pagination["nextCursor"] = nil
	}
	if _, ok := pagination["totalCount"]; !ok {
		pagination["totalCount"] = 0
	}
	out["pagination"] = pagination
}

func ragieCamelizeMap(value map[string]any, preserve bool) any {
	out := make(map[string]any, len(value))
	for key, item := range value {
		if preserve || ragiePreserveKeys[key] {
			out[key] = item
			continue
		}
		out[ragieSnakeToCamel(key)] = ragieCamelizeValue(item)
	}
	return out
}

func ragieCamelizeValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return ragieCamelizeMap(typed, false)
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, ragieCamelizeValue(item))
		}
		return out
	default:
		return value
	}
}

func ragieSnakeToCamel(value string) string {
	if !strings.Contains(value, "_") {
		return value
	}
	var builder strings.Builder
	upper := false
	for _, r := range value {
		if r == '_' {
			upper = true
			continue
		}
		if upper {
			builder.WriteRune(unicode.ToUpper(r))
			upper = false
		} else {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}
