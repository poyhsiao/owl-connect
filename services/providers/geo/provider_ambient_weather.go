package geo

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const ambientWeatherAPIBaseURL = "https://rt.ambientweather.net"

// ambientWeatherCredential holds the fields the api_key credential carries
// beside apiKey: Ambient Weather needs an application key on every request.
type ambientWeatherCredential struct {
	ApplicationKey          string `json:"applicationKey"`
	DefaultDeviceMacAddress string `json:"defaultDeviceMacAddress"`
}

// ambientWeatherExecutor implements the Ambient Weather device and history
// actions.
type ambientWeatherExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmbientWeatherExecutor() *ambientWeatherExecutor {
	return &ambientWeatherExecutor{client: http.DefaultClient, baseURL: ambientWeatherAPIBaseURL}
}

func (e *ambientWeatherExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Ambient Weather", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}
	credential, err := readAmbientWeatherCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "ambient_weather.list_devices":
		return e.listDevices(ctx, auth, credential)
	case "ambient_weather.get_latest_device_data":
		return e.getLatestDeviceData(ctx, req.Input, auth, credential)
	case "ambient_weather.get_device_history":
		return e.getDeviceHistory(ctx, req.Input, auth, credential)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readAmbientWeatherCredential(credentials string) (ambientWeatherCredential, error) {
	var credential ambientWeatherCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ambientWeatherCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Ambient Weather Connection credential must be a JSON object.")
	}
	credential.ApplicationKey = strings.TrimSpace(credential.ApplicationKey)
	credential.DefaultDeviceMacAddress = strings.TrimSpace(credential.DefaultDeviceMacAddress)
	if credential.ApplicationKey == "" {
		return ambientWeatherCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Ambient Weather Connection credential needs an applicationKey.")
	}

	return credential, nil
}

func (e *ambientWeatherExecutor) get(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, credential ambientWeatherCredential) (any, error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("applicationKey", credential.ApplicationKey)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, credential.ApplicationKey), auth.QueryValue)
	}

	payload := ambientWeatherPayload(raw)
	if status < 200 || status >= 300 {
		return nil, ambientWeatherError(status, payload)
	}

	return payload, nil
}

func ambientWeatherPayload(raw []byte) any {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		text := strings.TrimSpace(string(raw))
		if text == "" {
			return nil
		}

		return text
	}

	return value
}

func ambientWeatherError(status int, payload any) error {
	message := ambientWeatherMessage(payload)
	if message == "" {
		message = "Ambient Weather request failed."
	}

	return providers.ProviderStatusError(status, message)
}

func ambientWeatherMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record := ambientWeatherObject(payload)
	if record == nil {
		return ""
	}
	for _, field := range []string{"message", "error", "description"} {
		if text := strings.TrimSpace(ambientWeatherString(record[field])); text != "" {
			return text
		}
	}

	return ""
}

func (e *ambientWeatherExecutor) listDevices(ctx context.Context, auth providers.APIKeyAuth, credential ambientWeatherCredential) (any, error) {
	devices, err := e.fetchDevices(ctx, auth, credential)
	if err != nil {
		return nil, err
	}
	normalized := make([]any, 0, len(devices))
	for _, device := range devices {
		normalized = append(normalized, device.fields())
	}

	return map[string]any{"devices": normalized}, nil
}

func (e *ambientWeatherExecutor) getLatestDeviceData(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, credential ambientWeatherCredential) (any, error) {
	device, err := e.resolveDevice(ctx, input, auth, credential)
	if err != nil {
		return nil, err
	}
	records, err := e.fetchRecords(ctx, device.MacAddress, url.Values{"limit": {"1"}}, auth, credential)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambient Weather returned no observation records for device %s.", device.MacAddress)
	}

	return map[string]any{"device": device.fields(), "record": records[0]}, nil
}

func (e *ambientWeatherExecutor) getDeviceHistory(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, credential ambientWeatherCredential) (any, error) {
	device, err := e.resolveDevice(ctx, input, auth, credential)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if endDate, ok, err := ambientWeatherEndDate(input); err != nil {
		return nil, err
	} else if ok {
		query.Set("endDate", strconv.FormatInt(endDate, 10))
	}
	records, err := e.fetchRecords(ctx, device.MacAddress, query, auth, credential)
	if err != nil {
		return nil, err
	}

	return map[string]any{"device": device.fields(), "records": records}, nil
}

