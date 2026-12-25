package productivity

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

const beeminderBaseURL = "https://www.beeminder.com/api/v1"

// beeminderExecutor implements the Beeminder user, goal and datapoint
// actions. The auth token travels as a query parameter, or as a form field
// for requests with a form body.
type beeminderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBeeminderExecutor() *beeminderExecutor {
	return &beeminderExecutor{client: http.DefaultClient, baseURL: beeminderBaseURL}
}

func (e *beeminderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Beeminder", providers.APIKeyQuery("auth_token"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "beeminder.get_user":
		query := url.Values{}
		username := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "username"))
		if username == "" {
			username = "me"
		}
		beeminderBoolQuery(query, req.Input, "associations")
		beeminderIntQuery(query, req.Input, "diff_since")
		beeminderBoolQuery(query, req.Input, "skinny")
		beeminderIntQuery(query, req.Input, "datapoints_count")
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodGet, "/users/"+url.PathEscape(username)+".json", query, nil, false)
		if err != nil {
			return nil, err
		}
		user, err := beeminderObject(payload, "Beeminder returned an invalid user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": beeminderUser(user)}, nil
	case "beeminder.list_goals", "beeminder.list_archived_goals":
		username, err := providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		path := "/users/" + url.PathEscape(username) + "/goals.json"
		if req.ActionID == "beeminder.list_archived_goals" {
			path = "/users/" + url.PathEscape(username) + "/goals/archived.json"
		}
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodGet, path, nil, nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"goals": beeminderGoalList(payload)}, nil
	case "beeminder.get_goal":
		username, slug, err := beeminderGoalInput(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		beeminderBoolQuery(query, req.Input, "datapoints")
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodGet,
			"/users/"+url.PathEscape(username)+"/goals/"+url.PathEscape(slug)+".json", query, nil, false)
		if err != nil {
			return nil, err
		}
		goal, err := beeminderObject(payload, "Beeminder returned an invalid goal")
		if err != nil {
			return nil, err
		}
		return map[string]any{"goal": beeminderGoal(goal)}, nil
	case "beeminder.list_datapoints":
		username, slug, err := beeminderGoalInput(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		beeminderIntQuery(query, req.Input, "count")
		beeminderIntQuery(query, req.Input, "page")
		beeminderIntQuery(query, req.Input, "per")
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodGet,
			"/users/"+url.PathEscape(username)+"/goals/"+url.PathEscape(slug)+"/datapoints.json", query, nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"datapoints": beeminderDatapointList(payload)}, nil
	case "beeminder.create_datapoint":
		username, slug, err := beeminderGoalInput(req.Input)
		if err != nil {
			return nil, err
		}
		value, ok, err := providers.ProviderOptionalNumber(req.Input, "value")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "value is required.")
		}
		form := url.Values{}
		form.Set("value", strconv.FormatFloat(value, 'f', -1, 64))
		beeminderIntForm(form, req.Input, "timestamp")
		beeminderStringForm(form, req.Input, "daystamp")
		beeminderStringForm(form, req.Input, "comment")
		beeminderStringForm(form, req.Input, "requestid")
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodPost,
			"/users/"+url.PathEscape(username)+"/goals/"+url.PathEscape(slug)+"/datapoints.json", nil, form, false)
		if err != nil {
			return nil, err
		}
		datapoint, err := beeminderObject(payload, "Beeminder returned an invalid datapoint")
		if err != nil {
			return nil, err
		}
		return map[string]any{"datapoint": beeminderDatapoint(datapoint)}, nil
	case "beeminder.update_datapoint":
		username, slug, err := beeminderGoalInput(req.Input)
		if err != nil {
			return nil, err
		}
		datapointID, err := providers.ProviderInputString(req.Input, "datapoint_id")
		if err != nil {
			return nil, err
		}
		form := url.Values{}
		if value, ok, err := providers.ProviderOptionalNumber(req.Input, "value"); err != nil {
			return nil, err
		} else if ok {
			form.Set("value", strconv.FormatFloat(value, 'f', -1, 64))
		}
		beeminderIntForm(form, req.Input, "timestamp")
		beeminderStringForm(form, req.Input, "daystamp")
		beeminderStringForm(form, req.Input, "comment")
		if len(form) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one datapoint field must be provided.")
		}
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodPut,
			"/users/"+url.PathEscape(username)+"/goals/"+url.PathEscape(slug)+"/datapoints/"+url.PathEscape(datapointID)+".json", nil, form, false)
		if err != nil {
			return nil, err
		}
		datapoint, err := beeminderObject(payload, "Beeminder returned an invalid datapoint")
		if err != nil {
			return nil, err
		}
		return map[string]any{"datapoint": beeminderDatapoint(datapoint)}, nil
	case "beeminder.delete_datapoint":
		username, slug, err := beeminderGoalInput(req.Input)
		if err != nil {
			return nil, err
		}
		datapointID, err := providers.ProviderInputString(req.Input, "datapoint_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodDelete,
			"/users/"+url.PathEscape(username)+"/goals/"+url.PathEscape(slug)+"/datapoints/"+url.PathEscape(datapointID)+".json", nil, nil, false)
		if err != nil {
			return nil, err
		}
		datapoint, err := beeminderObject(payload, "Beeminder returned an invalid datapoint")
		if err != nil {
			return nil, err
		}
		return map[string]any{"datapoint": beeminderDatapoint(datapoint)}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the authenticated user to prove the token works.
