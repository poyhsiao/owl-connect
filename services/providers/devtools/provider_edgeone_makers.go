package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	edgeOneMakersChinaBaseURL  = "https://pages-api.cloud.tencent.com/v1"
	edgeOneMakersGlobalBaseURL = "https://pages-api.edgeone.ai/v1"
)

type edgeOneMakersCredential struct {
	APIKey              string `json:"apiKey"`
	Region              string `json:"region"`
	AllowPrivateNetwork bool
}

type edgeOneMakersExecutor struct {
	client              *http.Client
	chinaURL            string
	globalURL           string
	AllowPrivateNetwork bool
}

func NewEdgeOneMakersExecutor() *edgeOneMakersExecutor {
	return &edgeOneMakersExecutor{
		client:              http.DefaultClient,
		chinaURL:            edgeOneMakersChinaBaseURL,
		globalURL:           edgeOneMakersGlobalBaseURL,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *edgeOneMakersExecutor) resolveCredential(credentials string) (edgeOneMakersCredential, error) {
	credential := edgeOneMakersCredential{AllowPrivateNetwork: e.AllowPrivateNetwork}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return edgeOneMakersCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The EdgeOne Makers Connection credential must be JSON with an apiKey and region.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.Region = strings.TrimSpace(credential.Region)
	if credential.APIKey == "" {
		return edgeOneMakersCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The EdgeOne Makers Connection credential needs an apiKey.")
	}
	if credential.Region != "china" && credential.Region != "global" {
		return edgeOneMakersCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "region must be china or global.")
	}

	return credential, nil
}

func (e *edgeOneMakersExecutor) baseURL(region string) string {
	if region == "china" {
		return e.chinaURL
	}

	return e.globalURL
}

func (e *edgeOneMakersExecutor) makersRequest(ctx context.Context, credential edgeOneMakersCredential, action string, body map[string]any) (map[string]any, error) {
	payload := make(map[string]any, len(body)+1)
	payload["Action"] = action
	for key, value := range body {
		payload[key] = value
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL(credential.Region),
		Body:   payload,
		Headers: map[string]string{
			"authorization": "Bearer " + credential.APIKey,
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	var envelope map[string]any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EdgeOne Makers returned malformed JSON.")
		}
	}
	code, hasCode := envelope["Code"]
	success := !hasCode || code == float64(0) || code == "0"
	var response map[string]any
	if data, ok := envelope["Data"].(map[string]any); ok {
		if inner, ok := data["Response"].(map[string]any); ok {
			response = inner
		}
	}
	if nested, ok := response["Error"].(map[string]any); ok {
		return nil, providers.ProviderRedactError(edgeOneMakersError(nested, status), credential.APIKey)
	}
	if !success || status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(edgeOneMakersError(envelope, status), credential.APIKey)
	}

	return response, nil
}

func edgeOneMakersError(record map[string]any, status int) error {
	code, _ := record["Code"].(string)
	message, _ := record["Message"].(string)
	if message == "" {
		message = fmt.Sprintf("EdgeOne Makers request failed with HTTP %d.", status)
	}
	switch {
	case code == "105":
		return &contract.RuntimeError{Code: "provider_error", Status: 502, Message: message}
	case code == "110" || status == http.StatusTooManyRequests:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case strings.Contains(code, "Invalid"):
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		if status < 400 {
			status = 502
		}
		return providers.ProviderStatusError(status, message)
	}
}

