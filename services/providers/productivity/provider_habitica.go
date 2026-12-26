package productivity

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

const habiticaAPIBaseURL = "https://habitica.com/api/v3"

type habiticaCredential struct {
	UserID  string `json:"userId"`
	XClient string `json:"xClient"`
}

type habiticaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHabiticaExecutor() *habiticaExecutor {
	return &habiticaExecutor{client: http.DefaultClient, baseURL: habiticaAPIBaseURL}
}

func (e *habiticaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Habitica")
	if err != nil {
		return nil, err
	}
	var credential habiticaCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.UserID) == "" || strings.TrimSpace(credential.XClient) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Habitica Connection credential needs userId and xClient.")
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "habitica.get_user_profile":
		path = "/user"
		habiticaSetQuery(query, "userFields", req.Input["userFields"])
	case "habitica.list_my_tasks":
		path = "/tasks/user"
		habiticaSetQuery(query, "type", req.Input["type"])
		habiticaSetQuery(query, "dueDate", req.Input["dueDate"])
	case "habitica.get_task", "habitica.update_task", "habitica.delete_task":
		id, err := habiticaPathSegment(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		path = "/tasks/" + id
		switch req.ActionID {
		case "habitica.update_task":
			method, body = http.MethodPut, habiticaTaskBody(req.Input, false)
		case "habitica.delete_task":
			method = http.MethodDelete
		}
	case "habitica.create_task":
		method, path, body = http.MethodPost, "/tasks/user", habiticaTaskBody(req.Input, true)
	case "habitica.score_task":
		id, err := habiticaPathSegment(req.Input, "taskId")
		if err != nil {
			return nil, err
		}
		direction, err := providers.ProviderInputString(req.Input, "direction")
		if err != nil {
			return nil, err
		}
		if direction != "up" && direction != "down" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "direction must be up or down.")
		}
		method, path = http.MethodPost, "/tasks/"+id+"/score/"+providers.JSEncode(direction)
	case "habitica.list_tags":
		path = "/tags"
	case "habitica.create_tag":
		method, path = http.MethodPost, "/tags"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"name": name}
	case "habitica.update_tag", "habitica.delete_tag":
		id, err := habiticaPathSegment(req.Input, "tagId")
		if err != nil {
			return nil, err
		}
		path = "/tags/" + id
		if req.ActionID == "habitica.update_tag" {
			method = http.MethodPut
			name, err := providers.ProviderInputString(req.Input, "name")
			if err != nil {
				return nil, err
			}
			body = map[string]any{"name": name}
		} else {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"x-api-key": secret, "x-api-user": credential.UserID, "x-client": credential.XClient,
		"accept": "application/json",
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(habiticaErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica response must be an object.")
	}
	data := record["data"]

	switch req.ActionID {
	case "habitica.get_user_profile":
		user, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica user response is invalid.")
		}
		return map[string]any{"user": habiticaNormalizeUser(user)}, nil
	case "habitica.list_my_tasks":
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica task list response is invalid.")
		}
		tasks := make([]any, 0, len(items))
		for _, item := range items {
			task, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica task item is invalid.")
			}
			tasks = append(tasks, habiticaNormalizeTask(task))
		}
		return map[string]any{"tasks": tasks}, nil
	case "habitica.get_task", "habitica.create_task", "habitica.update_task":
		task, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica task response is invalid.")
		}
		return map[string]any{"task": habiticaNormalizeTask(task)}, nil
	case "habitica.delete_task":
		return map[string]any{"deleted": true, "taskId": req.Input["taskId"]}, nil
	case "habitica.score_task":
		result, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica score response is invalid.")
		}
		return map[string]any{"scoreResult": habiticaNormalizeScore(result)}, nil
	case "habitica.list_tags":
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica tag list response is invalid.")
		}
		tags := make([]any, 0, len(items))
		for _, item := range items {
			tag, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica tag item is invalid.")
			}
			tags = append(tags, habiticaNormalizeTag(tag))
		}
		return map[string]any{"tags": tags}, nil
	case "habitica.create_tag", "habitica.update_tag":
		tag, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Habitica tag response is invalid.")
		}
		return map[string]any{"tag": habiticaNormalizeTag(tag)}, nil
	case "habitica.delete_tag":
		return map[string]any{"deleted": true, "tagId": req.Input["tagId"]}, nil
	default:
		return record, nil
	}
}

