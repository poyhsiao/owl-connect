package marketing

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

const instabotBaseURL = "https://api.instabot.io/v1"

type instabotCredential struct {
	APIKey       string `json:"apiKey"`
	MasterAPIKey string `json:"masterApiKey"`
	Values       struct {
		MasterAPIKey string `json:"masterApiKey"`
	} `json:"values"`
}

// instabotExecutor implements Instabot user management actions.
type instabotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInstabotExecutor() *instabotExecutor {
	return &instabotExecutor{client: http.DefaultClient, baseURL: instabotBaseURL}
}

func (e *instabotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "instabot.create_user", "instabot.get_user", "instabot.list_users", "instabot.list_updated_users",
		"instabot.update_user", "instabot.delete_user", "instabot.restore_user":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, masterKey, err := instabotResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	method, path := http.MethodGet, ""
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "instabot.create_user":
		if _, err := providers.ProviderInputString(input, "userName"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(input, "userPassword"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/users", input
	case "instabot.get_user":
		id, err := instabotUserID(input)
		if err != nil {
			return nil, err
		}
		path = "/users/" + id
		if resolve := instabotResolve(input["resolve"]); resolve != "" {
			query.Set("resolve", resolve)
		}
	case "instabot.list_users", "instabot.list_updated_users":
		path = "/users"
		if req.ActionID == "instabot.list_updated_users" {
			since, err := providers.ProviderInputString(input, "since")
			if err != nil {
				return nil, err
			}
			path = "/users/lastUpdated"
			query.Set("since", since)
		}
		query.Set("type", "all")
		if resolve := instabotResolve(input["resolve"]); resolve != "" {
			query.Set("resolve", resolve)
		}
		for _, field := range []string{"limit", "skip"} {
			if value, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
				return nil, err
			} else if ok {
				if value < 0 || (field == "limit" && value == 0) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
				}
				query.Set(field, strconv.Itoa(value))
			}
		}
		if orderBy := providers.ProviderOptionalString(input, "orderBy"); orderBy != "" {
			query.Set("orderBy", orderBy)
		}
		if total, ok := input["getTotalCount"].(bool); ok {
			query.Set("getTotalCount", strconv.FormatBool(total))
		}
	case "instabot.update_user":
		id, err := instabotUserID(input)
		if err != nil {
			return nil, err
		}
		cleaned := make(map[string]any, len(input))
		for key, value := range input {
			if key != "userId" {
				cleaned[key] = value
			}
		}
		if len(cleaned) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one writable user field is required.")
		}
		method, path, body = http.MethodPut, "/users/"+id, cleaned
	case "instabot.delete_user":
		id, err := instabotUserID(input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/users/"+id
	case "instabot.restore_user":
		id, err := instabotUserID(input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/users/"+id+"/restore"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"x-instabot-api-key": apiKey,
		"authorization":      "X-Instabot-Master-Api-Key " + masterKey,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), masterKey)
	}
	payload := instabotPayload(raw)
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		return nil, instabotError(providers.ProviderStatusError(status, instabotMessage(record, status)), apiKey, masterKey)
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Instabot returned an invalid payload.")
	}
	if code, ok := record["apiStatusCode"].(string); ok && code != "" && code != "Success" {
		return nil, instabotError(providers.ProviderStatusError(http.StatusBadGateway, instabotMessage(record, http.StatusBadGateway)), apiKey, masterKey)
	}
	statusOut := map[string]any{"apiStatusCode": "Success", "apiStatusMessage": instabotNullableString(record["apiStatusMessage"])}
	switch req.ActionID {
	case "instabot.create_user":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Instabot create user response is missing data.")
		}
		userID, ok := data["objectId"].(float64)
		if !ok || userID < 1 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Instabot create user response is missing objectId.")
		}
		return map[string]any{"status": statusOut, "userId": userID}, nil
	case "instabot.get_user":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Instabot get user response is missing data.")
		}
		return map[string]any{"status": statusOut, "user": data}, nil
	case "instabot.list_users", "instabot.list_updated_users":
		users := []any{}
		if items, ok := record["data"].([]any); ok {
			for _, item := range items {
				if object, ok := item.(map[string]any); ok {
					users = append(users, object)
				}
			}
		}
		var hasMore any
		if value, ok := record["hasMoreRecords"].(bool); ok {
			hasMore = value
		}
		var totalCount any
		if value, ok := record["totalCount"].(float64); ok && value == float64(int(value)) {
			totalCount = value
		}
		return map[string]any{"status": statusOut, "users": users, "hasMoreRecords": hasMore, "totalCount": totalCount}, nil
	default:
		return map[string]any{"status": statusOut}, nil
	}
}

func instabotResolveCredential(credentials string) (string, string, error) {
	var credential instabotCredential
	if strings.TrimSpace(credentials) == "" || json.Unmarshal([]byte(credentials), &credential) != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Instabot Connection credential must be JSON with apiKey and masterApiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	master := strings.TrimSpace(credential.MasterAPIKey)
	if master == "" {
		master = strings.TrimSpace(credential.Values.MasterAPIKey)
	}
	if apiKey == "" || master == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Instabot Connection credential needs apiKey and masterApiKey.")
	}
	return apiKey, master, nil
}

func instabotUserID(input map[string]any) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "userId")
	if err != nil || !ok || value < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "userId must be a positive integer.")
	}
	return strconv.Itoa(value), nil
}

func instabotResolve(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	fields := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			fields = append(fields, text)
		}
	}
	return strings.Join(fields, ",")
}

func instabotPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{"apiStatusCode": "Success"}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func instabotMessage(record map[string]any, status int) string {
	if text := instabotNullableString(record["apiStatusMessage"]); text != "" {
		return text
	}
	if text := instabotNullableString(record["message"]); text != "" {
		return text
	}
	return "Instabot request failed with status " + strconv.Itoa(status)
}

func instabotNullableString(value any) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return ""
}

func instabotError(err error, apiKey, masterKey string) error {
	return providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), masterKey)
}
