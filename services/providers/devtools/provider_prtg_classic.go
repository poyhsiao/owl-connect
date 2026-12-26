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

type prtgClassicExecutor struct {
	client              *http.Client
	baseURL             string
	allowPrivateNetwork bool
}

func NewPrtgClassicExecutor() *prtgClassicExecutor {
	return &prtgClassicExecutor{client: http.DefaultClient, allowPrivateNetwork: providers.AllowPrivateNetwork()}
}

var prtgClassicActionNames = map[string]bool{
	"prtg_classic.list_sensors": true,
	"prtg_classic.list_devices": true,
}

var prtgClassicSensorColumns = []string{
	"objid", "probe", "group", "device", "sensor", "status", "message", "lastvalue", "priority", "favorite",
}
var prtgClassicDeviceColumns = []string{
	"objid", "probe", "group", "device", "host", "status", "message", "priority", "favorite",
}

type prtgClassicCredential struct {
	APIKey       string `json:"apiKey"`
	InstanceURL  string `json:"instanceUrl"`
	APIBaseURL   string `json:"apiBaseUrl"`
}

func (e *prtgClassicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !prtgClassicActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic Connection has no api_key credential.")
	}
	var credential prtgClassicCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic Connection credential must be JSON with an apiKey and instanceUrl.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic Connection credential needs an apiKey.")
	}
	baseURL, err := e.resolveBaseURL(credential)
	if err != nil {
		return nil, err
	}

	sensors := req.ActionID == "prtg_classic.list_sensors"
	columns := prtgClassicDeviceColumns
	content := "devices"
	if sensors {
		columns, content = prtgClassicSensorColumns, "sensors"
	}
	query, err := prtgClassicQuery(req.Input, columns)
	if err != nil {
		return nil, err
	}
	query.Set("content", content)
	query.Set("columns", strings.Join(columns, ","))
	query.Set("apitoken", secret)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(baseURL, "/") + "/table.json?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, prtgClassicStatusError(raw, status, secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PRTG Classic returned an invalid table payload.")
	}
	if message := prtgClassicErrorMessage(body); message != "" {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadRequest, message), secret)
	}
	rows, ok := body[content].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PRTG Classic returned an invalid %s table payload.", content)
	}
	result := map[string]any{content: rows, "raw": body}
	if treeSize, ok := prtgClassicInt(body["treesize"]); ok {
		result["treeSize"] = treeSize
	}
	if version, ok := body["prtg-version"].(string); ok && strings.TrimSpace(version) != "" {
		result["prtgVersion"] = strings.TrimSpace(version)
	}
	return result, nil
}

func (e *prtgClassicExecutor) resolveBaseURL(credential prtgClassicCredential) (string, error) {
	raw := strings.TrimSpace(credential.APIBaseURL)
	instance := strings.TrimSpace(credential.InstanceURL)
	if raw == "" && instance == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic Connection credential needs an instanceUrl.")
	}
	if e.baseURL != "" {
		return e.baseURL, nil
	}
	if raw == "" {
		if !strings.HasPrefix(instance, "https://") && !strings.HasPrefix(instance, "http://") {
			instance = "https://" + instance
		}
		parsed, err := url.Parse(instance)
		if err != nil || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic instanceUrl must be a valid HTTPS URL.")
		}
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic instanceUrl must use https.")
		}
		if !e.allowPrivateNetwork {
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return "", contract.Errorf(contract.ErrCredentialInvalid, "The PRTG Classic instanceUrl must point to a public host.")
			}
		}
		path := strings.TrimRight(parsed.Path, "/")
		path = strings.TrimSuffix(path, "/api")
		raw = "https://" + parsed.Host + path + "/api"
	}
	return raw, nil
}

func prtgClassicQuery(input map[string]any, allowedSort []string) (url.Values, error) {
	query := url.Values{}
	if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
		return nil, err
	} else if ok {
		if count < 1 || count > 50000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "count must be between 1 and 50000.")
		}
		query.Set("count", strconv.Itoa(count))
	}
	if start, ok, err := providers.ProviderOptionalInt(input, "start"); err != nil {
		return nil, err
	} else if ok {
		if start < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "start must be non-negative.")
		}
		query.Set("start", strconv.Itoa(start))
	}
	if objectID, ok, err := providers.ProviderOptionalInt(input, "objectId"); err != nil {
		return nil, err
	} else if ok {
		if objectID < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "objectId must be non-negative.")
		}
		query.Set("id", strconv.Itoa(objectID))
	}
	if rawStatus, exists := input["filterStatus"]; exists && rawStatus != nil {
		items, ok := rawStatus.([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filterStatus must be a non-empty array.")
		}
		for _, item := range items {
			status, ok := prtgClassicInt(item)
			if !ok || status < 1 || status > 14 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filterStatus values must be between 1 and 14.")
			}
			query.Add("filter_status", strconv.Itoa(status))
		}
	}
	descending, _, err := providers.ProviderOptionalBool(input, "sortDescending")
	if err != nil {
		return nil, err
	}
	sortBy := strings.TrimSpace(providers.ProviderOptionalString(input, "sortBy"))
	if sortBy == "" {
		if descending {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortDescending requires sortBy.")
		}
	} else {
		valid := false
		for _, column := range allowedSort {
			if sortBy == column {
				valid = true
				break
			}
		}
		if !valid {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortBy is not a supported PRTG column.")
		}
		if descending {
			sortBy = "-" + sortBy
		}
		query.Set("sortby", sortBy)
	}
	for inputKey, queryKey := range map[string]string{
		"filterTags":   "filter_tags",
		"filterType":   "filter_type",
		"filterDevice": "filter_device",
		"filterSensor": "filter_sensor",
		"filterHost":   "filter_host",
	} {
		value := strings.TrimSpace(providers.ProviderOptionalString(input, inputKey))
		if value == "" {
			continue
		}
		if inputKey == "filterTags" && !strings.HasPrefix(value, "@tag(") {
			value = "@tag(" + value + ")"
		}
		query.Set(queryKey, value)
	}
	return query, nil
}

func prtgClassicInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	}
	return 0, false
}

func prtgClassicErrorMessage(body map[string]any) string {
	for _, key := range []string{"error", "message", "messages"} {
		if text, ok := body[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func prtgClassicStatusError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "PRTG Classic request failed with HTTP " + strconv.Itoa(status)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
