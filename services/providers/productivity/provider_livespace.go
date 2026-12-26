package productivity

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	livespaceDefaultBaseURL  = "https://{subdomain}.livespace.io/api/public/json/"
	livespaceTokenMethodPath = "_Api/auth_call/_api_method/getToken"
	livespaceTokenFormKey    = "_api_auth"
	livespaceTokenFormValue  = "key"
	livespaceTokenFormAPIKey = "_api_key"
	livespaceDataFormKey     = "data"
	livespaceSignatureField  = "_api_sha"
	livespaceSessionField    = "_api_session"
	livespaceAuthField       = "_api_auth"
	livespaceAPIKeyField     = "_api_key"
)

type livespaceCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
	Subdomain string `json:"subdomain"`
}

// livespaceExecutor implements the Livespace CRM JSON API actions.
type livespaceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLivespaceExecutor() *livespaceExecutor {
	return &livespaceExecutor{client: http.DefaultClient, baseURL: livespaceDefaultBaseURL}
}

func (e *livespaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := livespaceReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	methodPath, data, err := livespaceRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	baseURL, err := livespaceResolveBaseURL(e.baseURL, credential.Subdomain)
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set(livespaceTokenFormKey, livespaceTokenFormValue)
	form.Set(livespaceTokenFormAPIKey, credential.APIKey)
	tokenPayload, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: baseURL + livespaceTokenMethodPath,
		Form: form,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}
	if status < 200 || status >= 300 {
		err := providers.ProviderStatusError(status, livespaceErrorMessage(tokenPayload, http.StatusText(status)))
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}
	tokenObject, err := livespaceNormalizePayload(tokenPayload)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}
	tokenData, _ := tokenObject["data"].(map[string]any)
	token := providers.ProviderStringOrEmpty(tokenData["token"])
	sessionID := providers.ProviderStringOrEmpty(tokenData["session_id"])
	if token == "" || sessionID == "" {
		err := contract.Errorf(contract.ErrProviderRequest, "Livespace token response is missing token data.")
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}

	sum := sha1.Sum([]byte(credential.APIKey + token + credential.APISecret))
	data[livespaceAuthField] = livespaceTokenFormValue
	data[livespaceAPIKeyField] = credential.APIKey
	data[livespaceSignatureField] = hex.EncodeToString(sum[:])
	data[livespaceSessionField] = sessionID
	signed, err := json.Marshal(data)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Livespace request data is not JSON serializable.")
	}
	form = url.Values{}
	form.Set(livespaceDataFormKey, string(signed))
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: baseURL + methodPath, Form: form,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}
	if status < 200 || status >= 300 {
		err := providers.ProviderStatusError(status, livespaceErrorMessage(raw, http.StatusText(status)))
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}
	out, err := livespaceNormalizePayload(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.APIKey), credential.APISecret)
	}

	return out, nil
}

func livespaceReadCredential(credentials string) (livespaceCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Livespace")
	if err != nil {
		return livespaceCredential{}, err
	}
	var credential livespaceCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return livespaceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Livespace Connection credential must be JSON with apiKey, apiSecret, and subdomain.")
	}
	credential.APIKey = apiKey
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	credential.Subdomain = strings.TrimSpace(credential.Subdomain)
	if credential.APISecret == "" || credential.Subdomain == "" {
		return livespaceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Livespace Connection credential needs apiSecret and subdomain.")
	}
	if _, err := livespaceNormalizeSubdomain(credential.Subdomain); err != nil {
		return livespaceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Livespace Connection credential subdomain is invalid.")
	}

	return credential, nil
}

func livespaceNormalizeSubdomain(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "Livespace subdomain is required.")
	}
	host := trimmed
	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrInvalidInput, "Livespace workspace URL must use https.")
		}
		host = parsed.Hostname()
	} else if strings.Contains(trimmed, "/") || strings.Contains(trimmed, ":") {
		return "", contract.Errorf(contract.ErrInvalidInput, "Livespace subdomain must not include a path or port.")
	}
	host = strings.ToLower(host)
	if strings.HasSuffix(host, ".livespace.io") {
		account := strings.TrimSuffix(host, ".livespace.io")
		if account == "" || strings.Contains(account, ".") {
			return "", contract.Errorf(contract.ErrInvalidInput, "Livespace workspace host is invalid.")
		}
		return account, nil
	}
	if strings.ContainsAny(host, ".:") {
		return "", contract.Errorf(contract.ErrInvalidInput, "Livespace subdomain must be an account subdomain or a livespace.io workspace URL.")
	}

	return host, nil
}

func livespaceResolveBaseURL(baseURL, subdomain string) (string, error) {
	account, err := livespaceNormalizeSubdomain(subdomain)
	if err != nil {
		return "", err
	}
	if baseURL == livespaceDefaultBaseURL {
		return "https://" + account + ".livespace.io/api/public/json/", nil
	}

	return baseURL, nil
}

