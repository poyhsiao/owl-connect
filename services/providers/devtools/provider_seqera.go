package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const seqeraAPIBaseURL = "https://api.cloud.seqera.io"

type seqeraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSeqeraExecutor() *seqeraExecutor {
	return &seqeraExecutor{client: http.DefaultClient, baseURL: seqeraAPIBaseURL}
}

func (e *seqeraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "seqera.")
	var credential struct {
		APIKey   string         `json:"apiKey"`
		BaseURL  string         `json:"apiBaseUrl"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Seqera Connection credential needs an apiKey.")
	}
	secret := credential.APIKey
	baseURL := e.baseURL
	if custom := strings.TrimSpace(credential.BaseURL); custom != "" {
		parsed, err := url.Parse(custom)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Seqera apiBaseUrl is invalid.")
		}
		baseURL = strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch action {
	case "get_current_user":
		path = "/user-info"
	case "list_user_workspaces":
		userID, err := seqeraPositiveInt(input["userId"])
		if err != nil {
			return nil, err
		}
		if userID == 0 {
			current, err := e.currentUser(ctx, baseURL, secret)
			if err != nil {
				return nil, err
			}
			user, _ := current["user"].(map[string]any)
			userID, err = seqeraPositiveInt(user["id"])
			if err != nil || userID == 0 {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Seqera response missing user.id.")
			}
		}
		path = "/user/" + strconv.Itoa(userID) + "/workspaces"
	case "get_workspace":
		orgID, err := seqeraRequiredPositiveInt(input, "orgId")
		if err != nil {
			return nil, err
		}
		workspaceID, err := seqeraRequiredPositiveInt(input, "workspaceId")
		if err != nil {
			return nil, err
		}
		path = "/orgs/" + strconv.Itoa(orgID) + "/workspaces/" + strconv.Itoa(workspaceID)
	case "list_pipelines":
		path = "/pipelines"
		if err := seqeraSetQuery(query, input, []struct{ src, dst, kind string }{
			{"workspaceId", "workspaceId", "pos"}, {"max", "max", "nonneg"}, {"offset", "offset", "nonneg"},
			{"sortBy", "sortBy", "str"}, {"sortDir", "sortDir", "str"}, {"search", "search", "str"},
			{"visibility", "visibility", "str"}, {"attributes", "attributes", "list"},
		}); err != nil {
			return nil, err
		}
	case "get_pipeline":
		id, err := seqeraRequiredPositiveInt(input, "pipelineId")
		if err != nil {
			return nil, err
		}
		path = "/pipelines/" + strconv.Itoa(id)
		if err := seqeraSetQuery(query, input, []struct{ src, dst, kind string }{
			{"workspaceId", "workspaceId", "pos"}, {"sourceWorkspaceId", "sourceWorkspaceId", "pos"}, {"attributes", "attributes", "list"},
		}); err != nil {
			return nil, err
		}
	case "list_workflows":
		path = "/workflow"
		if err := seqeraSetQuery(query, input, []struct{ src, dst, kind string }{
			{"workspaceId", "workspaceId", "pos"}, {"max", "max", "nonneg"}, {"offset", "offset", "nonneg"},
			{"search", "search", "str"}, {"includeTotalSize", "includeTotalSize", "str"}, {"attributes", "attributes", "list"},
		}); err != nil {
			return nil, err
		}
	case "get_workflow":
		id, err := providers.ProviderInputString(input, "workflowId")
		if err != nil {
			return nil, err
		}
		path = "/workflow/" + providers.JSEncode(id)
		if err := seqeraSetQuery(query, input, []struct{ src, dst, kind string }{
			{"workspaceId", "workspaceId", "pos"}, {"attributes", "attributes", "list"},
		}); err != nil {
			return nil, err
		}
	case "launch_workflow":
		method = http.MethodPost
		path = "/workflow/launch"
		if err := seqeraSetQuery(query, input, []struct{ src, dst, kind string }{
			{"workspaceId", "workspaceId", "pos"}, {"sourceWorkspaceId", "sourceWorkspaceId", "pos"},
		}); err != nil {
			return nil, err
		}
		launch := map[string]any{}
		pipeline, err := providers.ProviderInputString(input, "pipeline")
		if err != nil {
			return nil, err
		}
		launch["pipeline"] = pipeline
		for _, key := range []string{"computeEnvId", "workDir", "revision", "runName", "paramsText", "configText", "mainScript", "entryName"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				launch[key] = value
			}
		}
		for _, key := range []string{"pullLatest", "resume", "stubRun"} {
			if value, ok := input[key].(bool); ok {
				launch[key] = value
			}
		}
		for _, key := range []string{"configProfiles", "userSecrets", "workspaceSecrets"} {
			if values, err := seqeraStringList(input[key], key); err != nil {
				return nil, err
			} else if len(values) > 0 {
				launch[key] = values
			}
		}
		body = map[string]any{"launch": launch}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "Accept": "application/json"}
	var responseHeader http.Header
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "Seqera request failed."
		}
		return nil, providers.ProviderRedactError(seqeraStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Seqera returned invalid JSON."), secret)
	}
	switch action {
	case "get_current_user":
		user, _ := record["user"].(map[string]any)
		out := map[string]any{"user": user}
		if v, ok := record["defaultWorkspaceId"]; ok {
			out["defaultWorkspaceId"] = v
		}
		if v, ok := record["needConsent"]; ok {
			out["needConsent"] = v
		}
		return out, nil
	case "list_user_workspaces":
		return map[string]any{"orgsAndWorkspaces": seqeraArray(record["orgsAndWorkspaces"])}, nil
	case "get_workspace":
		workspace, _ := record["workspace"].(map[string]any)
		return map[string]any{"workspace": workspace}, nil
	case "list_pipelines":
		return map[string]any{"pipelines": seqeraArray(record["pipelines"]), "totalSize": record["totalSize"]}, nil
	case "get_pipeline":
		pipeline, _ := record["pipeline"].(map[string]any)
		return map[string]any{"pipeline": pipeline}, nil
	case "list_workflows":
		return map[string]any{
			"workflows": seqeraArray(record["workflows"]), "totalSize": record["totalSize"], "hasMore": record["hasMore"],
		}, nil
	case "get_workflow":
		return record, nil
	case "launch_workflow":
		workflowID := providers.ProviderStringOrEmpty(record["workflowId"])
		if workflowID == "" {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Seqera response missing workflowId."), secret)
		}
		return map[string]any{"workflowId": workflowID}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func (e *seqeraExecutor) currentUser(ctx context.Context, baseURL, secret string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: strings.TrimRight(baseURL, "/") + "/user-info",
		Headers: map[string]string{"Authorization": "Bearer " + secret, "Accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(seqeraStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error")), secret)
	}
	record, ok := payload.(map[string]any)
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Seqera returned invalid JSON."), secret)
	}
	return record, nil
}

func seqeraSetQuery(query url.Values, input map[string]any, specs []struct{ src, dst, kind string }) error {
	for _, spec := range specs {
		value, ok := input[spec.src]
		if !ok || value == nil || value == "" {
			continue
		}
		switch spec.kind {
		case "pos":
			number, err := seqeraPositiveInt(value)
			if err != nil || number <= 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", spec.src)
			}
			query.Set(spec.dst, strconv.Itoa(number))
		case "nonneg":
			number, err := seqeraPositiveInt(value)
			if err != nil || number < 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", spec.src)
			}
			query.Set(spec.dst, strconv.Itoa(number))
		case "list":
			values, err := seqeraStringList(value, spec.src)
			if err != nil {
				return err
			}
			if len(values) > 0 {
				query.Set(spec.dst, strings.Join(values, ","))
			}
		default:
			query.Set(spec.dst, providers.ProviderStringValue(value))
		}
	}
	return nil
}

func seqeraPositiveInt(value any) (int, error) {
	if number, ok := providers.ProviderInteger(value); ok {
		return number, nil
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		if number, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
			return number, nil
		}
	}
	return 0, contract.Errorf(contract.ErrInvalidInput, "must be an integer")
}

func seqeraRequiredPositiveInt(input map[string]any, key string) (int, error) {
	number, err := seqeraPositiveInt(input[key])
	if err != nil || number <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}
	return number, nil
}

func seqeraStringList(value any, field string) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text := strings.TrimSpace(providers.ProviderStringValue(item))
		if text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must only contain non-empty strings.", field)
		}
		out = append(out, text)
	}
	return out, nil
}

func seqeraArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	return items
}

func seqeraStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
