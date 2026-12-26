package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const processplanAPIBaseURL = "https://apius0.processplan.com/api/v4"

type processplanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProcessplanExecutor() *processplanExecutor {
	return &processplanExecutor{client: http.DefaultClient, baseURL: processplanAPIBaseURL}
}

var processplanActionNames = map[string]bool{
	"processplan.list_my_pending_tasks":  true,
	"processplan.list_process_instances": true,
	"processplan.list_process_templates": true,
	"processplan.start_process":         true,
}

func (e *processplanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !processplanActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ProcessPlan", providers.APIKeyHeader("tkn_id", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	outputKey := ""
	switch req.ActionID {
	case "processplan.list_process_templates":
		path, outputKey = "/process_template_header/list/for/starting", "processTemplates"
		processplanListQuery(query, req.Input)
	case "processplan.list_my_pending_tasks":
		path, outputKey = "/user/me/process_instance_task/list/pending", "tasks"
		processplanListQuery(query, req.Input)
	case "processplan.list_process_instances":
		status := providers.ProviderOptionalString(req.Input, "status")
		if status == "" {
			status = "all"
		}
		path, outputKey = "/process_instance_header/list", "processInstances"
		if templateID := providers.ProviderOptionalString(req.Input, "processTemplateId"); templateID != "" {
			path = "/process_template_header/" + providers.JSEncode(templateID) + "/process_instance_header/list"
		}
		if status != "all" {
			path += "/" + providers.JSEncode(status)
		}
		processplanListQuery(query, req.Input)
	case "processplan.start_process":
		templateID, err := providers.ProviderInputString(req.Input, "processTemplateId")
		if err != nil {
			return nil, err
		}
		method, path, outputKey = http.MethodPost, "/process_template_header/"+providers.JSEncode(templateID)+"/start", "processInstance"
		fields := map[string]any{}
		if provided, ok, err := providers.ProviderOptionalObject(req.Input, "fields"); err != nil {
			return nil, err
		} else if ok {
			fields = provided
		}
		body = map[string]any{"fields": fields}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "tkn_id": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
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
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ProcessPlan returned an invalid response.")
	}
	if outputKey == "processInstance" {
		return map[string]any{outputKey: record}, nil
	}
	listKey := map[string]string{
		"processTemplates":  "process_template_header_list",
		"processInstances":  "process_instance_header_list",
		"tasks":             "process_instance_task_list",
	}[outputKey]
	items, ok := record[listKey].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ProcessPlan response did not include %s.", listKey)
	}
	return map[string]any{outputKey: items}, nil
}

func processplanListQuery(query url.Values, input map[string]any) {
	if take, ok, err := providers.ProviderOptionalInt(input, "take"); err == nil && ok {
		query.Set("take", strconv.Itoa(take))
	}
	if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err == nil && ok {
		query.Set("skip", strconv.Itoa(skip))
	}
	if filter := providers.ProviderOptionalString(input, "filter"); filter != "" {
		query.Set("filter", filter)
	}
}
