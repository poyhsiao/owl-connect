package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const configcatAPIBaseURL = "https://api.configcat.com"

type configcatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConfigcatExecutor() *configcatExecutor {
	return &configcatExecutor{client: http.DefaultClient, baseURL: configcatAPIBaseURL}
}

func (e *configcatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "configcat.get_me", "configcat.list_products", "configcat.list_configs",
		"configcat.list_environments", "configcat.list_settings",
		"configcat.get_setting_value", "configcat.list_setting_values":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	apiKey, password, err := configcatCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(apiKey + ":" + password))
	auth := "Basic " + encoded
	redact := func(err error) error {
		err = providers.ProviderRedactError(err, apiKey)
		err = providers.ProviderRedactError(err, password)
		return providers.ProviderRedactError(err, encoded)
	}

	var path string
	switch req.ActionID {
	case "configcat.get_me":
		path = "/v1/me"
	case "configcat.list_products":
		path = "/v1/products"
	case "configcat.list_configs":
		productID, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		path = "/v1/products/" + providers.JSEncode(productID) + "/configs"
	case "configcat.list_environments":
		productID, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		path = "/v1/products/" + providers.JSEncode(productID) + "/environments"
	case "configcat.list_settings":
		configID, err := providers.ProviderInputString(req.Input, "configId")
		if err != nil {
			return nil, err
		}
		path = "/v1/configs/" + providers.JSEncode(configID) + "/settings"
	case "configcat.get_setting_value":
		environmentID, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		settingID, ok, err := providers.ProviderOptionalInt(req.Input, "settingId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "settingId must be an integer.")
		}
		path = "/v1/environments/" + providers.JSEncode(environmentID) + "/settings/" + strconv.Itoa(settingID) + "/value"
	case "configcat.list_setting_values":
		configID, err := providers.ProviderInputString(req.Input, "configId")
		if err != nil {
			return nil, err
		}
		environmentID, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		path = "/v2/configs/" + providers.JSEncode(configID) + "/environments/" + providers.JSEncode(environmentID) + "/values"
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{"Authorization": auth},
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, message := configcatDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(providers.ProviderRedactKey(providers.ProviderRedactKey(message, apiKey), password), encoded))
	}

	object, _ := payload.(map[string]any)
	if object != nil {
		switch req.ActionID {
		case "configcat.get_me":
			return map[string]any{"user": configcatNormalizeUser(object)}, nil
		case "configcat.get_setting_value":
			return map[string]any{"settingValue": configcatNormalizeSettingValue(object)}, nil
		case "configcat.list_setting_values":
			slice, _ := object["settingFormulas"].([]any)
			values := make([]any, 0, len(slice))
			for _, item := range slice {
				if record, ok := item.(map[string]any); ok {
					values = append(values, configcatNormalizeFormula(record))
				}
			}
			return map[string]any{
				"config":        configcatNormalizeObject(object["config"]),
				"environment":   configcatNormalizeObject(object["environment"]),
				"readOnly":      object["readOnly"],
				"settingValues": values,
				"raw":           object,
			}, nil
		}
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ConfigCat response must be an array or object.")
	}
	key := map[string]string{
		"configcat.list_products":     "products",
		"configcat.list_configs":      "configs",
		"configcat.list_environments": "environments",
		"configcat.list_settings":     "settings",
	}[req.ActionID]
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ConfigCat item must be an object.")
		}
		if key == "settings" || key == "configs" || key == "environments" || key == "products" {
			normalized = append(normalized, configcatNormalizeObject(record))
		}
	}
	return map[string]any{key: normalized}, nil
}

func configcatCredentials(credentials string) (string, string, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "ConfigCat")
	if err != nil {
		return "", "", err
	}
	var extra struct {
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ConfigCat Connection credential must be JSON with apiKey and password.")
	}
	password := strings.TrimSpace(extra.Password)
	if password == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ConfigCat Connection credential needs a password.")
	}
	return apiKey, password, nil
}

func configcatDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "ConfigCat returned malformed JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "title", "detail", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if errObj, ok := item.(map[string]any); ok {
					for _, key := range []string{"message", "detail"} {
						if text, ok := errObj[key].(string); ok && strings.TrimSpace(text) != "" {
							return value, strings.TrimSpace(text)
						}
					}
				}
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}

func configcatNormalizeUser(record map[string]any) map[string]any {
	return map[string]any{"email": record["email"], "fullName": record["fullName"]}
}

func configcatNormalizeSettingValue(record map[string]any) map[string]any {
	setting := configcatNormalizeObject(record["setting"])
	out := configcatNormalizeObject(record)
	out["settingId"] = setting["settingId"]
	out["settingKey"] = setting["key"]
	out["settingName"] = setting["name"]
	out["settingType"] = setting["settingType"]
	if _, exists := record["value"]; !exists {
		out["value"] = nil
	}
	return out
}

func configcatNormalizeFormula(record map[string]any) map[string]any {
	setting := configcatNormalizeObject(record["setting"])
	return map[string]any{
		"settingId":               setting["settingId"],
		"settingKey":              setting["key"],
		"settingName":             setting["name"],
		"settingType":             setting["settingType"],
		"defaultValue":            record["defaultValue"],
		"updatedAt":               record["updatedAt"],
		"lastUpdaterUserEmail":    record["lastUpdaterUserEmail"],
		"lastUpdaterUserFullName": record["lastUpdaterUserFullName"],
		"raw":                     record,
	}
}

func configcatNormalizeObject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	out := map[string]any{"raw": record}
	copyKeys := []string{"productId", "configId", "environmentId", "settingId", "name", "description",
		"order", "reasonRequired", "approveRequired", "evaluationVersion", "key", "hint", "settingType",
		"isJson", "configName", "createdAt", "color", "value", "updatedAt", "lastUpdaterUserEmail",
		"lastUpdaterUserFullName", "readOnly", "organization"}
	for _, key := range copyKeys {
		if v, exists := record[key]; exists {
			if key == "organization" {
				out["organization"] = configcatNormalizeObject(v)
			} else {
				out[key] = v
			}
		}
	}
	if product, exists := record["product"]; exists {
		normal := configcatNormalizeObject(product)
		if _, ok := out["productId"]; !ok {
			out["productId"] = normal["productId"]
		}
		if _, ok := out["productName"]; !ok {
			out["productName"] = normal["name"]
		}
	}
	if config, exists := record["config"]; exists {
		normal := configcatNormalizeObject(config)
		out["configId"] = normal["configId"]
		out["configName"] = normal["name"]
	}
	if environment, exists := record["environment"]; exists {
		normal := configcatNormalizeObject(environment)
		out["environmentId"] = normal["environmentId"]
		out["environmentName"] = normal["name"]
	}
	if setting, exists := record["setting"]; exists {
		normal := configcatNormalizeObject(setting)
		out["settingId"] = normal["settingId"]
		out["settingKey"] = normal["key"]
		out["settingName"] = normal["name"]
		out["settingType"] = normal["settingType"]
	}
	return out
}
