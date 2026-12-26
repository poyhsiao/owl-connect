package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	roboflowAPIBaseURL     = "https://api.roboflow.com"
	roboflowDetectBaseURL  = "https://detect.roboflow.com"
	roboflowValidationPath = "/"
)

type roboflowExecutor struct {
	client    *http.Client
	baseURL   string
	detectURL string
}

func NewRoboflowExecutor() *roboflowExecutor {
	return &roboflowExecutor{client: http.DefaultClient, baseURL: roboflowAPIBaseURL, detectURL: roboflowDetectBaseURL}
}

var roboflowActions = map[string]bool{
	"roboflow.list_projects": true, "roboflow.get_project_versions": true,
	"roboflow.get_version": true, "roboflow.detect_objects": true,
	"roboflow.run_workflow": true, "roboflow.run_saved_workflow": true,
	"roboflow.validate_workflow": true, "roboflow.describe_workflow_interface": true,
	"roboflow.get_workflow_schema": true, "roboflow.get_execution_engine_versions": true,
	"roboflow.get_server_info": true, "roboflow.get_server_metrics": true,
}

func (e *roboflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !roboflowActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Roboflow")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	call := providers.ProviderCall{Method: http.MethodGet}
	query := url.Values{}
	normalize := req.ActionID
	switch req.ActionID {
	case "roboflow.list_projects":
		query.Set("api_key", secret)
		call.URL = providers.ProviderURL(e.baseURL, roboflowValidationPath, query)
	case "roboflow.get_project_versions":
		path, err := roboflowWorkspaceProject(input)
		if err != nil {
			return nil, err
		}
		query.Set("api_key", secret)
		call.URL = providers.ProviderURL(e.baseURL, path, query)
	case "roboflow.get_version":
		path, err := roboflowWorkspaceProject(input)
		if err != nil {
			return nil, err
		}
		version, ok, err := providers.ProviderOptionalNumber(input, "version")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "version must be a number.")
		}
		path += "/" + strconv.FormatFloat(version, 'f', -1, 64)
		query.Set("api_key", secret)
		call.URL = providers.ProviderURL(e.baseURL, path, query)
	case "roboflow.detect_objects":
		project, err := providers.ProviderInputString(input, "project")
		if err != nil {
			return nil, err
		}
		version, ok, err := providers.ProviderOptionalNumber(input, "version")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "version must be a number.")
		}
		query.Set("api_key", secret)
		for inputKey, queryKey := range map[string]string{"imageUrl": "image", "confidence": "confidence", "overlap": "overlap"} {
			if value, ok := input[inputKey]; ok && value != nil {
				query.Set(queryKey, providers.ProviderStringValue(value))
			}
		}
		call.Method = http.MethodPost
		call.URL = providers.ProviderURL(e.detectURL, "/"+url.PathEscape(project)+"/"+strconv.FormatFloat(version, 'f', -1, 64), query)
		if image := providers.ProviderOptionalString(input, "imageBase64"); image != "" {
			call.Form = url.Values{"imageBase64": {image}}
		}
	case "roboflow.run_workflow":
		spec, ok, err := providers.ProviderOptionalObject(input, "specification")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "specification must be an object.")
		}
		inputs, ok, err := providers.ProviderOptionalObject(input, "inputs")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inputs must be an object.")
		}
		body := map[string]any{"api_key": secret, "specification": spec, "inputs": inputs}
		roboflowCopyFields(body, input, map[string]string{
			"workflowId": "workflow_id", "excludedFields": "excluded_fields",
			"enableProfiling": "enable_profiling", "isPreview": "is_preview",
		})
		call.Method = http.MethodPost
		call.URL = e.detectURL + "/workflows/run"
		call.Body = body
	case "roboflow.run_saved_workflow":
		workspace, err := providers.ProviderInputString(input, "workspace")
		if err != nil {
			return nil, err
		}
		workflowID, err := providers.ProviderInputString(input, "workflowId")
		if err != nil {
			return nil, err
		}
		inputs, ok, err := providers.ProviderOptionalObject(input, "inputs")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inputs must be an object.")
		}
		body := map[string]any{"api_key": secret, "inputs": inputs}
		roboflowCopyFields(body, input, map[string]string{
			"useCache": "use_cache", "workflowVersionId": "workflow_version_id",
			"excludedFields": "excluded_fields", "enableProfiling": "enable_profiling",
		})
		call.Method = http.MethodPost
		call.URL = e.detectURL + "/infer/workflows/" + url.PathEscape(workspace) + "/" + url.PathEscape(workflowID)
		call.Body = body
	case "roboflow.validate_workflow":
		spec, ok, err := providers.ProviderOptionalObject(input, "specification")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "specification must be an object.")
		}
		query.Set("api_key", secret)
		call.Method = http.MethodPost
		call.URL = providers.ProviderURL(e.detectURL, "/workflows/validate", query)
		call.Body = spec
	case "roboflow.describe_workflow_interface":
		spec, hasSpec, err := providers.ProviderOptionalObject(input, "specification")
		if err != nil {
			return nil, err
		}
		workspace := providers.ProviderOptionalString(input, "workspace")
		workflowID := providers.ProviderOptionalString(input, "workflowId")
		path := "/workflows/describe_interface"
		var body map[string]any
		if hasSpec {
			body = map[string]any{"api_key": secret, "specification": spec}
		} else {
			path = "/" + url.PathEscape(workspace) + "/workflows/" + url.PathEscape(workflowID) + "/describe_interface"
			body = map[string]any{"api_key": secret}
			roboflowCopyFields(body, input, map[string]string{
				"useCache": "use_cache", "workflowVersionId": "workflow_version_id",
			})
		}
		call.Method = http.MethodPost
		call.URL = e.detectURL + path
		call.Body = body
	case "roboflow.get_workflow_schema", "roboflow.get_execution_engine_versions", "roboflow.get_server_info":
		path := map[string]string{
			"roboflow.get_workflow_schema":           "/workflows/definition/schema",
			"roboflow.get_execution_engine_versions": "/workflows/execution_engine/versions",
			"roboflow.get_server_info":               "/info",
		}[req.ActionID]
		call.URL = e.detectURL + path
	case "roboflow.get_server_metrics":
		call.URL = e.detectURL + "/metrics"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Roboflow"), secret)
	}
	if req.ActionID == "roboflow.get_server_metrics" {
		return map[string]any{"metricsText": string(raw)}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		record = map[string]any{}
	}
	switch normalize {
	case "roboflow.list_projects":
		workspace, _ := record["workspace"].(string)
		projects := roboflowProjects(record)
		return map[string]any{"workspace": workspace, "projects": projects}, nil
	case "roboflow.get_project_versions":
		name := providers.ProviderOptionalString(input, "project")
		project := record["project"]
		if projectMap, ok := project.(map[string]any); ok {
			project = roboflowNormalizeProject(projectMap, name)
		}
		versions, _ := record["versions"].([]any)
		return map[string]any{"project": project, "versions": versions}, nil
	case "roboflow.get_version":
		version := record["version"]
		if version == nil {
			version = record
		}
		return map[string]any{"version": version}, nil
	case "roboflow.detect_objects":
		predictions, _ := record["predictions"].([]any)
		image, _ := record["image"].(map[string]any)
		timeSeconds, _, _ := providers.ProviderOptionalNumber(map[string]any{"v": record["time"]}, "v")
		return map[string]any{"predictions": predictions, "image": image, "timeSeconds": timeSeconds, "raw": record}, nil
	case "roboflow.run_workflow", "roboflow.run_saved_workflow":
		outputs, _ := record["outputs"].([]any)
		trace := record["profiler_trace"]
		return map[string]any{"outputs": outputs, "profilerTrace": trace, "raw": record}, nil
	case "roboflow.validate_workflow":
		statusText, _ := record["status"].(string)
		return map[string]any{"status": statusText, "raw": record}, nil
	case "roboflow.describe_workflow_interface":
		return map[string]any{
			"inputs": record["inputs"], "outputs": record["outputs"],
			"typingHints": record["typing_hints"], "kindsSchemas": record["kinds_schemas"],
			"raw": record,
		}, nil
	case "roboflow.get_workflow_schema":
		schema, _ := record["schema"].(map[string]any)
		return map[string]any{"schema": schema, "raw": record}, nil
	case "roboflow.get_execution_engine_versions":
		versions, _ := record["versions"].([]any)
		return map[string]any{"versions": versions, "raw": record}, nil
	default:
		return map[string]any{
			"name": record["name"], "version": record["version"],
			"uuid": record["uuid"], "raw": record,
		}, nil
	}
}

