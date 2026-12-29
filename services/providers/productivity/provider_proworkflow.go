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

const proworkflowAPIBaseURL = "https://api.proworkflow.com/api/v4"

type proworkflowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProworkflowExecutor() *proworkflowExecutor {
	return &proworkflowExecutor{client: http.DefaultClient, baseURL: proworkflowAPIBaseURL}
}

var proworkflowActionNames = map[string]bool{
	"proworkflow.get_project":         true,
	"proworkflow.get_project_item":    true,
	"proworkflow.list_project_items":  true,
	"proworkflow.list_projects":       true,
	"proworkflow.update_project":      true,
	"proworkflow.update_project_item": true,
}

func (e *proworkflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !proworkflowActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ProWorkflow", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "proworkflow.list_projects":
		path = "/projects"
		if err := proworkflowListQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "proworkflow.get_project":
		id, err := proworkflowPositiveInt(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + id
		proworkflowSetQuery(query, "fields", req.Input["fields"])
	case "proworkflow.update_project":
		id, err := proworkflowPositiveInt(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/projects/"+id
		body = proworkflowCompact(map[string]any{
			"title": req.Input["title"], "number": req.Input["number"], "description": req.Input["description"],
			"startdate": req.Input["startDate"], "duedate": req.Input["dueDate"],
			"completedate": req.Input["completedDate"], "priorityid": req.Input["priorityId"],
			"managerid": req.Input["managerId"], "companyid": req.Input["companyId"],
			"notification": req.Input["notification"],
		})
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one update field is required.")
		}
	case "proworkflow.list_project_items":
		path = "/projects/items"
		if err := proworkflowListQuery(query, req.Input); err != nil {
			return nil, err
		}
		proworkflowSetQuery(query, "projectid", req.Input["projectId"])
	case "proworkflow.get_project_item":
		id, err := proworkflowPositiveInt(req.Input, "itemId")
		if err != nil {
			return nil, err
		}
		path = "/projects/items/" + id
	case "proworkflow.update_project_item":
		id, err := proworkflowPositiveInt(req.Input, "itemId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/projects/items/"+id
		body = proworkflowCompact(map[string]any{
			"name": req.Input["name"], "code": req.Input["code"], "description": req.Input["description"],
			"startdate": req.Input["startDate"], "duedate": req.Input["dueDate"],
			"completedate": req.Input["completedDate"], "status": req.Input["status"],
			"priorityid": req.Input["priorityId"], "manualPercentageComplete": req.Input["percentComplete"],
		})
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one update field is required.")
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "content-type": "application/json", "apikey": auth.HeaderValue}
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
		message := proworkflowErrorMessage(payload)
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ProWorkflow response must be a JSON object.")
	}
	return payload, nil
}

func proworkflowListQuery(query url.Values, input map[string]any) error {
	pageNumber, numberOK, err := providers.ProviderOptionalInt(input, "pageNumber")
	if err != nil {
		return err
	}
	pageSize, sizeOK, err := providers.ProviderOptionalInt(input, "pageSize")
	if err != nil {
		return err
	}
	if numberOK != sizeOK {
		return contract.Errorf(contract.ErrInvalidInput, "pageNumber and pageSize must be provided together.")
	}
	proworkflowSetQuery(query, "fields", input["fields"])
	proworkflowSetQuery(query, "q", input["q"])
	proworkflowSetQuery(query, "status", input["status"])
	proworkflowSetQuery(query, "sortby", input["sortBy"])
	proworkflowSetQuery(query, "sortorder", input["sortOrder"])
	if numberOK {
		query.Set("pagenumber", strconv.Itoa(pageNumber))
		query.Set("pagesize", strconv.Itoa(pageSize))
	}
	proworkflowSetQuery(query, "includetotalrows", input["includeTotalRows"])
	proworkflowSetQuery(query, "companyid", input["companyId"])
	return nil
}

func proworkflowPositiveInt(input map[string]any, name string) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return "", err
	}
	if !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return strconv.Itoa(id), nil
}

func proworkflowSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, typed)
		}
	case float64:
		query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Set(key, strconv.Itoa(typed))
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	}
}

func proworkflowCompact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil && value != "" {
			out[key] = value
		}
	}
	return out
}

func proworkflowErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if data, ok := record["data"].([]any); ok {
		messages := []string{}
		for _, item := range data {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				messages = append(messages, strings.TrimSpace(text))
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	return ""
}