func edgeOneMakersObjects(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func edgeOneMakersString(record map[string]any, key string) string {
	text, _ := record[key].(string)

	return text
}

func edgeOneMakersNormalizeProject(record map[string]any) map[string]any {
	project := map[string]any{
		"projectId":  edgeOneMakersString(record, "ProjectId"),
		"name":       edgeOneMakersString(record, "Name"),
		"status":     edgeOneMakersString(record, "Status"),
		"createdOn":  edgeOneMakersString(record, "CreatedOn"),
		"modifiedOn": edgeOneMakersString(record, "ModifiedOn"),
	}
	switch area := record["Area"]; area {
	case "mainland", "overseas", "global":
		project["area"] = area
	}
	if domain := edgeOneMakersString(record, "PresetDomain"); domain != "" {
		project["presetDomain"] = domain
	}

	return project
}

func edgeOneMakersNormalizeDeployment(record map[string]any) map[string]any {
	deployment := map[string]any{
		"deploymentId": edgeOneMakersString(record, "DeploymentId"),
		"projectId":    edgeOneMakersString(record, "ProjectId"),
		"env":          "Production",
	}
	if record["Env"] == "Preview" {
		deployment["env"] = "Preview"
	}
	for inputKey, field := range map[string]string{"Status": "status", "PreviewUrl": "previewUrl", "Code": "code", "CreatedOn": "createdOn", "ModifiedOn": "modifiedOn"} {
		if value := edgeOneMakersString(record, inputKey); value != "" {
			deployment[field] = value
		}
	}

	return deployment
}

func edgeOneMakersPagination(input map[string]any) (int, int, error) {
	page := 0
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return 0, 0, err
	} else if ok {
		if value < 0 {
			return 0, 0, contract.Errorf(contract.ErrInvalidInput, "page must be a non-negative integer.")
		}
		page = value
	}
	pageSize := 20
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return 0, 0, err
	} else if ok {
		if value < 0 {
			return 0, 0, contract.Errorf(contract.ErrInvalidInput, "pageSize must be a non-negative integer.")
		}
		pageSize = value
	}

	return page, pageSize, nil
}

func edgeOneMakersOrder(input map[string]any) (string, string) {
	order, _ := input["order"].(map[string]any)
	field, _ := order["field"].(string)
	direction, _ := order["direction"].(string)

	return field, direction
}

func edgeOneMakersCount(value any, fallback int) (int, error) {
	if value == nil {
		return fallback, nil
	}
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) || number < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "EdgeOne Makers returned an invalid count.")
	}

	return int(number), nil
}

func (e *edgeOneMakersExecutor) fetchProject(ctx context.Context, credential edgeOneMakersCredential, projectID string) (map[string]any, error) {
	response, err := e.makersRequest(ctx, credential, "DescribePagesProjects", map[string]any{
		"Filters": []any{map[string]any{"Name": "ProjectId", "Values": []string{projectID}}},
		"Offset":  0,
		"Limit":   1,
	})
	if err != nil {
		return nil, err
	}
	for _, record := range edgeOneMakersObjects(response["Projects"]) {
		if edgeOneMakersString(record, "ProjectId") == projectID {
			return edgeOneMakersNormalizeProject(record), nil
		}
	}

	return nil, &contract.RuntimeError{Code: "provider_error", Status: 404, Message: "EdgeOne Makers project was not found."}
}

func (e *edgeOneMakersExecutor) resolveAccessURL(ctx context.Context, credential edgeOneMakersCredential, deployment map[string]any) (string, error) {
	project, err := e.fetchProject(ctx, credential, edgeOneMakersString(deployment, "projectId"))
	if err != nil {
		return "", err
	}
	rawHost := ""
	if deployment["env"] == "Production" {
		for _, domain := range edgeOneMakersObjects(project["CustomDomains"]) {
			if domain["Status"] == "Pass" {
				if candidate := edgeOneMakersString(domain, "Domain"); candidate != "" {
					rawHost = candidate
					break
				}
			}
		}
		if rawHost == "" {
			rawHost = edgeOneMakersString(project, "presetDomain")
		}
	} else {
		rawHost = edgeOneMakersString(deployment, "previewUrl")
	}
	if rawHost == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "EdgeOne Makers deployment succeeded without an access URL.")
	}
	if !strings.Contains(rawHost, "://") {
		rawHost = "https://" + rawHost
	}
	parsed, err := url.Parse(rawHost)
	if err != nil || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "EdgeOne Makers returned an invalid URL.")
	}
	accessURL := "https://" + parsed.Host
	if parsed.Path != "/" {
		accessURL += parsed.Path
	}
	if project["IsTld"] == float64(1) || project["IsTld"] == "1" {
		return accessURL, nil
	}
	tokenResponse, err := e.makersRequest(ctx, credential, "DescribePagesEncipherToken", map[string]any{"Text": parsed.Hostname()})
	if err != nil {
		return "", err
	}
	token := edgeOneMakersString(tokenResponse, "Token")
	if token == "" || tokenResponse["Timestamp"] == nil || tokenResponse["Timestamp"] == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "EdgeOne Makers access URL token response is incomplete.")
	}

	return fmt.Sprintf("%s?eo_token=%s&eo_time=%v", accessURL, providers.JSEncode(token), tokenResponse["Timestamp"]), nil
}

