package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const (
	databricksCurrentUserPath = "/api/2.0/preview/scim/v2/Me"
	databricksJobsBasePath    = "/api/2.2/jobs"
	databricksClustersBase    = "/api/2.1/clusters"
	databricksWorkspaceBase   = "/api/2.0/workspace"
	databricksReposBase       = "/api/2.0/repos"
	databricksSecretsBase     = "/api/2.0/secrets"
)

type databricksExecutor struct {
	client              *http.Client
	baseURL             string
	allowPrivateNetwork bool
}

func NewDatabricksExecutor() *databricksExecutor {
	return &databricksExecutor{
		client:              http.DefaultClient,
		baseURL:             "https://example.cloud.databricks.com",
		allowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

var databricksActionNames = map[string]bool{
	"databricks.get_current_user":            true,
	"databricks.list_jobs":                   true,
	"databricks.get_job":                     true,
	"databricks.create_job":                  true,
	"databricks.update_job_by_id":            true,
	"databricks.delete_job":                  true,
	"databricks.run_now_job":                 true,
	"databricks.list_runs":                   true,
	"databricks.get_run_by_id":               true,
	"databricks.get_run_output":              true,
	"databricks.cancel_run":                  true,
	"databricks.submit_run":                  true,
	"databricks.list_clusters":               true,
	"databricks.get_cluster":                 true,
	"databricks.create_cluster":              true,
	"databricks.edit_cluster":                true,
	"databricks.start_cluster":               true,
	"databricks.permanent_delete_cluster":    true,
	"databricks.list_cluster_node_types":     true,
	"databricks.list_cluster_zones":          true,
	"databricks.list_cluster_spark_versions": true,
	"databricks.workspace_list":              true,
	"databricks.workspace_get_status":        true,
	"databricks.workspace_export":            true,
	"databricks.workspace_import":            true,
	"databricks.workspace_mkdirs":            true,
	"databricks.workspace_delete":            true,
	"databricks.create_repo":                 true,
	"databricks.update_repo":                 true,
	"databricks.delete_repo":                 true,
	"databricks.list_secret_scopes":          true,
	"databricks.list_secrets":                true,
	"databricks.create_secret_scope":         true,
	"databricks.delete_secret_scope":         true,
	"databricks.put_secret":                  true,
	"databricks.delete_secret":               true,
}

type databricksCall struct {
	method string
	path   string
	query  url.Values
	body   any
}

func (e *databricksExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !databricksActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Databricks", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	host, err := e.host(req.Credentials)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	call, err := databricksBuildCall(req.ActionID, req.Input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if call.body != nil {
		headers["content-type"] = "application/json"
	}
	target := host + call.path
	if len(call.query) > 0 {
		target += "?" + call.query.Encode()
	}
	var responseHeaders http.Header
	raw, status, err := providers.DoProviderCall(ctx, providers.ProviderPolicyClientForContext(ctx, e.client, e.allowPrivateNetwork), providers.ProviderCall{
		Method:         call.method,
		URL:            target,
		Headers:        headers,
		Body:           call.body,
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, databricksErrorMessage(raw, secret)), secret)
	}

	if req.ActionID == "databricks.workspace_export" {
		if direct, _ := req.Input["directDownload"].(bool); direct {
			return map[string]any{
				"content":        providers.ProviderRedactKey(string(raw), secret),
				"directDownload": true,
				"contentType":    responseHeaders.Get("content-type"),
			}, nil
		}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return databricksShape(req.ActionID, req.Input, payload, secret), nil
}

var databricksIdentitySpec = credentials.IdentitySpec{
	Label:          "Databricks",
	Path:           databricksCurrentUserPath,
	Injection:      providers.APIKeyHeader("Authorization", "Bearer "),
	IdentityFields: []string{"userName", "id"},
	ErrorMessage: func(raw []byte) string {
		record, _ := providers.ProviderJSONObject(raw, "Databricks")
		message, _ := record["message"].(string)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return message
	},
	InvalidResponse: "Databricks identity response is not an object.",
	MissingIdentity: "Databricks identity response has no user name.",
}

// QueryIdentity validates the workspace token before a Connection is saved.
func (e *databricksExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	host, err := e.host(credential)
	if err != nil {
		return "", err
	}

	return providers.NewIdentityRunner(
		providers.ProviderPolicyClientForContext(ctx, e.client, e.allowPrivateNetwork), host, databricksIdentitySpec,
	).QueryIdentity(ctx, credential)
}

func (e *databricksExecutor) host(credentials string) (string, error) {
	var credential struct {
		Host string `json:"host"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Databricks Connection credential must be JSON with an apiKey and host.")
	}
	raw := strings.TrimSpace(credential.Host)
	if raw == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "host is required for Databricks API key connections.")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	schemeOK := parsed != nil && parsed.Scheme == "https" || (e.allowPrivateNetwork && parsed != nil && parsed.Scheme == "http")
	if err != nil || parsed.Host == "" || !schemeOK || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "host must be an HTTPS workspace origin without credentials or a path.")
	}
	if !e.allowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "host must target a public address.")
		}
	}

	return strings.TrimRight(parsed.String(), "/"), nil
}

func databricksBuildCall(action string, input map[string]any) (databricksCall, error) {
	call := databricksCall{method: http.MethodGet}
	requiredString := func(name string) (string, error) {
		return providers.ProviderInputString(input, name)
	}
	requiredInt := func(name string) (int64, error) {
		value, ok, err := providers.ProviderOptionalNumber(input, name)
		if err != nil || !ok || value != float64(int64(value)) {
			return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}

		return int64(value), nil
	}
	requiredObject := func(name string) (map[string]any, error) {
		value, ok := input[name].(map[string]any)
		if !ok || len(value) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty object.", name)
		}

		return value, nil
	}

	switch action {
	case "databricks.get_current_user":
		call.path = databricksCurrentUserPath
	case "databricks.list_jobs":
		call.path = databricksJobsBasePath + "/list"
		call.query = databricksQuery(input, map[string]string{
			"limit": "limit", "offset": "offset", "name": "name", "expandTasks": "expand_tasks", "pageToken": "page_token",
		})
	case "databricks.get_job":
		id, err := requiredInt("jobId")
		if err != nil {
			return call, err
		}
		call.path = databricksJobsBasePath + "/get"
		call.query = databricksQuery(input, map[string]string{"pageToken": "page_token"})
		call.query.Set("job_id", strconv.FormatInt(id, 10))
	case "databricks.create_job":
		settings, err := requiredObject("settings")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksJobsBasePath+"/create", settings
	case "databricks.update_job_by_id":
		id, err := requiredInt("jobId")
		if err != nil {
			return call, err
		}
		settings, hasSettings := input["newSettings"].(map[string]any)
		fields, hasFields := input["fieldsToRemove"].([]any)
		if !hasSettings && !hasFields {
			return call, contract.Errorf(contract.ErrInvalidInput, "newSettings or fieldsToRemove is required.")
		}
		body := map[string]any{"job_id": id}
		if hasSettings {
			body["new_settings"] = settings
		}
		if hasFields {
			names := make([]string, 0, len(fields))
			for _, field := range fields {
				text, ok := field.(string)
				if !ok {
					return call, contract.Errorf(contract.ErrInvalidInput, "fieldsToRemove must be an array of strings.")
				}
				names = append(names, text)
			}
			body["fields_to_remove"] = names
		}
		call.method, call.path, call.body = http.MethodPost, databricksJobsBasePath+"/update", body
	case "databricks.delete_job":
		id, err := requiredInt("jobId")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksJobsBasePath+"/delete", map[string]any{"job_id": id}
	case "databricks.run_now_job":
		id, err := requiredInt("jobId")
		if err != nil {
			return call, err
		}
		body := databricksPick(input, map[string]string{
			"jobParameters": "job_parameters", "notebookParams": "notebook_params",
			"pythonNamedParams": "python_named_params", "pythonParams": "python_params",
			"jarParams": "jar_params", "sparkSubmitParams": "spark_submit_params",
			"idempotencyToken": "idempotency_token",
		})
		body["job_id"] = id
		call.method, call.path, call.body = http.MethodPost, databricksJobsBasePath+"/run-now", body
	case "databricks.list_runs":
		call.path = databricksJobsBasePath + "/runs/list"
		call.query = databricksQuery(input, map[string]string{
			"jobId": "job_id", "limit": "limit", "offset": "offset", "runType": "run_type",
			"activeOnly": "active_only", "completedOnly": "completed_only", "expandTasks": "expand_tasks",
			"startTimeFrom": "start_time_from", "startTimeTo": "start_time_to", "pageToken": "page_token",
		})
	case "databricks.get_run_by_id":
		id, err := requiredInt("runId")
		if err != nil {
			return call, err
		}
		call.path = databricksJobsBasePath + "/runs/get"
		call.query = url.Values{"run_id": {strconv.FormatInt(id, 10)}}
	case "databricks.get_run_output":
		id, err := requiredInt("runId")
		if err != nil {
			return call, err
		}
		call.path = databricksJobsBasePath + "/runs/get-output"
		call.query = url.Values{"run_id": {strconv.FormatInt(id, 10)}}
	case "databricks.cancel_run":
		id, err := requiredInt("runId")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksJobsBasePath+"/runs/cancel", map[string]any{"run_id": id}
	case "databricks.submit_run":
		run, err := requiredObject("run")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksJobsBasePath+"/runs/submit", run
	case "databricks.list_clusters":
		call.method = http.MethodPost
		call.path = databricksClustersBase + "/list"
		call.body = databricksPick(input, map[string]string{
			"pageSize": "page_size", "pageToken": "page_token", "filterBy": "filter_by", "sortBy": "sort_by",
		})
	case "databricks.get_cluster":
		id, err := requiredString("clusterId")
		if err != nil {
			return call, err
		}
		call.path = databricksClustersBase + "/get"
		call.query = url.Values{"cluster_id": {id}}
	case "databricks.create_cluster":
		cluster, err := requiredObject("cluster")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksClustersBase+"/create", cluster
	case "databricks.edit_cluster":
		id, err := requiredString("clusterId")
		if err != nil {
			return call, err
		}
		cluster, err := requiredObject("cluster")
		if err != nil {
			return call, err
		}
		cluster["cluster_id"] = id
		call.method, call.path, call.body = http.MethodPost, databricksClustersBase+"/edit", cluster
	case "databricks.start_cluster":
		id, err := requiredString("clusterId")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksClustersBase+"/start", map[string]any{"cluster_id": id}
	case "databricks.permanent_delete_cluster":
		id, err := requiredString("clusterId")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksClustersBase+"/permanent-delete", map[string]any{"cluster_id": id}
	case "databricks.list_cluster_node_types":
		call.path = databricksClustersBase + "/list-node-types"
	case "databricks.list_cluster_zones":
		call.path = databricksClustersBase + "/list-zones"
	case "databricks.list_cluster_spark_versions":
		call.path = databricksClustersBase + "/spark-versions"
	case "databricks.workspace_list":
		path, err := requiredString("path")
		if err != nil {
			return call, err
		}
		call.path = databricksWorkspaceBase + "/list"
		call.query = url.Values{"path": {path}}
	case "databricks.workspace_get_status":
		path, err := requiredString("path")
		if err != nil {
			return call, err
		}
		call.path = databricksWorkspaceBase + "/get-status"
		call.query = url.Values{"path": {path}}
	case "databricks.workspace_export":
		path, err := requiredString("path")
		if err != nil {
			return call, err
		}
		call.path = databricksWorkspaceBase + "/export"
		call.query = databricksQuery(input, map[string]string{"format": "format"})
		call.query.Set("path", path)
		if direct, ok := input["directDownload"].(bool); ok {
			call.query.Set("direct_download", strconv.FormatBool(direct))
		}
	case "databricks.workspace_import":
		path, err := requiredString("path")
		if err != nil {
			return call, err
		}
		content, err := requiredString("content")
		if err != nil {
			return call, err
		}
		body := databricksPick(input, map[string]string{"format": "format", "language": "language", "overwrite": "overwrite"})
		body["path"], body["content"] = path, content
		call.method, call.path, call.body = http.MethodPost, databricksWorkspaceBase+"/import", body
	case "databricks.workspace_mkdirs":
		path, err := requiredString("path")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksWorkspaceBase+"/mkdirs", map[string]any{"path": path}
	case "databricks.workspace_delete":
		path, err := requiredString("path")
		if err != nil {
			return call, err
		}
		body := databricksPick(input, map[string]string{"recursive": "recursive"})
		body["path"] = path
		call.method, call.path, call.body = http.MethodPost, databricksWorkspaceBase+"/delete", body
	case "databricks.create_repo":
		if err := databricksBranchTag(input); err != nil {
			return call, err
		}
		urlValue, err := requiredString("url")
		if err != nil {
			return call, err
		}
		body := databricksPick(input, map[string]string{
			"path": "path", "provider": "provider", "branch": "branch", "tag": "tag", "sparseCheckout": "sparse_checkout",
		})
		body["url"] = urlValue
		call.method, call.path, call.body = http.MethodPost, databricksReposBase, body
	case "databricks.update_repo":
		if err := databricksBranchTag(input); err != nil {
			return call, err
		}
		repoID, err := databricksRepoID(input)
		if err != nil {
			return call, err
		}
		body := databricksPick(input, map[string]string{"branch": "branch", "tag": "tag", "sparseCheckout": "sparse_checkout"})
		if len(body) == 0 {
			return call, contract.Errorf(contract.ErrInvalidInput, "branch, tag, or sparseCheckout is required.")
		}
		call.method, call.path, call.body = http.MethodPatch, databricksReposBase+"/"+providers.JSEncode(repoID), body
	case "databricks.delete_repo":
		repoID, err := databricksRepoID(input)
		if err != nil {
			return call, err
		}
		call.method, call.path = http.MethodDelete, databricksReposBase+"/"+providers.JSEncode(repoID)
	case "databricks.list_secret_scopes":
		call.path = databricksSecretsBase + "/scopes/list"
	case "databricks.list_secrets":
		scope, err := requiredString("scope")
		if err != nil {
			return call, err
		}
		call.path = databricksSecretsBase + "/list"
		call.query = url.Values{"scope": {scope}}
	case "databricks.create_secret_scope":
		scope, err := requiredString("scope")
		if err != nil {
			return call, err
		}
		body := databricksPick(input, map[string]string{
			"scopeBackendType": "scope_backend_type", "backendAzureKeyvault": "backend_azure_keyvault",
			"initialManagePrincipal": "initial_manage_principal",
		})
		body["scope"] = scope
		call.method, call.path, call.body = http.MethodPost, databricksSecretsBase+"/scopes/create", body
	case "databricks.delete_secret_scope":
		scope, err := requiredString("scope")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksSecretsBase+"/scopes/delete", map[string]any{"scope": scope}
	case "databricks.put_secret":
		scope, err := requiredString("scope")
		if err != nil {
			return call, err
		}
		key, err := requiredString("key")
		if err != nil {
			return call, err
		}
		_, hasString := input["stringValue"]
		_, hasBytes := input["bytesValue"]
		if hasString == hasBytes {
			return call, contract.Errorf(contract.ErrInvalidInput, "exactly one of stringValue or bytesValue is required.")
		}
		body := databricksPick(input, map[string]string{"stringValue": "string_value", "bytesValue": "bytes_value"})
		body["scope"], body["key"] = scope, key
		call.method, call.path, call.body = http.MethodPost, databricksSecretsBase+"/put", body
	case "databricks.delete_secret":
		scope, err := requiredString("scope")
		if err != nil {
			return call, err
		}
		key, err := requiredString("key")
		if err != nil {
			return call, err
		}
		call.method, call.path, call.body = http.MethodPost, databricksSecretsBase+"/delete", map[string]any{"scope": scope, "key": key}
	}

	return call, nil
}

func databricksShape(action string, input map[string]any, payload any, secret string) any {
	record, _ := payload.(map[string]any)
	array := func(name string) []any {
		if items, ok := record[name].([]any); ok {
			return items
		}
		return []any{}
	}
	object := func(value any) map[string]any {
		result, _ := value.(map[string]any)
		return result
	}
	stringField := func(source string) (string, bool) {
		value, ok := record[source].(string)
		if ok {
			return providers.ProviderRedactKey(value, secret), true
		}
		return "", false
	}
	numberField := func(source string) (float64, bool) {
		value, ok := record[source].(float64)
		return value, ok
	}
	boolField := func(source string) (bool, bool) {
		value, ok := record[source].(bool)
		return value, ok
	}
	inputField := func(name string) any {
		return providers.ProviderRedactKey(databricksScalar(input[name]), secret)
	}
	requiredString := func(source string) any {
		value, _ := stringField(source)
		return value
	}
	requiredNumber := func(source string) any {
		value, _ := numberField(source)
		return value
	}
	inputInt := func(name string) any {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil || !ok {
			return nil
		}
		return value
	}

	switch action {
	case "databricks.get_current_user":
		return map[string]any{"user": object(payload)}
	case "databricks.list_jobs":
		out := map[string]any{"jobs": array("jobs")}
		if value, ok := boolField("has_more"); ok {
			out["hasMore"] = value
		}
		if value, ok := stringField("next_page_token"); ok {
			out["nextPageToken"] = value
		}
		if value, ok := stringField("prev_page_token"); ok {
			out["prevPageToken"] = value
		}
		return out
	case "databricks.get_job":
		out := map[string]any{"job": object(payload)}
		if value, ok := stringField("next_page_token"); ok {
			out["nextPageToken"] = value
		}
		return out
	case "databricks.create_job":
		return map[string]any{"jobId": requiredNumber("job_id")}
	case "databricks.submit_run":
		return map[string]any{"runId": requiredNumber("run_id")}
	case "databricks.update_job_by_id":
		return map[string]any{"jobId": inputInt("jobId"), "updated": true}
	case "databricks.delete_job":
		return map[string]any{"jobId": inputInt("jobId"), "deleted": true}
	case "databricks.run_now_job":
		out := map[string]any{"runId": requiredNumber("run_id")}
		if value, ok := numberField("number_in_job"); ok {
			out["numberInJob"] = value
		}
		return out
	case "databricks.list_runs":
		out := map[string]any{"runs": array("runs")}
		if value, ok := boolField("has_more"); ok {
			out["hasMore"] = value
		}
		if value, ok := stringField("next_page_token"); ok {
			out["nextPageToken"] = value
		}
		return out
	case "databricks.get_run_by_id":
		return map[string]any{"run": object(payload)}
	case "databricks.get_run_output":
		return map[string]any{"runOutput": object(payload)}
	case "databricks.cancel_run":
		return map[string]any{"runId": inputInt("runId"), "cancelled": true}
	case "databricks.list_clusters":
		out := map[string]any{"clusters": array("clusters")}
		if value, ok := stringField("next_page_token"); ok {
			out["nextPageToken"] = value
		}
		if value, ok := stringField("prev_page_token"); ok {
			out["prevPageToken"] = value
		}
		return out
	case "databricks.get_cluster":
		return map[string]any{"cluster": object(payload)}
	case "databricks.create_cluster":
		return map[string]any{"clusterId": requiredString("cluster_id")}
	case "databricks.edit_cluster":
		return map[string]any{"clusterId": inputField("clusterId"), "edited": true}
	case "databricks.start_cluster":
		return map[string]any{"clusterId": inputField("clusterId"), "started": true}
	case "databricks.permanent_delete_cluster":
		return map[string]any{"clusterId": inputField("clusterId"), "deleted": true}
	case "databricks.list_cluster_node_types":
		return map[string]any{"nodeTypes": array("node_types")}
	case "databricks.list_cluster_zones":
		zones := make([]any, 0, len(array("zones")))
		for _, zone := range array("zones") {
			if text, ok := zone.(string); ok {
				zones = append(zones, providers.ProviderRedactKey(text, secret))
			}
		}
		out := map[string]any{"zones": zones}
		if value, ok := stringField("default_zone"); ok {
			out["defaultZone"] = value
		}
		return out
	case "databricks.list_cluster_spark_versions":
		return map[string]any{"versions": array("versions")}
	case "databricks.workspace_list":
		return map[string]any{"objects": array("objects")}
	case "databricks.workspace_get_status":
		return map[string]any{"object": object(payload)}
	case "databricks.workspace_export":
		out := map[string]any{}
		if value, ok := stringField("content"); ok {
			out["content"] = value
		}
		if value, ok := stringField("file_type"); ok {
			out["fileType"] = value
		}
		return out
	case "databricks.workspace_import":
		return map[string]any{"path": inputField("path"), "imported": true}
	case "databricks.workspace_mkdirs":
		return map[string]any{"path": inputField("path"), "created": true}
	case "databricks.workspace_delete":
		return map[string]any{"path": inputField("path"), "deleted": true}
	case "databricks.create_repo", "databricks.update_repo":
		return map[string]any{"repo": object(payload)}
	case "databricks.delete_repo":
		return map[string]any{"repoId": inputField("repoId"), "deleted": true}
	case "databricks.list_secret_scopes":
		return map[string]any{"scopes": array("scopes")}
	case "databricks.list_secrets":
		return map[string]any{"secrets": array("secrets")}
	case "databricks.create_secret_scope":
		return map[string]any{"scope": inputField("scope"), "created": true}
	case "databricks.delete_secret_scope":
		return map[string]any{"scope": inputField("scope"), "deleted": true}
	case "databricks.put_secret":
		return map[string]any{"scope": inputField("scope"), "key": inputField("key"), "updated": true}
	case "databricks.delete_secret":
		return map[string]any{"scope": inputField("scope"), "key": inputField("key"), "deleted": true}
	default:
		return payload
	}
}

func databricksQuery(input map[string]any, mapping map[string]string) url.Values {
	query := url.Values{}
	for inputKey, queryKey := range mapping {
		if text := databricksScalar(input[inputKey]); text != "" {
			query.Set(queryKey, text)
		}
	}

	return query
}

func databricksPick(input map[string]any, mapping map[string]string) map[string]any {
	body := make(map[string]any, len(mapping))
	for inputKey, bodyKey := range mapping {
		if value, ok := input[inputKey]; ok && value != nil {
			body[bodyKey] = value
		}
	}

	return body
}

func databricksScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}

func databricksRepoID(input map[string]any) (string, error) {
	switch value := input["repoId"].(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "repoId must be a non-empty string or positive integer.")
		}
		return value, nil
	case float64, int:
		id, ok, err := providers.ProviderOptionalInt(input, "repoId")
		if err != nil || !ok || id < 1 {
			return "", contract.Errorf(contract.ErrInvalidInput, "repoId must be a positive integer.")
		}
		return strconv.Itoa(id), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "repoId must be a string or positive integer.")
	}
}

func databricksBranchTag(input map[string]any) error {
	if providers.ProviderOptionalString(input, "branch") != "" && providers.ProviderOptionalString(input, "tag") != "" {
		return contract.Errorf(contract.ErrInvalidInput, "branch and tag cannot both be set.")
	}

	return nil
}

func databricksErrorMessage(raw []byte, secret string) string {
	record, _ := providers.ProviderJSONObject(raw, "Databricks")
	code, _ := record["error_code"].(string)
	message, _ := record["message"].(string)
	if message == "" {
		message, _ = record["detail"].(string)
	}
	if message == "" {
		message, _ = record["error"].(string)
	}
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if code != "" && message != "" {
		message = code + ": " + message
	} else if message == "" {
		message = code
	}

	return providers.ProviderRedactKey(message, secret)
}