func (e *beeminderExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Beeminder", providers.APIKeyQuery("auth_token"))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth.QueryValue, secret, http.MethodGet, "/users/me.json", nil, nil, true)
	if err != nil {
		return "", err
	}
	user, err := beeminderObject(payload, "Beeminder returned an invalid user")
	if err != nil {
		return "", err
	}
	username := beeminderString(user["username"])
	if username == "" {
		return "beeminder-api-token", nil
	}

	return username, nil
}

func (e *beeminderExecutor) request(ctx context.Context, token, secret, method, path string, query, form url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if form == nil {
		if query == nil {
			query = url.Values{}
		}
		query.Set("auth_token", token)
	} else {
		form.Set("auth_token", token)
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"accept": "application/json"},
	}
	if form != nil {
		call.Form = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Beeminder returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		return nil, beeminderStatusError(status, payload, validate)
	}

	return payload, nil
}

func beeminderStatusError(status int, payload any, validate bool) error {
	message := beeminderErrorMessage(payload)
	if message == "" {
		message = "Beeminder request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case validate && status >= 400 && status < 500:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusUnauthorized:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func beeminderErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	if errors, ok := record["errors"].([]any); ok {
		for _, entry := range errors {
			if message, ok := entry.(string); ok && message != "" {
				return message
			}
		}
	}
	for _, key := range []string{"error", "message", "reason"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func beeminderGoalInput(input map[string]any) (string, string, error) {
	username, err := providers.ProviderInputString(input, "username")
	if err != nil {
		return "", "", err
	}
	slug, err := providers.ProviderInputString(input, "goal_slug")
	if err != nil {
		return "", "", err
	}

	return username, slug, nil
}

func beeminderBoolQuery(query url.Values, input map[string]any, name string) {
	if value, ok := input[name].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}

func beeminderIntQuery(query url.Values, input map[string]any, name string) {
	if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
		query.Set(name, strconv.Itoa(value))
	}
}

func beeminderIntForm(form url.Values, input map[string]any, name string) {
	if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
		form.Set(name, strconv.Itoa(value))
	}
}

func beeminderStringForm(form url.Values, input map[string]any, name string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
		form.Set(name, value)
	}
}

func beeminderObject(payload any, message string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record, nil
}

func beeminderString(value any) string {
	text, _ := value.(string)

	return text
}

func beeminderNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func beeminderNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return number
	}

	return nil
}

func beeminderNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func beeminderNullableBoolean(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func beeminderGoalList(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	goals := make([]any, 0, len(items))
	for _, item := range items {
		if goal, ok := item.(map[string]any); ok {
			goals = append(goals, beeminderGoal(goal))
		}
	}

	return goals
}

func beeminderGoal(item map[string]any) map[string]any {
	return map[string]any{
		"id":         beeminderNullableString(item["id"]),
		"slug":       beeminderString(item["slug"]),
		"title":      beeminderNullableString(item["title"]),
		"goal_type":  beeminderNullableString(item["goal_type"]),
		"graph_url":  beeminderNullableString(item["graph_url"]),
		"svg_url":    beeminderNullableString(item["svg_url"]),
		"thumb_url":  beeminderNullableString(item["thumb_url"]),
		"updated_at": beeminderNullableInteger(item["updated_at"]),
		"losedate":   beeminderNullableInteger(item["losedate"]),
		"goaldate":   beeminderNullableInteger(item["goaldate"]),
		"datapoints": beeminderObjectArray(item["datapoints"]),
		"raw":        item,
	}
}

func beeminderDatapointList(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	datapoints := make([]any, 0, len(items))
	for _, item := range items {
		if datapoint, ok := item.(map[string]any); ok {
			datapoints = append(datapoints, beeminderDatapoint(datapoint))
		}
	}

	return datapoints
}

func beeminderDatapoint(item map[string]any) map[string]any {
	return map[string]any{
		"id":         beeminderNullableString(item["id"]),
		"timestamp":  beeminderNullableInteger(item["timestamp"]),
		"daystamp":   beeminderNullableString(item["daystamp"]),
		"value":      beeminderNullableNumber(item["value"]),
		"comment":    beeminderNullableString(item["comment"]),
		"requestid":  beeminderNullableString(item["requestid"]),
		"updated_at": beeminderNullableInteger(item["updated_at"]),
		"raw":        item,
	}
}

func beeminderUser(item map[string]any) map[string]any {
	var deletedGoals any
	if items, ok := item["deleted_goals"].([]any); ok {
		goals := make([]any, 0, len(items))
		for _, goal := range items {
			if object, ok := goal.(map[string]any); ok {
				goals = append(goals, object)
			}
		}
		deletedGoals = goals
	}

	return map[string]any{
		"username":      beeminderString(item["username"]),
		"timezone":      beeminderNullableString(item["timezone"]),
		"updated_at":    beeminderNullableInteger(item["updated_at"]),
		"goals":         beeminderAnyList(item["goals"]),
		"deadbeat":      beeminderNullableBoolean(item["deadbeat"]),
		"urgency_load":  beeminderNullableNumber(item["urgency_load"]),
		"deleted_goals": deletedGoals,
		"raw":           item,
	}
}

func beeminderAnyList(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}

	return []any{}
}

func beeminderObjectArray(value any) any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			objects = append(objects, object)
		}
	}

	return objects
}

type beeminderProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBeeminderProxy() *beeminderProxy {
	return &beeminderProxy{
		baseURL: beeminderBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *beeminderProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Beeminder")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("auth_token", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Beeminder Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
