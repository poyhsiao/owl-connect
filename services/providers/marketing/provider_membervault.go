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

const membervaultDefaultRootDomain = "mvsite.app"

type membervaultExecutor struct {
	client  *http.Client
	baseURL string
	// AllowPrivateNetwork permits custom MemberVault hosts on private networks.
	AllowPrivateNetwork bool
}

func NewMembervaultExecutor() *membervaultExecutor {
	return &membervaultExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *membervaultExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "membervault.list_courses", "membervault.add_user", "membervault.remove_user", "membervault.delete_user":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MemberVault", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.membervaultBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	var endpoint string
	query := url.Values{}
	switch req.ActionID {
	case "membervault.list_courses":
		endpoint = "get_courses"
	case "membervault.add_user":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		courseID, ok, err := providers.ProviderOptionalInt(req.Input, "courseId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "courseId must be an integer.")
		}
		endpoint = "add_user"
		query.Set("email", email)
		query.Set("course_id", strconv.Itoa(courseID))
		if name := providers.ProviderOptionalString(req.Input, "firstName"); name != "" {
			query.Set("first_name", name)
		}
		if name := providers.ProviderOptionalString(req.Input, "lastName"); name != "" {
			query.Set("last_name", name)
		}
	case "membervault.remove_user":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		courseID, ok, err := providers.ProviderOptionalInt(req.Input, "courseId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "courseId must be an integer.")
		}
		endpoint = "remove_user"
		query.Set("email", email)
		query.Set("course_id", strconv.Itoa(courseID))
	default:
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		endpoint = "delete_user"
		query.Set("email", email)
	}

	query.Set("apikey", secret)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(baseURL, "/") + "/" + endpoint + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		payload = map[string]any{"message": strings.TrimSpace(string(raw))}
	}
	message := membervaultPayloadMessage(payload)
	if status < 200 || status >= 300 || membervaultPayloadHasError(payload) {
		if message == "" {
			message = "MemberVault API request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "membervault.list_courses":
		courses := []any{}
		for _, candidate := range membervaultCourseCandidates(payload) {
			object, ok := candidate.(map[string]any)
			if !ok {
				continue
			}
			courseName := membervaultPayloadValue(object, "course_name", "courseName", "name", "title")
			name := ""
			if courseName != nil {
				name = membervaultStringValue(courseName)
			}
			courses = append(courses, map[string]any{
				"courseId":   membervaultPayloadValue(object, "course_id", "courseId", "id"),
				"courseName": name,
				"raw":        object,
			})
		}
		return map[string]any{"courses": courses, "raw": payload}, nil
	case "membervault.add_user":
		return map[string]any{
			"userId":  membervaultPayloadValue(payload, "user_id", "userId", "id"),
			"message": message,
			"raw":     payload,
		}, nil
	default:
		return map[string]any{"message": message, "raw": payload}, nil
	}
}

func (e *membervaultExecutor) membervaultBaseURL(credentials string) (string, error) {
	var credential struct {
		AccountURL string `json:"accountUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MemberVault Connection credential needs an accountUrl.")
	}
	accountURL := strings.TrimSpace(credential.AccountURL)
	if accountURL == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MemberVault Connection credential needs an accountUrl.")
	}
	if !strings.Contains(accountURL, "://") && !strings.Contains(accountURL, ".") && !strings.Contains(accountURL, "/") {
		account := strings.ToLower(accountURL)
		if account == "" || len(account) > 63 || account[0] == '-' || account[len(account)-1] == '-' {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "accountUrl must be a MemberVault account subdomain or URL.")
		}
		for _, r := range account {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return "", contract.Errorf(contract.ErrCredentialInvalid, "accountUrl must be a MemberVault account subdomain or URL.")
			}
		}
		if e.baseURL != "" {
			return strings.TrimRight(e.baseURL, "/"), nil
		}
		return "https://" + account + "." + membervaultDefaultRootDomain + "/api", nil
	}
	if !strings.Contains(accountURL, "://") {
		accountURL = "https://" + accountURL
	}
	parsed, err := url.Parse(accountURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "accountUrl must be an https MemberVault URL.")
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.HasSuffix(host, "."+membervaultDefaultRootDomain) && !strings.HasSuffix(host, ".vipmembervault.com") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "accountUrl must be a MemberVault mvsite.app or vipmembervault.com URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(host); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "accountUrl must be a public MemberVault URL.")
		}
	}
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/"), nil
	}
	return "https://" + parsed.Host + "/api", nil
}

func membervaultCourseCandidates(payload any) []any {
	if array, ok := payload.([]any); ok {
		return array
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{"courses", "Courses", "products", "Products"} {
		if array, ok := object[key].([]any); ok {
			return array
		}
	}
	if data, ok := object["data"].(map[string]any); ok {
		return membervaultCourseCandidates(data)
	}
	return []any{}
}

func membervaultPayloadValue(payload any, keys ...string) any {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range keys {
		if value := object[key]; value != nil {
			return value
		}
	}
	if data, ok := object["data"].(map[string]any); ok {
		return membervaultPayloadValue(data, keys...)
	}
	return nil
}

func membervaultPayloadMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	value := membervaultPayloadValue(payload, "message", "Message", "error")
	if value == nil {
		return ""
	}
	return membervaultStringValue(value)
}

func membervaultPayloadHasError(payload any) bool {
	object, ok := payload.(map[string]any)
	if !ok {
		return false
	}
	for _, key := range []string{"success", "successful"} {
		if value := object[key]; value != nil {
			if flag, ok := value.(bool); ok && !flag {
				return true
			}
			if text, ok := value.(string); ok && strings.EqualFold(text, "false") {
				return true
			}
		}
	}
	return membervaultMeaningfulValue(membervaultPayloadValue(payload, "error", "errors"))
}

func membervaultMeaningfulValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case bool:
		return typed
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

func membervaultStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}
