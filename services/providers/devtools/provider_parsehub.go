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

const parsehubBaseURL = "https://www.parsehub.com/api/v2"

type parsehubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewParsehubExecutor() *parsehubExecutor {
	return &parsehubExecutor{client: http.DefaultClient, baseURL: parsehubBaseURL}
}

func (e *parsehubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "parsehub.list_projects", "parsehub.get_project":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "ParseHub", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := "/projects"
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	if req.ActionID == "parsehub.list_projects" {
		for _, field := range []string{"limit", "offset"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				query.Set(field, strconv.Itoa(value))
			}
		}
	} else {
		projectToken, err := providers.ProviderInputString(req.Input, "projectToken")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(projectToken)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = text
		}
	}
	if status < 200 || status >= 300 {
		message := parsehubErrorMessage(payload)
		if message == "" {
			message = "ParseHub request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	if req.ActionID == "parsehub.list_projects" {
		return parsehubNormalizeProjectList(payload)
	}
	project, err := parsehubNormalizeProjectDetail(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"project": project}, nil
}

func parsehubErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		trimmed := strings.TrimSpace(text)
		if len(trimmed) > 300 {
			trimmed = trimmed[:300]
		}
		return trimmed
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func parsehubNormalizeProjectList(payload any) (any, error) {
	record, err := parsehubObjectPayload(payload, "ParseHub project list")
	if err != nil {
		return nil, err
	}
	projects := []any{}
	if items, ok := record["projects"].([]any); ok {
		for _, item := range items {
			summary, err := parsehubNormalizeProjectSummary(item)
			if err != nil {
				return nil, err
			}
			projects = append(projects, summary)
		}
	}
	total := len(projects)
	if value, ok := parsehubNumber(record["total_projects"]); ok {
		total = int(value)
	}
	var limitValue, offsetValue any
	if value, ok := parsehubNumber(record["limit"]); ok {
		limitValue = value
	}
	if value, ok := parsehubNumber(record["offset"]); ok {
		offsetValue = value
	}

	return map[string]any{
		"projects":      projects,
		"totalProjects": total,
		"limit":         limitValue,
		"offset":        offsetValue,
	}, nil
}

func parsehubNormalizeProjectSummary(value any) (map[string]any, error) {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	token, err := parsehubRequiredOutputString(record["token"], "project token")
	if err != nil {
		return nil, err
	}
	name, err := parsehubRequiredOutputString(record["name"], "project name")
	if err != nil {
		return nil, err
	}

	templates, err := parsehubNormalizeTemplates(record["templates"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"token":     token,
		"name":      name,
		"lastRun":   parsehubNormalizeLastRun(record["last_run"]),
		"templates": templates,
		"raw":       record,
	}, nil
}

func parsehubNormalizeProjectDetail(payload any) (map[string]any, error) {
	record, err := parsehubObjectPayload(payload, "ParseHub project detail")
	if err != nil {
		return nil, err
	}
	token, err := parsehubRequiredOutputString(record["token"], "project token")
	if err != nil {
		return nil, err
	}
	name := parsehubOptionalString(record["name"])
	if name == "" {
		name = parsehubOptionalString(record["title"])
	}
	title := parsehubOptionalString(record["title"])
	if title == "" {
		title = parsehubOptionalString(record["name"])
	}

	return map[string]any{
		"token":             token,
		"name":              parsehubNullable(name),
		"title":             parsehubNullable(title),
		"lastRunToken":      parsehubNullable(parsehubOptionalString(record["last_run"])),
		"lastReadyRunToken": parsehubNullable(parsehubOptionalString(record["last_ready_run"])),
		"optionsJson":       parsehubNullable(parsehubOptionalString(record["options_json"])),
		"mainTemplate":      parsehubNullable(parsehubOptionalString(record["main_template"])),
		"mainSite":          parsehubNullable(parsehubOptionalString(record["main_site"])),
		"raw":               record,
	}, nil
}

func parsehubNormalizeLastRun(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return map[string]any{
		"token":       parsehubNullable(parsehubOptionalString(record["token"])),
		"status":      parsehubNullable(parsehubOptionalString(record["status"])),
		"data":        parsehubNullable(parsehubOptionalString(record["data"])),
		"dateCreated": parsehubNullable(parsehubOptionalString(record["date_created"])),
		"dateUpdated": parsehubNullable(parsehubOptionalString(record["date_updated"])),
		"raw":         record,
	}
}

func parsehubNormalizeTemplates(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return []any{}, nil
	}
	templates := make([]any, 0, len(items))
	for _, item := range items {
		record, _ := item.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		name, nameErr := parsehubRequiredOutputString(record["name"], "template name")
		token, tokenErr := parsehubRequiredOutputString(record["template_token"], "template token")
		if nameErr != nil {
			return nil, nameErr
		}
		if tokenErr != nil {
			return nil, tokenErr
		}
		templates = append(templates, map[string]any{"name": name, "templateToken": token, "raw": record})
	}

	return templates, nil
}

func parsehubObjectPayload(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response must be a JSON object.", label)
	}

	return record, nil
}

func parsehubRequiredOutputString(value any, fieldName string) (string, error) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "ParseHub response is missing %s.", fieldName)
}

func parsehubOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return text
}

func parsehubNullable(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func parsehubNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)

		return parsed, err == nil
	}

	return 0, false
}
