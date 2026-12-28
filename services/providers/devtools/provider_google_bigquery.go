package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const googlebigqueryAPIBaseURL = "https://bigquery.googleapis.com/bigquery/v2"

type GoogleBigqueryRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var googlebigqueryRequiredFields = map[string][]string{
	"google_bigquery.cancel_job":               []string{"projectId", "jobId"},
	"google_bigquery.create_dataset":           []string{"projectId", "datasetId"},
	"google_bigquery.create_routine":           []string{"projectId", "datasetId", "routineId", "routineType", "definitionBody"},
	"google_bigquery.create_table":             []string{"projectId", "datasetId", "tableId"},
	"google_bigquery.delete_dataset":           []string{"projectId", "datasetId"},
	"google_bigquery.delete_model":             []string{"projectId", "datasetId", "modelId"},
	"google_bigquery.delete_routine":           []string{"projectId", "datasetId", "routineId"},
	"google_bigquery.delete_table":             []string{"projectId", "datasetId", "tableId"},
	"google_bigquery.get_dataset":              []string{"projectId", "datasetId"},
	"google_bigquery.get_job":                  []string{"projectId", "jobId"},
	"google_bigquery.get_model":                []string{"projectId", "datasetId", "modelId"},
	"google_bigquery.get_query_results":        []string{"projectId", "jobId"},
	"google_bigquery.get_routine":              []string{"projectId", "datasetId", "routineId"},
	"google_bigquery.get_table":                []string{"projectId", "datasetId", "tableId"},
	"google_bigquery.insert_all":               []string{"projectId", "datasetId", "tableId", "rows"},
	"google_bigquery.list_datasets":            []string{"projectId"},
	"google_bigquery.list_jobs":                []string{"projectId"},
	"google_bigquery.list_models":              []string{"projectId", "datasetId"},
	"google_bigquery.list_projects":            nil,
	"google_bigquery.list_routines":            []string{"projectId", "datasetId"},
	"google_bigquery.list_table_data":          []string{"projectId", "datasetId", "tableId"},
	"google_bigquery.list_tables":              []string{"projectId", "datasetId"},
	"google_bigquery.patch_dataset":            []string{"projectId", "datasetId"},
	"google_bigquery.patch_model":              []string{"projectId", "datasetId", "modelId"},
	"google_bigquery.patch_table":              []string{"projectId", "datasetId", "tableId"},
	"google_bigquery.query":                    []string{"projectId", "query"},
	"google_bigquery.start_extract_job_to_gcs": []string{"projectId", "sourceTable", "destinationUris"},
	"google_bigquery.start_load_job_from_gcs":  []string{"projectId", "sourceUris", "destinationTable"},
	"google_bigquery.start_query_job":          []string{"projectId", "query"},
	"google_bigquery.update_dataset":           []string{"projectId", "datasetId"},
	"google_bigquery.update_routine":           []string{"projectId", "datasetId", "routineId", "routineType", "definitionBody"},
	"google_bigquery.update_table":             []string{"projectId", "datasetId", "tableId"},
}