func habiticaPathSegment(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." || strings.ContainsAny(value, "/\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not contain path separators or dot segments.", field)
	}

	return providers.JSEncode(value), nil
}

func habiticaTaskBody(input map[string]any, includeType bool) map[string]any {
	body := map[string]any{}
	for _, key := range []string{
		"text", "tags", "alias", "attribute", "collapseChecklist", "notes", "date",
		"priority", "frequency", "repeat", "everyX", "streak", "daysOfMonth",
		"weeksOfMonth", "startDate", "up", "down", "value", "completed",
	} {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if includeType {
		if value, ok := input["type"]; ok && value != nil {
			body["type"] = value
		}
	}
	if checklist, ok := input["checklist"].([]any); ok {
		body["checklist"] = checklist
	}

	return body
}

func habiticaNormalizeUser(user map[string]any) map[string]any {
	profile, _ := user["profile"].(map[string]any)
	stats, _ := user["stats"].(map[string]any)
	party, _ := user["party"].(map[string]any)
	id, _ := user["id"].(string)
	if id == "" {
		id, _ = user["_id"].(string)
	}
	partyID, _ := party["_id"].(string)

	return map[string]any{
		"id": id, "profileName": profile["name"], "level": stats["lvl"],
		"class": stats["class"], "partyId": partyID, "raw": user,
	}
}

func habiticaNormalizeTask(task map[string]any) map[string]any {
	id, _ := task["id"].(string)
	if id == "" {
		id, _ = task["_id"].(string)
	}
	tags, _ := task["tags"].([]any)
	if tags == nil {
		tags = []any{}
	}
	checklist, _ := task["checklist"].([]any)
	items := make([]any, 0, len(checklist))
	for _, entry := range checklist {
		if record, ok := entry.(map[string]any); ok {
			itemID, _ := record["id"].(string)
			if itemID == "" {
				itemID, _ = record["_id"].(string)
			}
			items = append(items, map[string]any{
				"id": itemID, "text": record["text"], "completed": record["completed"], "raw": record,
			})
		}
	}

	return map[string]any{
		"id": id, "text": task["text"], "alias": task["alias"], "type": task["type"],
		"notes": task["notes"], "completed": task["completed"], "priority": task["priority"],
		"value": task["value"], "attribute": task["attribute"], "date": task["date"],
		"tags": tags, "checklist": items, "raw": task,
	}
}

func habiticaNormalizeTag(tag map[string]any) map[string]any {
	id, _ := tag["id"].(string)
	if id == "" {
		id, _ = tag["_id"].(string)
	}

	return map[string]any{"id": id, "name": tag["name"], "challenge": tag["challenge"], "raw": tag}
}

func habiticaNormalizeScore(result map[string]any) map[string]any {
	tmp, _ := result["_tmp"].(map[string]any)
	if tmp == nil {
		tmp = map[string]any{}
	}

	return map[string]any{
		"delta": result["delta"], "hp": result["hp"], "mp": result["mp"], "exp": result["exp"],
		"gp": result["gp"], "lvl": result["lvl"], "class": result["class"],
		"points": result["points"], "str": result["str"], "con": result["con"],
		"int": result["int"], "per": result["per"], "tmp": tmp, "raw": result,
	}
}

func habiticaSetQuery(query url.Values, key string, value any) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		query.Set(key, text)
	}
}

func habiticaErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return fmt.Sprintf("Habitica request failed with status %d", status)
}
