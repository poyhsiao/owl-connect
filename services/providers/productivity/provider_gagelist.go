package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	gagelistAPIBaseURL = "https://gagelist.net/GageList/api"
	gagelistTokenURL   = "https://gagelist.net/api/token"
)

type gagelistCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type gagelistEnvelope struct {
	success bool
	message any
	data    any
	raw     map[string]any
}

// gagelistExecutor implements the GageList account, manufacturer, gage, and
// calibration actions, the account identity query, and the GageList proxy.
type gagelistExecutor struct {
	client   *http.Client
	apiURL   string
	tokenURL string
}

func NewGagelistExecutor() *gagelistExecutor {
	return &gagelistExecutor{client: http.DefaultClient, apiURL: gagelistAPIBaseURL, tokenURL: gagelistTokenURL}
}

func (e *gagelistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readGagelistCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	operation, method, path, query, body, err := gagelistActionRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	token, err := e.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, token, method, path, query, body, operation, false)
	if err != nil {
		return nil, err
	}

	return gagelistNormalize(req.ActionID, payload)
}

// QueryIdentity exchanges the client credential and reads the account status,
// reporting the client id as the account identity.
func (e *gagelistExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readGagelistCredential(credential)
	if err != nil {
		return "", err
	}
	token, err := e.accessToken(ctx, parsed, true)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, token, http.MethodGet, "/Account/Status", nil, nil, "get account status", true)
	if err != nil {
		return "", err
	}
	if _, err := gagelistAccountStatus(payload); err != nil {
		return "", err
	}

	return "gagelist:" + parsed.ClientID, nil
}

func readGagelistCredential(credentials string) (gagelistCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return gagelistCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The GageList Connection credential is required.")
	}
	var credential gagelistCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return gagelistCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The GageList Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	if credential.ClientID == "" {
		return gagelistCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientId is required")
	}
	if credential.ClientSecret == "" {
		return gagelistCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientSecret is required")
	}

	return credential, nil
}

func (e *gagelistExecutor) accessToken(ctx context.Context, credential gagelistCredential, validate bool) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.tokenURL,
		Form: url.Values{
			"grant_type":    {"password"},
			"client_id":     {credential.ClientID},
			"client_secret": {credential.ClientSecret},
		},
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return "", err
	}
	payload, parseErr := gagelistPayload(raw, status, "access token")
	if status < 200 || status >= 300 {
		return "", gagelistHTTPError(status, payload, validate, "access token exchange")
	}
	if parseErr != nil {
		return "", parseErr
	}
	record, _ := payload.(map[string]any)
	token, _ := record["access_token"].(string)
	token = strings.TrimSpace(token)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "GageList access token is missing")
	}

	return token, nil
}

func (e *gagelistExecutor) request(ctx context.Context, token, method, path string, query url.Values, body map[string]any, operation string, validate bool) (any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"authorization": "Bearer " + token}
	var payloadBody any
	if body != nil {
		headers["content-type"] = "application/json; charset=utf-8"
		payloadBody = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    payloadBody,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := gagelistPayload(raw, status, operation)
	if status < 200 || status >= 300 {
		return nil, gagelistHTTPError(status, payload, validate, operation)
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

// gagelistPayload keeps non-JSON error bodies as text and rejects malformed
// JSON on success.
func gagelistPayload(raw []byte, status int, operation string) (any, error) {
	text := string(raw)
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "GageList %s returned malformed JSON", operation)
		}
		return text, nil
	}

	return payload, nil
}

func gagelistHTTPError(status int, payload any, validate bool, operation string) error {
	message := gagelistErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("GageList %s failed with HTTP %d", operation, status)
	}
	if validate && (status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func gagelistErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error_description", "error", "message"} {
		if value, ok := record[key].(string); ok {
			return value
		}
	}

	return ""
}

