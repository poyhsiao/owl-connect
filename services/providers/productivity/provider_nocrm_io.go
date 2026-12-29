package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type nocrmIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNocrmIOExecutor() *nocrmIOExecutor {
	return &nocrmIOExecutor{client: http.DefaultClient}
}

var nocrmIOSubdomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`)

var nocrmIOActionNames = map[string]bool{
	"nocrm_io.list_teams":                      true,
	"nocrm_io.create_lead":                     true,
	"nocrm_io.duplicate_lead":                  true,
	"nocrm_io.change_lead_status_to_standby":   true,
	"nocrm_io.change_lead_status_to_cancelled": true,
	"nocrm_io.assign_lead_to_user":             true,
	"nocrm_io.add_tag_to_lead":                 true,
	"nocrm_io.append_to_lead_description":      true,
	"nocrm_io.delete_lead":                     true,
}

func (e *nocrmIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nocrmIOActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The noCRM.io Connection credential is required.")
	}
	var credential struct {
		APIKey    string `json:"apiKey"`
		Subdomain string `json:"subdomain"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The noCRM.io Connection credential must be JSON.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	subdomain, err := nocrmIONormalizeSubdomain(credential.Subdomain)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://" + subdomain + ".nocrm.io"
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "nocrm_io.list_teams":
		path = "/api/v2/teams"
	case "nocrm_io.create_lead":
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		description, err := providers.ProviderInputString(req.Input, "description")
		if err != nil {
			return nil, err
		}
		payload := nocrmIOCompact(map[string]any{
			"title": title, "description": description,
			"user_id":    nocrmIOIdentifier(req.Input["userId"]),
			"step":       nocrmIOIdentifier(req.Input["step"]),
			"created_at": providers.ProviderOptionalString(req.Input, "createdAt"),
		})
		if tags, ok := req.Input["tags"].([]any); ok {
			values := make([]string, 0, len(tags))
			for _, tag := range tags {
				text, ok := tag.(string)
				if !ok || strings.TrimSpace(text) == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array of non-empty strings.")
				}
				values = append(values, text)
			}
			payload["tags"] = values
		}
		method, path, body = http.MethodPost, "/api/v2/leads", payload
	case "nocrm_io.duplicate_lead":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		step, err := nocrmIOIdentifierRequired(req.Input, "step")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/v2/leads/"+providers.JSEncode(leadID)+"/duplicate_lead", map[string]any{"step": step}
	case "nocrm_io.change_lead_status_to_standby":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		days, ok, err := providers.ProviderOptionalInt(req.Input, "days")
		if err != nil || !ok || days <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "days must be a positive integer.")
		}
		query.Set("days", strconv.Itoa(days))
		if activityID, ok, err := providers.ProviderOptionalInt(req.Input, "activityId"); err != nil {
			return nil, err
		} else if ok {
			query.Set("activity_id", strconv.Itoa(activityID))
		}
		path = "/api/simple/leads/" + providers.JSEncode(leadID) + "/standby"
	case "nocrm_io.change_lead_status_to_cancelled":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		path = "/api/simple/leads/" + providers.JSEncode(leadID) + "/cancelled"
	case "nocrm_io.assign_lead_to_user":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		userID, err := nocrmIOIdentifierRequired(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/api/v2/leads/"+providers.JSEncode(leadID)+"/assign", map[string]any{"user_id": userID}
	case "nocrm_io.add_tag_to_lead":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		tag, err := providers.ProviderInputString(req.Input, "tag")
		if err != nil {
			return nil, err
		}
		path = "/api/simple/leads/" + providers.JSEncode(leadID) + "/add_tag"
		query.Set("tag", tag)
	case "nocrm_io.append_to_lead_description":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		text, err := providers.ProviderInputString(req.Input, "toAppend")
		if err != nil {
			return nil, err
		}
		path = "/api/simple/leads/" + providers.JSEncode(leadID) + "/append_to_description"
		query.Set("to_append", text)
	case "nocrm_io.delete_lead":
		leadID, err := nocrmIOIdentifierRequired(req.Input, "leadId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/api/v2/leads/"+providers.JSEncode(leadID)
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"x-api-key": credential.APIKey, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	}, credential.APIKey)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "nocrm_io.list_teams" {
		teams, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "noCRM.io teams response must be an array.")
		}
		return map[string]any{"teams": teams}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "noCRM.io response must be an object.")
	}

	return map[string]any{"lead": object}, nil
}

func nocrmIONormalizeSubdomain(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(value, "https://") {
		value = strings.TrimPrefix(value, "https://")
	} else if strings.HasPrefix(value, "http://") {
		value = strings.TrimPrefix(value, "http://")
	}
	value = strings.TrimRight(value, "/")
	value = strings.TrimSuffix(value, ".nocrm.io")
	if !nocrmIOSubdomainPattern.MatchString(value) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The noCRM.io Connection subdomain is invalid.")
	}

	return value, nil
}

func nocrmIOIdentifier(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		if typed > 0 && typed == float64(int(typed)) {
			return strconv.Itoa(int(typed))
		}
	case int:
		if typed > 0 {
			return strconv.Itoa(typed)
		}
	}

	return ""
}

func nocrmIOIdentifierRequired(input map[string]any, name string) (string, error) {
	value := nocrmIOIdentifier(input[name])
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer or non-empty string.", name)
	}

	return value, nil
}

func nocrmIOCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
		case string:
			if typed != "" {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}

	return out
}