func livespaceRequestSpec(action string, input map[string]any) (string, map[string]any, error) {
	data := map[string]any{}
	switch action {
	case "livespace.get_current_user":
		return "Default/User_getInfo", data, nil
	case "livespace.list_users":
		return "Default/User_getAll", data, nil
	case "livespace.get_person", "livespace.get_company":
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		objectType := "contact"
		if action == "livespace.get_company" {
			objectType = "company"
		}
		return "Contact/get", map[string]any{"type": objectType, "id": id}, nil
	case "livespace.list_people", "livespace.list_companies":
		objectType := "contact"
		if action == "livespace.list_companies" {
			objectType = "company"
		}
		data["type"] = objectType
		livespaceCopyInt(data, input, "limit", "offset")
		return "Contact/getAllSimple", data, nil
	case "livespace.search_people", "livespace.search_companies", "livespace.search_deals":
		query, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return "", nil, err
		}
		objectType := map[string]string{
			"livespace.search_people":    "contact",
			"livespace.search_companies": "company",
			"livespace.search_deals":     "deal",
		}[action]
		data["object_type"] = objectType
		data["q"] = query
		for _, key := range []string{"type", "condition"} {
			if text := providers.ProviderOptionalString(input, key); text != "" {
				data[key] = text
			}
		}
		livespaceCopyInt(data, input, "limit", "offset")
		return "Search/getResult", data, nil
	case "livespace.create_person", "livespace.create_company", "livespace.create_deal", "livespace.create_task":
		spec := map[string]struct{ path, key string }{
			"livespace.create_person":  {"Contact/addContact", "contact"},
			"livespace.create_company": {"Contact/addCompany", "company"},
			"livespace.create_deal":    {"Deal/addDeal", "deal"},
			"livespace.create_task":    {"Todo/addTodo", "todo"},
		}[action]
		record, err := livespaceRequiredObject(input, spec.key)
		if err != nil {
			return "", nil, err
		}
		return spec.path, map[string]any{spec.key: record}, nil
	case "livespace.delete_task":
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		return "Todo/removeTodo", map[string]any{"id": id}, nil
	case "livespace.update_person", "livespace.update_company", "livespace.update_deal", "livespace.update_task":
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		spec := map[string]struct{ path, key string }{
			"livespace.update_person":  {"Contact/editContact", "contact"},
			"livespace.update_company": {"Contact/editCompany", "company"},
			"livespace.update_deal":    {"Deal/editDeal", "deal"},
			"livespace.update_task":    {"Todo/editTodo", "todo"},
		}[action]
		record, err := livespaceRequiredObject(input, spec.key)
		if err != nil {
			return "", nil, err
		}
		record["id"] = id
		return spec.path, map[string]any{spec.key: record}, nil
	case "livespace.delete_person", "livespace.delete_company", "livespace.delete_deal":
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		spec := map[string]struct{ path, key string }{
			"livespace.delete_person":  {"Contact/deleteContact", "contact"},
			"livespace.delete_company": {"Contact/deleteCompany", "company"},
			"livespace.delete_deal":    {"Deal/deleteDeal", "deal"},
		}[action]
		return spec.path, map[string]any{spec.key: map[string]any{"id": id}}, nil
	case "livespace.get_deal":
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		return "Deal/get", map[string]any{"id": id}, nil
	case "livespace.list_deals", "livespace.list_tasks":
		if filters, ok := input["filters"].(map[string]any); ok {
			data = filters
		}
		path := "Deal/getAll"
		if action == "livespace.list_tasks" {
			path = "Todo/getTodoObjects"
		}
		return path, data, nil
	case "livespace.get_task":
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		return "Todo/get", map[string]any{"id": id}, nil
	case "livespace.get_tasks_for_object":
		objectType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return "", nil, err
		}
		id, err := livespaceRequiredInt(input)
		if err != nil {
			return "", nil, err
		}
		return "Todo/getForObject", map[string]any{"type": objectType, "id": id}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func livespaceRequiredInt(input map[string]any) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil || !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "id is required.")
	}

	return id, nil
}

func livespaceRequiredObject(input map[string]any, key string) (map[string]any, error) {
	record, ok := input[key].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", key)
	}

	return record, nil
}

func livespaceCopyInt(data, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			data[key] = value
		}
	}
}

func livespaceNormalizePayload(raw []byte) (map[string]any, error) {
	object, err := providers.ProviderJSONObject(raw, "Livespace")
	if err != nil {
		return nil, err
	}
	if status, ok := object["status"].(bool); ok && !status {
		result, _, _ := providers.ProviderOptionalInt(object, "result")
		return nil, livespaceAPIError(result, livespaceErrorMessage(object["error"], "Livespace API request failed"))
	}

	return object, nil
}

func livespaceAPIError(result int, message string) error {
	switch {
	case result == 530 || (result >= 560 && result <= 564):
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusUnauthorized, Message: message}
	case result == 540:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusForbidden, Message: message}
	case result == 400 || result == 420 || (result >= 514 && result <= 516) || result == 550:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}

func livespaceErrorMessage(value any, fallback string) string {
	if text := providers.ProviderStringOrEmpty(value); text != "" {
		return text
	}
	if object, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "msg"} {
			if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
				return text
			}
		}
	}

	return fallback
}