func gagelistActionRequest(actionID string, input map[string]any) (string, string, string, url.Values, map[string]any, error) {
	switch actionID {
	case "gagelist.get_account_status":
		return "get account status", http.MethodGet, "/Account/Status", nil, nil, nil
	case "gagelist.get_account_settings":
		return "get account settings", http.MethodGet, "/Account/Settings", nil, nil, nil
	case "gagelist.list_manufacturers":
		return "list manufacturers", http.MethodPost, "/Manufacturer/List", nil, nil, nil
	case "gagelist.create_manufacturer":
		body, err := gagelistManufacturerBody(input)
		if err != nil {
			return "", "", "", nil, nil, err
		}
		body["Id"] = 0

		return "create manufacturer", http.MethodPost, "/Manufacturer/Create", nil, body, nil
	case "gagelist.update_manufacturer":
		id, err := gagelistPositiveInteger(input["id"], "id")
		if err != nil {
			return "", "", "", nil, nil, err
		}
		body, err := gagelistManufacturerBody(input)
		if err != nil {
			return "", "", "", nil, nil, err
		}
		body["Id"] = id

		return "update manufacturer", http.MethodPost, "/Manufacturer/Update", nil, body, nil
	case "gagelist.delete_manufacturer":
		id, err := gagelistPositiveInteger(input["id"], "id")
		if err != nil {
			return "", "", "", nil, nil, err
		}

		return "delete manufacturer", http.MethodPost, "/Manufacturer/Delete/" + url.PathEscape(strconv.Itoa(id)), nil, nil, nil
	case "gagelist.list_gage_records":
		return "list gage records", http.MethodPost, "/Gage/List", gagelistListQuery(input), nil, nil
	case "gagelist.get_gage_record":
		id, err := gagelistPositiveInteger(input["id"], "id")
		if err != nil {
			return "", "", "", nil, nil, err
		}

		return "get gage record", http.MethodGet, "/Gage/Detail/" + url.PathEscape(strconv.Itoa(id)), nil, nil, nil
	case "gagelist.list_calibration_records":
		return "list calibration records", http.MethodPost, "/Calibration/List", gagelistListQuery(input), nil, nil
	case "gagelist.get_calibration_record":
		id, err := gagelistPositiveInteger(input["id"], "id")
		if err != nil {
			return "", "", "", nil, nil, err
		}

		return "get calibration record", http.MethodGet, "/Calibration/Detail/" + url.PathEscape(strconv.Itoa(id)), nil, nil, nil
	default:
		return "", "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func gagelistManufacturerBody(input map[string]any) (map[string]any, error) {
	name, err := gagelistRequiredString(input["name"], "name")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"Name": name}
	for _, field := range []struct{ input, body string }{
		{"address", "Address"},
		{"phone", "Phone"},
		{"fax", "Fax"},
		{"website", "Website"},
	} {
		if value := gagelistOptionalString(input[field.input]); value != "" {
			body[field.body] = value
		}
	}

	return body, nil
}

func gagelistListQuery(input map[string]any) url.Values {
	return url.Values{
		"start":         {strconv.Itoa(gagelistIntegerOr(input["start"], 0))},
		"record_number": {strconv.Itoa(gagelistIntegerOr(input["recordNumber"], 25))},
	}
}

func gagelistIntegerOr(value any, fallback int) int {
	if number, ok := gagelistInteger(value); ok {
		return number
	}

	return fallback
}

func gagelistInteger(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return int(number), true
		}
	case int:
		return number, true
	}

	return 0, false
}

func gagelistPositiveInteger(value any, field string) (int, error) {
	if number, ok := gagelistInteger(value); ok && number > 0 {
		return number, nil
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer", field)
}

func gagelistRequiredString(value any, field string) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return text, nil
}

func gagelistOptionalString(value any) string {
	text, _ := value.(string)

	return strings.TrimSpace(text)
}

func gagelistNormalize(actionID string, payload any) (any, error) {
	switch actionID {
	case "gagelist.get_account_status":
		return gagelistAccountStatus(payload)
	case "gagelist.get_account_settings":
		envelope, err := gagelistReadEnvelope(payload, "account settings")
		if err != nil {
			return nil, err
		}
		settings, err := gagelistRequiredObject(envelope.data, "GageList account settings response is missing data")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"success":  envelope.success,
			"message":  envelope.message,
			"settings": settings,
			"raw":      envelope.raw,
		}, nil
	case "gagelist.list_manufacturers":
		return gagelistListResult(payload, "manufacturer list", "manufacturers", gagelistManufacturer)
	case "gagelist.create_manufacturer", "gagelist.update_manufacturer", "gagelist.delete_manufacturer":
		operation := strings.ReplaceAll(strings.TrimPrefix(actionID, "gagelist."), "_", " ")
		envelope, err := gagelistReadEnvelope(payload, operation)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"id":      gagelistNullableInteger(envelope.data),
			"success": envelope.success,
			"message": envelope.message,
			"raw":     envelope.raw,
		}, nil
	case "gagelist.list_gage_records":
		return gagelistListResult(payload, "gage record list", "gageRecords", gagelistGageRecord)
	case "gagelist.get_gage_record":
		envelope, err := gagelistReadEnvelope(payload, "gage record detail")
		if err != nil {
			return nil, err
		}
		record, err := gagelistRequiredObject(envelope.data, "GageList gage record response is missing data")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"gageRecord": gagelistGageRecord(record),
			"success":    envelope.success,
			"message":    envelope.message,
			"raw":        envelope.raw,
		}, nil
	case "gagelist.list_calibration_records":
		return gagelistListResult(payload, "calibration record list", "calibrationRecords", gagelistCalibrationRecord)
	case "gagelist.get_calibration_record":
		envelope, err := gagelistReadEnvelope(payload, "calibration record detail")
		if err != nil {
			return nil, err
		}
		record, err := gagelistRequiredObject(envelope.data, "GageList calibration record response is missing data")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"calibrationRecord": gagelistCalibrationRecord(record),
			"success":           envelope.success,
			"message":           envelope.message,
			"raw":               envelope.raw,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
}

