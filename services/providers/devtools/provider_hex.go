package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hexDefaultBaseURL = "https://app.hex.tech/api/v1"

type hexExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHexExecutor() *hexExecutor {
	return &hexExecutor{client: http.DefaultClient, baseURL: hexDefaultBaseURL}
}

func (e *hexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "hex.")
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hex", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	var method, path string
	var body any

	switch action {
	case "list_projects":
		path = "/projects"
		if err := hexSetQuery(query, req.Input, "limit", "after", "before", "sortBy", "sortDirection", "ownerEmail", "creatorEmail", "collectionId"); err != nil {
			return nil, err
		}
		for _, key := range []string{"statuses", "categories"} {
			if list, ok, err := providers.OptionalStringSlice(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strings.Join(list, ","))
			}
		}
		for _, key := range []string{"includeSharing", "includeArchived", "includeTrashed", "includeComponents"} {
			if err := providers.SetQueryBool(query, req.Input, key); err != nil {
				return nil, err
			}
		}
	case "get_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID)
		if err := providers.SetQueryBool(query, req.Input, "includeSharing"); err != nil {
			return nil, err
		}
	case "run_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/projects/"+providers.JSEncode(projectID)+"/runs"
		payload := map[string]any{}
		for _, key := range []string{"dryRun", "updatePublishedResults", "useCachedSqlResults"} {
			if value, ok, err := providers.OptionalBool(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				payload[key] = value
			}
		}
		for _, key := range []string{"viewId", "flagConfigOverride"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				payload[key] = value
			}
		}
		if object, ok := req.Input["inputParams"].(map[string]any); ok {
			payload["inputParams"] = object
		}
		if value, exists := req.Input["notifications"]; exists && value != nil {
			payload["notifications"] = value
		}
		if len(payload) > 0 {
			body = payload
		}
	case "list_project_runs":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/runs"
		if err := hexSetQuery(query, req.Input, "limit", "offset", "statusFilter"); err != nil {
			return nil, err
		}
	case "get_run_status":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		runID, err := providers.ProviderInputString(req.Input, "runId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/runs/" + providers.JSEncode(runID)
		if value, ok, err := providers.OptionalBool(req.Input, "enableExpandedStats"); err != nil {
			return nil, err
		} else if ok {
			if value {
				headers["enable-expanded-stats"] = "true"
			} else {
				headers["enable-expanded-stats"] = "false"
			}
		}
	case "cancel_run":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		runID, err := providers.ProviderInputString(req.Input, "runId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/projects/"+providers.JSEncode(projectID)+"/runs/"+providers.JSEncode(runID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	if method == "" {
		method = http.MethodGet
	}
	call := providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(hexStatusError(raw, status), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return hexNormalize(action, payload, req.Input)
}

func hexSetQuery(query url.Values, input map[string]any, keys ...string) error {
	for _, key := range keys {
		if key == "limit" || key == "offset" {
			value, hasValue, err := providers.ProviderOptionalInt(input, key)
			if err != nil {
				return err
			}
			if hasValue {
				query.Set(key, providers.ProviderStringValue(float64(value)))
			}
			continue
		}
		providers.SetQueryString(query, key, providers.ProviderOptionalString(input, key))
	}

	return nil
}

func hexStatusError(raw []byte, status int) error {
	message := providers.APIKeyErrorMessage(raw, status)
	if status == http.StatusServiceUnavailable {
		status = http.StatusTooManyRequests
	}

	return providers.ProviderStatusError(status, message)
}

func hexNormalize(action string, payload any, input map[string]any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		if action == "cancel_run" {
			return map[string]any{"success": true}, nil
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Hex response must be an object.")
	}
	switch action {
	case "list_projects":
		values, ok := object["values"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hex projects response missing values array.")
		}
		return map[string]any{"values": values, "pagination": object["pagination"], "raw": object}, nil
	case "get_project":
		return map[string]any{"project": object, "raw": object}, nil
	case "run_project":
		runID, ok := object["runId"].(string)
		if !ok || runID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hex run response missing runId.")
		}
		projectID, ok := object["projectId"].(string)
		if !ok || projectID == "" {
			projectID = providers.ProviderOptionalString(input, "projectId")
		}
		return map[string]any{
			"runId": runID, "projectId": projectID,
			"runUrl": object["runUrl"], "runStatusUrl": object["runStatusUrl"],
			"traceId": object["traceId"], "projectVersion": object["projectVersion"],
			"notifications": object["notifications"], "raw": object,
		}, nil
	case "list_project_runs":
		runs, ok := object["runs"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hex project runs response missing runs array.")
		}
		return map[string]any{
			"runs": runs, "nextPage": object["nextPage"],
			"previousPage": object["previousPage"], "traceId": object["traceId"], "raw": object,
		}, nil
	case "get_run_status":
		status, ok := object["status"].(string)
		if !ok || status == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hex run status response missing status.")
		}
		runID := providers.ProviderOptionalString(object, "runId")
		if runID == "" {
			runID = providers.ProviderOptionalString(input, "runId")
		}
		projectID := providers.ProviderOptionalString(object, "projectId")
		if projectID == "" {
			projectID = providers.ProviderOptionalString(input, "projectId")
		}
		return map[string]any{"runId": runID, "projectId": projectID, "status": status, "run": object, "raw": object}, nil
	default:
		return map[string]any{"success": true}, nil
	}
}