func ambientWeatherEndDate(input map[string]any) (int64, bool, error) {
	value, exists := input["endDate"]
	if !exists || value == nil {
		return 0, false, nil
	}

	switch typed := value.(type) {
	case int:
		return int64(typed), true, nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed != math.Trunc(typed) {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "endDate must be a valid ISO 8601 timestamp or Unix millisecond timestamp.")
		}

		return int64(typed), true, nil
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false, nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
			if parsed, err := time.Parse(layout, text); err == nil {
				return parsed.UnixMilli(), true, nil
			}
		}

		return 0, false, contract.Errorf(contract.ErrInvalidInput, "endDate must be a valid ISO 8601 timestamp or Unix millisecond timestamp.")
	default:
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "endDate must be a valid ISO 8601 timestamp or Unix millisecond timestamp.")
	}
}

type ambientWeatherDevice struct {
	MacAddress string
	Info       map[string]any
	LastData   map[string]any
}

func (d ambientWeatherDevice) fields() map[string]any {
	return map[string]any{"macAddress": d.MacAddress, "info": d.Info, "lastData": d.LastData}
}

func (e *ambientWeatherExecutor) resolveDevice(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, credential ambientWeatherCredential) (ambientWeatherDevice, error) {
	devices, err := e.fetchDevices(ctx, auth, credential)
	if err != nil {
		return ambientWeatherDevice{}, err
	}

	if explicit := strings.TrimSpace(providers.ProviderOptionalString(input, "macAddress")); explicit != "" {
		for _, device := range devices {
			if device.MacAddress == explicit {
				return device, nil
			}
		}

		return ambientWeatherDevice{}, providers.ProviderStatusError(http.StatusNotFound, "Ambient Weather device not found: "+explicit)
	}
	if credential.DefaultDeviceMacAddress != "" {
		for _, device := range devices {
			if device.MacAddress == credential.DefaultDeviceMacAddress {
				return device, nil
			}
		}
	}
	if len(devices) == 1 {
		return devices[0], nil
	}
	if len(devices) == 0 {
		return ambientWeatherDevice{}, contract.Errorf(contract.ErrInvalidInput, "No Ambient Weather devices are available.")
	}

	return ambientWeatherDevice{}, contract.Errorf(contract.ErrInvalidInput, "macAddress is required when multiple Ambient Weather devices are connected.")
}

func (e *ambientWeatherExecutor) fetchDevices(ctx context.Context, auth providers.APIKeyAuth, credential ambientWeatherCredential) ([]ambientWeatherDevice, error) {
	payload, err := e.get(ctx, "/v1/devices", nil, auth, credential)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambient Weather devices response must be an array.")
	}
	devices := make([]ambientWeatherDevice, 0, len(items))
	for index, item := range items {
		record, err := ambientWeatherRequireObject(item, "Ambient Weather devices["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		macAddress := strings.TrimSpace(ambientWeatherString(record["macAddress"]))
		if macAddress == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ambient Weather devices[%d].macAddress is required.", index)
		}
		info := ambientWeatherObject(record["info"])
		if info == nil {
			info = map[string]any{}
		}
		lastData := ambientWeatherObject(record["lastData"])
		if lastData == nil {
			lastData = map[string]any{}
		}
		devices = append(devices, ambientWeatherDevice{MacAddress: macAddress, Info: info, LastData: lastData})
	}

	return devices, nil
}

func (e *ambientWeatherExecutor) fetchRecords(ctx context.Context, macAddress string, query url.Values, auth providers.APIKeyAuth, credential ambientWeatherCredential) ([]any, error) {
	payload, err := e.get(ctx, "/v1/devices/"+url.PathEscape(macAddress), query, auth, credential)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ambient Weather device history response must be an array.")
	}
	records := make([]any, 0, len(items))
	for index, item := range items {
		record, err := ambientWeatherRequireObject(item, "Ambient Weather records["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}

	return records, nil
}

func ambientWeatherRequireObject(value any, label string) (map[string]any, error) {
	object := ambientWeatherObject(value)
	if object == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return object, nil
}

func ambientWeatherObject(value any) map[string]any {
	object, _ := value.(map[string]any)

	return object
}

func ambientWeatherString(value any) string {
	text, _ := value.(string)

	return text
}