func gagelistAccountStatus(payload any) (map[string]any, error) {
	envelope, err := gagelistReadEnvelope(payload, "account status")
	if err != nil {
		return nil, err
	}
	accountStatus, err := gagelistRequiredObject(envelope.data, "GageList account status response is missing data")
	if err != nil {
		return nil, err
	}
	requestedSite, _ := accountStatus["RequestedSite"].(map[string]any)
	enterpriseInfo, _ := accountStatus["EnterpriseInfo"].(map[string]any)
	roles := []any{}
	if values, ok := accountStatus["Roles"].([]any); ok {
		for _, role := range values {
			roles = append(roles, gagelistJSString(role))
		}
	}

	return map[string]any{
		"success":        envelope.success,
		"message":        envelope.message,
		"siteName":       gagelistNullableString(requestedSite["Name"]),
		"enterpriseName": gagelistNullableString(enterpriseInfo["Name"]),
		"roles":          roles,
		"accountStatus":  accountStatus,
		"raw":            envelope.raw,
	}, nil
}

func gagelistListResult(payload any, operation, key string, normalize func(map[string]any) map[string]any) (any, error) {
	envelope, err := gagelistReadEnvelope(payload, operation)
	if err != nil {
		return nil, err
	}
	items, ok := envelope.data.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GageList %s response is missing data", operation)
	}
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "GageList %s response contains an invalid item", operation)
		}
		normalized = append(normalized, normalize(record))
	}

	return map[string]any{
		"total":   gagelistNullableInteger(envelope.raw["total"]),
		"count":   gagelistNullableInteger(envelope.raw["count"]),
		key:       normalized,
		"success": envelope.success,
		"message": envelope.message,
		"raw":     envelope.raw,
	}, nil
}

func gagelistReadEnvelope(payload any, operation string) (gagelistEnvelope, error) {
	raw, ok := payload.(map[string]any)
	if !ok {
		return gagelistEnvelope{}, contract.Errorf(contract.ErrProviderRequest, "GageList %s returned an invalid response", operation)
	}
	success, _ := raw["success"].(bool)
	if !success {
		message := fmt.Sprintf("GageList %s was not successful", operation)
		if text, ok := raw["message"].(string); ok {
			message = text
		}

		return gagelistEnvelope{}, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	message := any(nil)
	if text, ok := raw["message"].(string); ok {
		message = text
	}

	return gagelistEnvelope{success: true, message: message, data: raw["data"], raw: raw}, nil
}

func gagelistRequiredObject(value any, message string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record, nil
}

func gagelistManufacturer(input map[string]any) map[string]any {
	return map[string]any{
		"id":          gagelistNullableInteger(input["Id"]),
		"name":        gagelistNullableString(input["Name"]),
		"address":     gagelistNullableString(input["Address"]),
		"phone":       gagelistNullableString(input["Phone"]),
		"fax":         gagelistNullableString(input["Fax"]),
		"website":     gagelistNullableString(input["Website"]),
		"isDeleted":   gagelistNullableBool(input["IsDeleted"]),
		"updatedDate": gagelistNullableString(input["UpdatedDate"]),
		"raw":         input,
	}
}

func gagelistGageRecord(input map[string]any) map[string]any {
	return map[string]any{
		"id":                 gagelistNullableInteger(input["Id"]),
		"serialNumber":       gagelistNullableString(input["SerialNumber"]),
		"controlNumber":      gagelistNullableString(input["ControlNumber"]),
		"status":             gagelistNullableString(input["Status"]),
		"manufacturer":       gagelistNullableString(input["Manufacturer"]),
		"model":              gagelistNullableString(input["Model"]),
		"calibrationDueDate": gagelistNullableString(input["CalibrationDueDate"]),
		"raw":                input,
	}
}

func gagelistCalibrationRecord(input map[string]any) map[string]any {
	return map[string]any{
		"id":                 gagelistNullableInteger(input["Id"]),
		"recordNumber":       gagelistNullableString(input["RecordNumber"]),
		"equipmentRefId":     gagelistNullableInteger(input["EquipmentRefId"]),
		"serialNumber":       gagelistNullableString(input["SerialNumber"]),
		"controlNumber":      gagelistNullableString(input["ControlNumber"]),
		"calibrationDate":    gagelistNullableString(input["CalibrationDate"]),
		"nextCalibrationDue": gagelistNullableString(input["NextCalibrationDue"]),
		"raw":                input,
	}
}

func gagelistNullableInteger(value any) any {
	if number, ok := gagelistInteger(value); ok {
		return int64(number)
	}

	return nil
}

func gagelistNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func gagelistNullableBool(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

// gagelistJSString mirrors JavaScript String(value) for the scalar values a
// GageList role list can contain.
func gagelistJSString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	case nil:
		return "null"
	case []any:
		parts := make([]string, len(typed))
		for i, item := range typed {
			parts[i] = gagelistJSString(item)
		}

		return strings.Join(parts, ",")
	default:
		return "[object Object]"
	}
}

type gagelistProxy struct {
	executor *gagelistExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewGagelistProxy() *gagelistProxy {
	return &gagelistProxy{
		executor: &gagelistExecutor{client: http.DefaultClient, apiURL: gagelistAPIBaseURL, tokenURL: gagelistTokenURL},
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *gagelistProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readGagelistCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The GageList Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
