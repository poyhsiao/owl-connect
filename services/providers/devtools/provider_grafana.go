package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"app/services/contract"
	"app/services/providers"
)

const (
	grafanaAnnotationFolder = "grafana.app/folder"
	grafanaDefaultNamespace = "default"
)

var grafanaAPIGroups = map[string]string{
	"folders":    "folder.grafana.app",
	"dashboards": "dashboard.grafana.app",
}

var grafanaVersionPreference = []string{"v1", "v1beta1", "v0alpha1"}

var (
	grafanaVersionMu    sync.Mutex
	grafanaVersionCache = map[string]string{}
)

type grafanaExecutor struct {
	client          *http.Client
	allowPrivateNet bool
}

func NewGrafanaExecutor() *grafanaExecutor {
	return &grafanaExecutor{client: http.DefaultClient, allowPrivateNet: providers.AllowPrivateNetwork()}
}

type grafanaCredential struct {
	providers.APIKeyCredential
	BaseURL string `json:"baseUrl"`
}

func (e *grafanaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, ok := grafanaSupportedActions[req.ActionID]; !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential grafanaCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Grafana Connection credential must be JSON with an apiKey and baseUrl.")
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Grafana", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := providers.ResolveProviderBaseURL(credential.BaseURL, "Grafana", e.allowPrivateNet)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Grafana baseUrl must use https.")
	}
	headers := map[string]string{"Authorization": "Bearer " + secret}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	switch req.ActionID {
	case "grafana.list_folders":
		apiPath := e.apiPath(ctx, baseURL, "folders", input, headers)
		query := url.Values{}
		grafanaAddNumberQuery(query, "limit", input["limit"])
		if text := providers.ProviderOptionalString(input, "continueToken"); text != "" {
			query.Set("continue", text)
		}
		payload, err := e.call(ctx, http.MethodGet, baseURL+apiPath, query, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		record := grafanaRecord(payload)
		metadata := grafanaRecord(record["metadata"])
		items := grafanaObjectArray(record["items"])
		folders := make([]any, 0, len(items))
		for _, item := range items {
			folders = append(folders, grafanaNormalizeResource(item, "parentUid"))
		}
		return map[string]any{
			"folders":       folders,
			"continueToken": grafanaOptionalString(metadata["continue"]),
			"raw":           record,
		}, nil

	case "grafana.get_folder", "grafana.create_folder", "grafana.update_folder", "grafana.delete_folder":
		apiPath := e.apiPath(ctx, baseURL, "folders", input, headers)
		var body any
		method, suffix := http.MethodGet, ""
		switch req.ActionID {
		case "grafana.get_folder":
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			suffix = "/" + providers.JSEncode(uid)
		case "grafana.create_folder":
			method = http.MethodPost
			body, err = grafanaFolderBody(input, "")
			if err != nil {
				return nil, err
			}
		case "grafana.update_folder":
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			method, suffix = http.MethodPut, "/"+providers.JSEncode(uid)
			body, err = grafanaFolderBody(input, uid)
			if err != nil {
				return nil, err
			}
		case "grafana.delete_folder":
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			method, suffix = http.MethodDelete, "/"+providers.JSEncode(uid)
		}
		payload, err := e.call(ctx, method, baseURL+apiPath+suffix, nil, body, headers, secret)
		if err != nil {
			return nil, err
		}
		if method == http.MethodDelete {
			return map[string]any{"deleted": true, "raw": payload}, nil
		}
		return map[string]any{"folder": grafanaNormalizeResource(payload, "parentUid")}, nil

	case "grafana.search_dashboards":
		query := url.Values{}
		if text := providers.ProviderOptionalString(input, "query"); text != "" {
			query.Set("query", text)
		}
		if text := providers.ProviderOptionalString(input, "type"); text != "" {
			query.Set("type", text)
		}
		grafanaAddBoolQuery(query, "starred", input["starred"])
		grafanaAddNumberQuery(query, "limit", input["limit"])
		grafanaAddNumberQuery(query, "page", input["page"])
		for _, pair := range [][2]string{
			{"tag", "tags"}, {"dashboardUIDs", "dashboardUids"}, {"folderUIDs", "folderUids"},
		} {
			for _, value := range grafanaStringArray(input[pair[1]]) {
				query.Add(pair[0], value)
			}
		}
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/search", query, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		items := grafanaObjectArray(payload)
		results := make([]any, 0, len(items))
		for _, item := range items {
			copyItem := make(map[string]any, len(item)+7)
			for k, v := range item {
				copyItem[k] = v
			}
			copyItem["id"] = grafanaOptionalNumber(item["id"])
			for _, key := range []string{"uid", "title", "type", "url"} {
				copyItem[key] = grafanaOptionalString(item[key])
			}
			copyItem["isStarred"] = grafanaOptionalBool(item["isStarred"])
			results = append(results, copyItem)
		}
		return map[string]any{"results": results, "raw": results}, nil

	case "grafana.get_dashboard", "grafana.create_dashboard", "grafana.update_dashboard", "grafana.delete_dashboard":
		apiPath := e.apiPath(ctx, baseURL, "dashboards", input, headers)
		var body any
		method, suffix := http.MethodGet, ""
		switch req.ActionID {
		case "grafana.get_dashboard":
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			suffix = "/" + providers.JSEncode(uid)
		case "grafana.create_dashboard":
			method = http.MethodPost
			body, err = grafanaDashboardBody(input, "")
			if err != nil {
				return nil, err
			}
		case "grafana.update_dashboard":
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			method, suffix = http.MethodPut, "/"+providers.JSEncode(uid)
			body, err = grafanaDashboardBody(input, uid)
			if err != nil {
				return nil, err
			}
		case "grafana.delete_dashboard":
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			method, suffix = http.MethodDelete, "/"+providers.JSEncode(uid)
		}
		payload, err := e.call(ctx, method, baseURL+apiPath+suffix, nil, body, headers, secret)
		if err != nil {
			return nil, err
		}
		if method == http.MethodDelete {
			return map[string]any{"deleted": true, "raw": payload}, nil
		}
		return map[string]any{"dashboard": grafanaNormalizeResource(payload, "folderUid")}, nil

	case "grafana.list_data_sources":
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/datasources", nil, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		items := grafanaObjectArray(payload)
		dataSources := make([]any, 0, len(items))
		for _, item := range items {
			dataSources = append(dataSources, grafanaNormalizeDataSource(item))
		}
		return map[string]any{"dataSources": dataSources, "raw": items}, nil

	case "grafana.get_data_source":
		uid, err := grafanaRequireString(input, "uid")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/datasources/uid/"+providers.JSEncode(uid), nil, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"dataSource": grafanaNormalizeDataSource(payload)}, nil

	case "grafana.create_data_source", "grafana.update_data_source":
		source, err := grafanaRequireObject(input, "dataSource")
		if err != nil {
			return nil, err
		}
		method, target := http.MethodPost, baseURL+"/api/datasources"
		if req.ActionID == "grafana.update_data_source" {
			uid, err := grafanaRequireString(input, "uid")
			if err != nil {
				return nil, err
			}
			method, target = http.MethodPut, target+"/uid/"+providers.JSEncode(uid)
		}
		payload, err := e.call(ctx, method, target, nil, source, headers, secret)
		if err != nil {
			return nil, err
		}
		record := grafanaRecord(payload)
		nested := record["datasource"]
		if nested == nil {
			nested = payload
		}
		return map[string]any{"dataSource": grafanaNormalizeDataSource(nested), "raw": record}, nil

	case "grafana.delete_data_source":
		uid, err := grafanaRequireString(input, "uid")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, http.MethodDelete, baseURL+"/api/datasources/uid/"+providers.JSEncode(uid), nil, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "raw": payload}, nil

	case "grafana.list_alert_rules":
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/v1/provisioning/alert-rules", nil, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"alertRules": grafanaObjectArray(payload)}, nil

	case "grafana.get_alert_rule":
		uid, err := grafanaRequireString(input, "uid")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/v1/provisioning/alert-rules/"+providers.JSEncode(uid), nil, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"alertRule": grafanaRecord(payload)}, nil

	case "grafana.list_alert_instances":
		query := url.Values{}
		grafanaAddBoolQuery(query, "active", input["active"])
		grafanaAddBoolQuery(query, "silenced", input["silenced"])
		grafanaAddBoolQuery(query, "inhibited", input["inhibited"])
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/alertmanager/grafana/api/v2/alerts", query, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"alertInstances": grafanaObjectArray(payload)}, nil

	case "grafana.list_contact_points":
		payload, err := e.call(ctx, http.MethodGet, baseURL+"/api/v1/provisioning/contact-points", nil, nil, headers, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"contactPoints": grafanaObjectArray(payload)}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

var grafanaSupportedActions = map[string]bool{
	"grafana.list_folders":         true,
	"grafana.get_folder":           true,
	"grafana.create_folder":        true,
	"grafana.update_folder":        true,
	"grafana.delete_folder":        true,
	"grafana.search_dashboards":    true,
	"grafana.get_dashboard":        true,
	"grafana.create_dashboard":     true,
	"grafana.update_dashboard":     true,
	"grafana.delete_dashboard":     true,
	"grafana.list_data_sources":    true,
	"grafana.get_data_source":      true,
	"grafana.create_data_source":   true,
	"grafana.update_data_source":   true,
	"grafana.delete_data_source":   true,
	"grafana.list_alert_rules":     true,
	"grafana.get_alert_rule":       true,
	"grafana.list_alert_instances": true,
	"grafana.list_contact_points":  true,
}

func (e *grafanaExecutor) call(
	ctx context.Context, method, target string, query url.Values, body any,
	headers map[string]string, secret string,
) (any, error) {
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	decoded, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		errorMessage := providers.ProviderErrorMessage(decoded)
		if errorMessage == "" {
			errorMessage = "Grafana request failed with HTTP " + strconv.Itoa(status)
		}
		message := providers.ProviderRedactKey(errorMessage, secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound ||
			status == http.StatusConflict || status == http.StatusPreconditionFailed ||
			status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	return decoded, nil
}

func (e *grafanaExecutor) apiPath(
	ctx context.Context, baseURL, resource string,
	input map[string]any, headers map[string]string,
) string {
	namespace := providers.ProviderOptionalString(input, "namespace")
	if strings.TrimSpace(namespace) == "" {
		namespace = grafanaDefaultNamespace
	}
	group := grafanaAPIGroups[resource]
	version := e.apiVersion(ctx, baseURL, group, headers)
	return "/apis/" + group + "/" + version + "/namespaces/" + providers.JSEncode(namespace) + "/" + resource
}

func (e *grafanaExecutor) apiVersion(
	ctx context.Context, baseURL, group string, headers map[string]string,
) string {
	cacheKey := baseURL + "|" + group
	grafanaVersionMu.Lock()
	if cached, ok := grafanaVersionCache[cacheKey]; ok {
		grafanaVersionMu.Unlock()
		return cached
	}
	grafanaVersionMu.Unlock()

	version := grafanaDefaultVersion
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     baseURL + "/apis/" + group,
		Headers: headers,
	})
	if err == nil && status >= 200 && status < 300 {
		if payload, decodeErr := providers.ProviderJSONValue(raw); decodeErr == nil {
			served := map[string]bool{}
			for _, entry := range grafanaObjectArray(grafanaRecord(payload)["versions"]) {
				if v, ok := entry["version"].(string); ok && v != "" {
					served[v] = true
				}
			}
			for _, candidate := range grafanaVersionPreference {
				if served[candidate] {
					version = candidate
					break
				}
			}
		}
	}
	grafanaVersionMu.Lock()
	if len(grafanaVersionCache) >= 256 {
		for key := range grafanaVersionCache {
			delete(grafanaVersionCache, key)
			break
		}
	}
	grafanaVersionCache[cacheKey] = version
	grafanaVersionMu.Unlock()
	return version
}