var googlebigqueryRoutes = map[string]GoogleBigqueryRoute{
	"google_bigquery.cancel_job": {
		Method: "POST",
		Path:   "/projects/{projectId}/jobs/{jobId}/cancel",
		PathMap: map[string]string{
			"{jobId}":     "jobId",
			"{projectId}": "projectId",
		},
		Body: []string{"location"},
	},
	"google_bigquery.create_dataset": {
		Method: "POST",
		Path:   "/projects/{projectId}/datasets",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"datasetId", "location", "friendlyName", "description", "labels", "defaultTableExpirationMs", "defaultPartitionExpirationMs", "updateMode"},
	},
	"google_bigquery.create_routine": {
		Method: "POST",
		Path:   "/projects/{projectId}/datasets/{datasetId}/routines",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
		Body: []string{"routineId", "routineType", "language", "definitionBody", "description", "arguments", "returnType", "importedLibraries", "determinismLevel"},
	},
	"google_bigquery.create_table": {
		Method: "POST",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
		Body: []string{"tableId", "schema", "friendlyName", "description", "labels", "timePartitioning", "rangePartitioning", "clustering", "view", "materializedView", "externalDataConfiguration", "encryptionConfiguration"},
	},
	"google_bigquery.delete_dataset": {
		Method: "DELETE",
		Path:   "/projects/{projectId}/datasets/{datasetId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.delete_model": {
		Method: "DELETE",
		Path:   "/projects/{projectId}/datasets/{datasetId}/models/{modelId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{modelId}":   "modelId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.delete_routine": {
		Method: "DELETE",
		Path:   "/projects/{projectId}/datasets/{datasetId}/routines/{routineId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{routineId}": "routineId",
		},
	},
	"google_bigquery.delete_table": {
		Method: "DELETE",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables/{tableId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{tableId}":   "tableId",
		},
	},
	"google_bigquery.get_dataset": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.get_job": {
		Method: "GET",
		Path:   "/projects/{projectId}/jobs/{jobId}",
		PathMap: map[string]string{
			"{jobId}":     "jobId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.get_model": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/models/{modelId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{modelId}":   "modelId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.get_query_results": {
		Method: "GET",
		Path:   "/projects/{projectId}/queries/{jobId}",
		PathMap: map[string]string{
			"{jobId}":     "jobId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.get_routine": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/routines/{routineId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{routineId}": "routineId",
		},
	},
	"google_bigquery.get_table": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables/{tableId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{tableId}":   "tableId",
		},
	},
	"google_bigquery.insert_all": {
		Method: "POST",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables/{tableId}/insertAll",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{tableId}":   "tableId",
		},
		Body: []string{"rows", "skipInvalidRows", "ignoreUnknownValues", "templateSuffix"},
	},
	"google_bigquery.list_datasets": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.list_jobs": {
		Method: "GET",
		Path:   "/projects/{projectId}/jobs",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.list_models": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/models",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.list_projects": {
		Method: "GET",
		Path:   "/projects",
	},
	"google_bigquery.list_routines": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/routines",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.list_table_data": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables/{tableId}/data",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{tableId}":   "tableId",
		},
	},
	"google_bigquery.list_tables": {
		Method: "GET",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
	},
	"google_bigquery.patch_dataset": {
		Method: "PATCH",
		Path:   "/projects/{projectId}/datasets/{datasetId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
		Body: []string{"location", "friendlyName", "description", "labels", "defaultTableExpirationMs", "defaultPartitionExpirationMs", "updateMode"},
	},
	"google_bigquery.patch_model": {
		Method: "PATCH",
		Path:   "/projects/{projectId}/datasets/{datasetId}/models/{modelId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{modelId}":   "modelId",
			"{projectId}": "projectId",
		},
		Body: []string{"friendlyName", "description", "labels"},
	},
	"google_bigquery.patch_table": {
		Method: "PATCH",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables/{tableId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{tableId}":   "tableId",
		},
		Body: []string{"schema", "friendlyName", "description", "labels", "timePartitioning", "rangePartitioning", "clustering", "view", "materializedView", "externalDataConfiguration", "encryptionConfiguration"},
	},
	"google_bigquery.query": {
		Method: "POST",
		Path:   "/projects/{projectId}/queries",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"query", "location", "maxResults", "dryRun", "useLegacySql", "timeoutMs", "parameterMode", "queryParameters"},
	},
	"google_bigquery.start_extract_job_to_gcs": {
		Method: "POST",
		Path:   "/projects/{projectId}/jobs",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"sourceTable", "destinationUris", "location", "jobId", "destinationFormat", "compression", "fieldDelimiter", "printHeader", "useAvroLogicalTypes", "labels"},
	},
	"google_bigquery.start_load_job_from_gcs": {
		Method: "POST",
		Path:   "/projects/{projectId}/jobs",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"sourceUris", "destinationTable", "location", "jobId", "sourceFormat", "schema", "writeDisposition", "createDisposition", "skipLeadingRows", "fieldDelimiter", "allowQuotedNewlines", "allowJaggedRows", "ignoreUnknownValues", "maxBadRecords", "autodetect", "nullMarker", "encoding", "timePartitioning", "rangePartitioning", "clustering", "labels"},
	},
	"google_bigquery.start_query_job": {
		Method: "POST",
		Path:   "/projects/{projectId}/jobs",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"query", "location", "jobId", "dryRun", "useLegacySql", "destinationTable", "defaultDataset", "writeDisposition", "createDisposition", "priority", "maximumBytesBilled", "parameterMode", "queryParameters", "labels"},
	},
	"google_bigquery.update_dataset": {
		Method: "PUT",
		Path:   "/projects/{projectId}/datasets/{datasetId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
		},
		Body: []string{"location", "friendlyName", "description", "labels", "defaultTableExpirationMs", "defaultPartitionExpirationMs", "updateMode"},
	},
	"google_bigquery.update_routine": {
		Method: "PUT",
		Path:   "/projects/{projectId}/datasets/{datasetId}/routines/{routineId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{routineId}": "routineId",
		},
		Body: []string{"routineType", "language", "definitionBody", "description", "arguments", "returnType", "importedLibraries", "determinismLevel"},
	},
	"google_bigquery.update_table": {
		Method: "PUT",
		Path:   "/projects/{projectId}/datasets/{datasetId}/tables/{tableId}",
		PathMap: map[string]string{
			"{datasetId}": "datasetId",
			"{projectId}": "projectId",
			"{tableId}":   "tableId",
		},
		Body: []string{"schema", "friendlyName", "description", "labels", "timePartitioning", "rangePartitioning", "clustering", "view", "materializedView", "externalDataConfiguration", "encryptionConfiguration"},
	},
}

type GoogleBigqueryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogleBigqueryExecutor() *GoogleBigqueryExecutor {
	return &GoogleBigqueryExecutor{client: http.DefaultClient, baseURL: googlebigqueryAPIBaseURL}
}

func (e *GoogleBigqueryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googlebigqueryRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google BigQuery")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google BigQuery", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googlebigqueryRequiredFields[req.ActionID] {
		if err := googlebigqueryRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googlebigqueryRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := googlebigqueryPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googlebigqueryPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googlebigqueryBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google BigQuery"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google BigQuery"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google BigQuery"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googlebigqueryBuildBody(input map[string]any, route GoogleBigqueryRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func googlebigqueryRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func googlebigqueryPathValue(input map[string]any, name string) (string, error) {
	if err := googlebigqueryRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