func edgeOneMakersEnvVars(input map[string]any) ([]map[string]any, error) {
	items, ok := input["envVars"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "envVars must be a non-empty array.")
	}
	out := make([]map[string]any, 0, len(items))
	keys := map[string]bool{}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "envVars must contain objects.")
		}
		key, err := providers.ProviderInputString(record, "key")
		if err != nil {
			return nil, err
		}
		if keys[key] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "envVars must not contain duplicate keys.")
		}
		keys[key] = true
		value := providers.ProviderStringValue(record["value"])
		envVar := map[string]any{"Key": key, "Value": value}
		if comment, ok := record["comment"].(string); ok && comment != "" {
			envVar["Comment"] = comment
		}
		out = append(out, envVar)
	}

	return out, nil
}

func edgeOneMakersStringArray(input map[string]any, name string) ([]string, error) {
	items, ok, err := providers.ProviderStringList(input, name)
	if err != nil || !ok {
		return items, err
	}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not contain duplicates.", name)
		}
		seen[item] = true
	}

	return items, nil
}

func (e *edgeOneMakersExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "edgeone_makers.list_projects":
		page, pageSize, err := edgeOneMakersPagination(input)
		if err != nil {
			return nil, err
		}
		filters := []any{}
		if ids, ok, err := providers.ProviderStringList(input, "projectIds"); err != nil {
			return nil, err
		} else if ok {
			filters = append(filters, map[string]any{"Name": "ProjectId", "Values": ids})
		}
		for name, field := range map[string]string{"name": "Name", "status": "Status", "provider": "Provider"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				filters = append(filters, map[string]any{"Name": field, "Values": []string{value}})
			}
		}
		body := map[string]any{"Offset": page, "Limit": pageSize}
		if len(filters) > 0 {
			body["Filters"] = filters
		}
		field, direction := edgeOneMakersOrder(input)
		if field == "createdOn" {
			body["OrderBy"] = "CreatedOn"
		} else if field == "modifiedOn" {
			body["OrderBy"] = "ModifiedOn"
		}
		if direction == "asc" {
			body["OrderType"] = "ASC"
		} else if direction == "desc" {
			body["OrderType"] = "DESC"
		}
		response, err := e.makersRequest(ctx, credential, "DescribePagesProjects", body)
		if err != nil {
			return nil, err
		}
		projects := make([]map[string]any, 0)
		for _, record := range edgeOneMakersObjects(response["Projects"]) {
			projects = append(projects, edgeOneMakersNormalizeProject(record))
		}
		total, err := edgeOneMakersCount(response["TotalCount"], len(projects))
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"projects": projects, "page": page, "pageSize": pageSize,
			"total": total, "hasNext": (page+1)*pageSize < total,
		}, nil
	case "edgeone_makers.get_project":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		project, err := e.fetchProject(ctx, credential, projectID)
		if err != nil {
			return nil, err
		}

		return map[string]any{"project": project}, nil
	case "edgeone_makers.update_project":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"ProjectId": projectID}
		for name, field := range map[string]string{"name": "Name", "rootDir": "RootDir", "outputDir": "OutputDir", "buildCmd": "BuildCmd", "installCmd": "InstallCmd", "framework": "Framework", "nodejsVersion": "NodejsVersion"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				body[field] = value
			}
		}
		if _, err := e.makersRequest(ctx, credential, "ModifyPagesProject", body); err != nil {
			return nil, err
		}

		return map[string]any{"projectId": projectID}, nil
	case "edgeone_makers.delete_project":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		if _, err := e.makersRequest(ctx, credential, "DeletePagesProject", map[string]any{"ProjectId": projectID}); err != nil {
			return nil, err
		}

		return map[string]any{"projectId": projectID}, nil
	case "edgeone_makers.trigger_deployment_webhook":
		rawURL, err := providers.ProviderInputString(input, "webhookUrl")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "webhookUrl must be a valid http(s) URL.")
		}
		if !e.AllowPrivateNetwork {
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "webhookUrl must resolve to a public host.")
			}
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodPost, URL: rawURL, MaxResponseBytes: 4096})
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, fmt.Sprintf("EdgeOne Makers deployment webhook returned HTTP %d: %s", status, strings.TrimSpace(string(raw))))
		}

		return map[string]any{"triggered": true, "status": status}, nil
	case "edgeone_makers.list_deployments":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		page, pageSize, err := edgeOneMakersPagination(input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{"ProjectId": projectID, "Offset": page, "Limit": pageSize}
		filters := []any{}
		if statuses, ok, err := providers.ProviderStringList(input, "status"); err != nil {
			return nil, err
		} else if ok {
			filters = append(filters, map[string]any{"Name": "Status", "Values": statuses})
		}
		start := providers.ProviderOptionalString(input, "startTime")
		end := providers.ProviderOptionalString(input, "endTime")
		if start != "" && end != "" {
			filters = append(filters, map[string]any{"Name": "StartTime", "Values": []string{start, end}})
		}
		if branches, ok, err := providers.ProviderStringList(input, "repoBranches"); err != nil {
			return nil, err
		} else if ok {
			filters = append(filters, map[string]any{"Name": "RepoBranch", "Values": branches})
		}
		if len(filters) > 0 {
			body["Filters"] = filters
		}
		field, direction := edgeOneMakersOrder(input)
		if field == "createdOn" {
			body["OrderBy"] = "CreatedOn"
		} else if field == "modifiedOn" {
			body["OrderBy"] = "ModifiedOn"
		}
		if direction == "asc" {
			body["OrderType"] = "Asc"
		} else if direction == "desc" {
			body["OrderType"] = "Desc"
		}
		response, err := e.makersRequest(ctx, credential, "DescribePagesDeployments", body)
		if err != nil {
			return nil, err
		}
		deployments := make([]map[string]any, 0)
		for _, record := range edgeOneMakersObjects(response["Deployments"]) {
			deployments = append(deployments, edgeOneMakersNormalizeDeployment(record))
		}
		total, err := edgeOneMakersCount(response["TotalCount"], len(deployments))
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"deployments": deployments, "page": page, "pageSize": pageSize,
			"total": total, "hasNext": (page+1)*pageSize < total,
		}, nil
	case "edgeone_makers.get_deployment":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		deploymentID, err := providers.ProviderInputString(input, "deploymentId")
		if err != nil {
			return nil, err
		}
		response, err := e.makersRequest(ctx, credential, "DescribePagesDeployments", map[string]any{
			"ProjectId": projectID, "DeploymentIds": []string{deploymentID}, "Offset": 0, "Limit": 1,
		})
		if err != nil {
			return nil, err
		}
		var record map[string]any
		if items := edgeOneMakersObjects(response["Deployments"]); len(items) > 0 {
			record = items[0]
		} else if item, ok := response["Deployment"].(map[string]any); ok {
			record = item
		}
		if record == nil {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: 404, Message: "EdgeOne Makers deployment was not found."}
		}
		deployment := edgeOneMakersNormalizeDeployment(record)
		if deployment["status"] == "Success" {
			previewURL, err := e.resolveAccessURL(ctx, credential, deployment)
			if err != nil {
				return nil, err
			}
			deployment["previewUrl"] = previewURL
		}

		return map[string]any{"deployment": deployment}, nil
	case "edgeone_makers.get_deployment_log":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		deploymentID, err := providers.ProviderInputString(input, "deploymentId")
		if err != nil {
			return nil, err
		}
		response, err := e.makersRequest(ctx, credential, "DescribePagesDeploymentLog", map[string]any{
			"ProjectId": projectID, "DeploymentId": deploymentID,
		})
		if err != nil {
			return nil, err
		}
		logURL := edgeOneMakersString(response, "LogUrl")
		if logURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EdgeOne Makers response is missing LogUrl.")
		}

		return map[string]any{"logUrl": logURL}, nil
	case "edgeone_makers.list_environment_variables":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		response, err := e.makersRequest(ctx, credential, "DescribePagesProjectEnvs", map[string]any{"ProjectId": projectID})
		if err != nil {
			return nil, err
		}
		envVars := make([]map[string]any, 0)
		for _, item := range edgeOneMakersObjects(response["EnvVars"]) {
			envVar := map[string]any{"key": edgeOneMakersString(item, "Key"), "value": edgeOneMakersString(item, "Value")}
			if comment := edgeOneMakersString(item, "Comment"); comment != "" {
				envVar["comment"] = comment
			}
			envVars = append(envVars, envVar)
		}

		return map[string]any{"envVars": envVars}, nil
	case "edgeone_makers.set_environment_variables":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		envVars, err := edgeOneMakersEnvVars(input)
		if err != nil {
			return nil, err
		}
		existing, err := e.makersRequest(ctx, credential, "DescribePagesProjectEnvs", map[string]any{"ProjectId": projectID})
		if err != nil {
			return nil, err
		}
		idsByKey := map[string]any{}
		for _, item := range edgeOneMakersObjects(existing["EnvVars"]) {
			idsByKey[edgeOneMakersString(item, "Key")] = item["Id"]
		}
		backendVars := make([]map[string]any, 0, len(envVars))
		for _, envVar := range envVars {
			key := envVar["Key"].(string)
			item := map[string]any{"Key": key, "Value": envVar["Value"]}
			if comment, ok := envVar["Comment"]; ok {
				item["Comment"] = comment
			}
			if id, ok := idsByKey[key]; ok && id != nil {
				item["Id"] = id
			}
			backendVars = append(backendVars, item)
		}
		if _, err := e.makersRequest(ctx, credential, "ModifyPagesProjectEnvs", map[string]any{
			"ProjectId": projectID, "EnvVars": backendVars,
		}); err != nil {
			return nil, err
		}

		return map[string]any{"projectId": projectID}, nil
	case "edgeone_makers.delete_environment_variables":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return nil, err
		}
		keys, err := edgeOneMakersStringArray(input, "keys")
		if err != nil {
			return nil, err
		}
		if _, err := e.makersRequest(ctx, credential, "DeletePagesProjectEnvs", map[string]any{
			"ProjectId": projectID, "EnvVars": keys,
		}); err != nil {
			return nil, err
		}

		return map[string]any{"projectId": projectID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown EdgeOne Makers action %q.", req.ActionID)
	}
}

type edgeOneMakersProxy struct {
	forward   *providers.HTTPProxyExecutor
	chinaURL  string
	globalURL string
}

func NewEdgeOneMakersProxy() *edgeOneMakersProxy {
	return &edgeOneMakersProxy{
		forward:   &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		chinaURL:  edgeOneMakersChinaBaseURL,
		globalURL: edgeOneMakersGlobalBaseURL,
	}
}

func (p *edgeOneMakersProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	var credential edgeOneMakersCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The EdgeOne Makers Connection credential must be JSON with an apiKey and region.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" || (credential.Region != "china" && credential.Region != "global") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The EdgeOne Makers Connection credential needs an apiKey and a valid region.")
	}
	baseURL := p.globalURL
	if credential.Region == "china" {
		baseURL = p.chinaURL
	}
	forward := *p.forward
	forward.Headers = func(string) map[string]string {
		return map[string]string{"authorization": "Bearer " + credential.APIKey, "accept": "application/json"}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": credential.APIKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), credential.APIKey))

	return response, nil
}