const grafanaDefaultVersion = "v1"

func grafanaFolderBody(input map[string]any, fallbackUID string) (map[string]any, error) {
	title, err := grafanaRequireString(input, "title")
	if err != nil {
		return nil, err
	}
	metadata := map[string]any{}
	if uid := providers.ProviderOptionalString(input, "uid"); uid != "" {
		metadata["name"] = uid
	} else if fallbackUID != "" {
		metadata["name"] = fallbackUID
	}
	if generate := providers.ProviderOptionalString(input, "generateName"); generate != "" {
		metadata["generateName"] = generate
	}
	if version := providers.ProviderOptionalString(input, "resourceVersion"); version != "" {
		metadata["resourceVersion"] = version
	}
	if parent := providers.ProviderOptionalString(input, "parentUid"); parent != "" {
		metadata["annotations"] = map[string]any{grafanaAnnotationFolder: parent}
	}
	return map[string]any{"metadata": metadata, "spec": map[string]any{"title": title}}, nil
}

func grafanaDashboardBody(input map[string]any, fallbackUID string) (map[string]any, error) {
	spec, err := grafanaRequireObject(input, "spec")
	if err != nil {
		return nil, err
	}
	metadata := map[string]any{}
	if uid := providers.ProviderOptionalString(input, "uid"); uid != "" {
		metadata["name"] = uid
	} else if fallbackUID != "" {
		metadata["name"] = fallbackUID
	}
	if generate := providers.ProviderOptionalString(input, "generateName"); generate != "" {
		metadata["generateName"] = generate
	}
	if version := providers.ProviderOptionalString(input, "resourceVersion"); version != "" {
		metadata["resourceVersion"] = version
	}
	if folder := providers.ProviderOptionalString(input, "folderUid"); folder != "" {
		metadata["annotations"] = map[string]any{grafanaAnnotationFolder: folder}
	}
	return map[string]any{"metadata": metadata, "spec": spec}, nil
}