func roboflowWorkspaceProject(input map[string]any) (string, error) {
	workspace, err := providers.ProviderInputString(input, "workspace")
	if err != nil {
		return "", err
	}
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return "", err
	}
	return "/" + url.PathEscape(workspace) + "/" + url.PathEscape(project), nil
}

func roboflowCopyFields(body, input map[string]any, mapping map[string]string) {
	for from, to := range mapping {
		if value, ok := input[from]; ok && value != nil {
			body[to] = value
		}
	}
}

func roboflowProjects(record map[string]any) []map[string]any {
	projects, ok := record["projects"].([]any)
	if ok {
		out := make([]map[string]any, 0, len(projects))
		for index, item := range projects {
			entry, _ := item.(map[string]any)
			out = append(out, roboflowNormalizeProject(entry, strconv.Itoa(index)))
		}
		return out
	}
	object, ok := record["projects"].(map[string]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(object))
	for id, item := range object {
		entry, _ := item.(map[string]any)
		out = append(out, roboflowNormalizeProject(entry, id))
	}
	return out
}

func roboflowNormalizeProject(record map[string]any, fallbackID string) map[string]any {
	id := roboflowStringField(record, "id", "project", "project_id")
	if id == "" {
		id = fallbackID
	}
	name := roboflowStringField(record, "name", "project_name", "projectName")
	kind := roboflowStringField(record, "type", "project_type", "annotation")
	return map[string]any{"id": id, "name": name, "type": kind, "raw": record}
}

func roboflowStringField(record map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