func grafanaNormalizeResource(value any, parentKey string) map[string]any {
	record := grafanaRecord(value)
	metadata := grafanaRecord(record["metadata"])
	spec := grafanaRecord(record["spec"])
	annotations := grafanaRecord(metadata["annotations"])
	uid := grafanaOptionalString(metadata["name"])
	if uid == nil {
		uid = grafanaOptionalString(metadata["uid"])
	}
	return map[string]any{
		"uid":             uid,
		"title":           grafanaOptionalString(spec["title"]),
		"namespace":       grafanaOptionalString(metadata["namespace"]),
		"resourceVersion": grafanaOptionalString(metadata["resourceVersion"]),
		parentKey:         grafanaOptionalString(annotations[grafanaAnnotationFolder]),
		"raw":             record,
	}
}

func grafanaNormalizeDataSource(value any) map[string]any {
	record := grafanaRecord(value)
	result := make(map[string]any, len(record)+7)
	for k, v := range record {
		result[k] = v
	}
	result["id"] = grafanaOptionalNumber(record["id"])
	for _, key := range []string{"uid", "name", "type", "access", "url"} {
		result[key] = grafanaOptionalString(record[key])
	}
	result["isDefault"] = grafanaOptionalBool(record["isDefault"])
	result["readOnly"] = grafanaOptionalBool(record["readOnly"])
	return result
}

func grafanaRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}
	return record
}

func grafanaObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func grafanaStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, text)
		}
	}
	return out
}

func grafanaRequireString(input map[string]any, name string) (string, error) {
	return providers.ProviderInputString(input, name)
}

func grafanaRequireObject(input map[string]any, name string) (map[string]any, error) {
	value, ok := input[name].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s object is required.", name)
	}
	return value, nil
}

func grafanaOptionalString(value any) any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}
	return text
}

func grafanaOptionalNumber(value any) any {
	number, ok := value.(float64)
	if !ok {
		return nil
	}
	return number
}

func grafanaOptionalBool(value any) any {
	boolean, ok := value.(bool)
	if !ok {
		return nil
	}
	return boolean
}

func grafanaAddNumberQuery(query url.Values, name string, value any) {
	number, ok := value.(float64)
	if ok {
		query.Set(name, strconv.FormatFloat(number, 'f', -1, 64))
	}
}

func grafanaAddBoolQuery(query url.Values, name string, value any) {
	boolean, ok := value.(bool)
	if ok {
		query.Set(name, strconv.FormatBool(boolean))
	}
}
