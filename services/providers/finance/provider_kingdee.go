package finance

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

const kingdeeLoginEndpoint = "Kingdee.BOS.WebApi.ServicesStub.AuthService.LoginByAppSecret.common.kdsvc"

var kingdeeMethods = map[string]string{
	"kingdee.query_records":      "ExecuteBillQuery",
	"kingdee.get_record":         "View",
	"kingdee.query_report":       "GetSysReportData",
	"kingdee.save_record":        "Save",
	"kingdee.batch_save_records": "BatchSave",
	"kingdee.draft_record":       "Draft",
	"kingdee.submit_records":     "Submit",
	"kingdee.audit_records":      "Audit",
	"kingdee.unaudit_records":    "UnAudit",
	"kingdee.delete_records":     "Delete",
	"kingdee.push_records":       "Push",
	"kingdee.allocate_records":   "Allocate",
}

type kingdeeCredential struct {
	BaseURL           string `json:"baseUrl"`
	DataCenterID      string `json:"dataCenterId"`
	Username          string `json:"username"`
	ApplicationID     string `json:"applicationId"`
	ApplicationSecret string `json:"applicationSecret"`
	LocaleID          string `json:"localeId"`
}

type kingdeeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKingdeeExecutor() *kingdeeExecutor {
	return &kingdeeExecutor{client: http.DefaultClient}
}

func (e *kingdeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, ok := kingdeeMethods[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential kingdeeCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The kingdee Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The kingdee Connection credential must be a JSON object.")
	}
	credential.BaseURL = strings.TrimSpace(credential.BaseURL)
	credential.DataCenterID = strings.TrimSpace(credential.DataCenterID)
	credential.Username = strings.TrimSpace(credential.Username)
	credential.ApplicationID = strings.TrimSpace(credential.ApplicationID)
	credential.ApplicationSecret = strings.TrimSpace(credential.ApplicationSecret)
	credential.LocaleID = strings.TrimSpace(credential.LocaleID)
	if credential.DataCenterID == "" || credential.Username == "" || credential.ApplicationID == "" || credential.ApplicationSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "kingdee needs dataCenterId, username, applicationId and applicationSecret.")
	}
	localeID := 2052
	if credential.LocaleID != "" {
		parsed, err := strconv.Atoi(credential.LocaleID)
		if err != nil || parsed <= 0 {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "localeId must be a positive integer.")
		}
		localeID = parsed
	}
	parsed, err := url.Parse(credential.BaseURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" ||
		parsed.Hostname() == "open.kingdee.com" || parsed.Hostname() == "openapi.open.kingdee.com" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an HTTPS enterprise instance URL without credentials, query or fragment.")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must resolve to a public address.")
		}
	}
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	baseURL := parsed.String()
	if e.baseURL != "" {
		baseURL = e.baseURL
	}
	input := req.Input
	formID, err := providers.ProviderInputString(input, "formId")
	if err != nil {
		return nil, err
	}
	data, ok := input["data"].(map[string]any)
	if !ok || len(data) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
	}
	var body map[string]any
	if req.ActionID == "kingdee.query_records" {
		queryData := make(map[string]any, len(data)+1)
		for k, v := range data {
			queryData[k] = v
		}
		queryData["FormId"] = formID
		encoded, err := json.Marshal(queryData)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data is not JSON serializable.")
		}
		if _, err := providers.ProviderInputString(data, "FieldKeys"); err != nil {
			return nil, err
		}
		body = map[string]any{"data": string(encoded)}
	} else {
		if req.ActionID == "kingdee.get_record" && data["Id"] == nil && data["Number"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data.Id or data.Number is required.")
		}
		if req.ActionID == "kingdee.submit_records" || req.ActionID == "kingdee.audit_records" ||
			req.ActionID == "kingdee.unaudit_records" || req.ActionID == "kingdee.delete_records" || req.ActionID == "kingdee.push_records" {
			if data["Ids"] == nil && data["Numbers"] == nil && !(req.ActionID == "kingdee.push_records" && data["EntryIds"] != nil) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Record IDs, numbers, or push entry IDs are required.")
			}
		}
		if req.ActionID == "kingdee.push_records" {
			if data["IsEnableDefaultRule"] == true {
				if _, err := providers.ProviderInputString(data, "TargetFormId"); err != nil {
					return nil, err
				}
			} else if _, err := providers.ProviderInputString(data, "RuleId"); err != nil {
				return nil, err
			}
		}
		encoded, err := json.Marshal(data)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data is not JSON serializable.")
		}
		body = map[string]any{"formid": formID, "data": string(encoded)}
	}

	secrets := []string{credential.ApplicationSecret, credential.Username}
	sessionID, err := e.login(ctx, baseURL, credential, localeID)
	if err != nil {
		return nil, err
	}
	secrets = append(secrets, sessionID)
	target := strings.TrimRight(baseURL, "/") + "/Kingdee.BOS.WebApi.ServicesStub.DynamicFormService." + method + ".common.kdsvc"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Headers: map[string]string{"content-type": "application/json", "kdservice-sessionid": sessionID},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 || strings.HasPrefix(string(raw), "response_error:") {
		return nil, providers.ProviderRedactAll(kingdeeError(raw, status), secrets...)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Kingdee returned invalid JSON."), secrets...)
	}
	if req.ActionID == "kingdee.query_records" {
		if failure := kingdeeFindQueryFailure(payload); failure != nil {
			return nil, providers.ProviderRedactAll(kingdeeBusinessError(failure), secrets...)
		}
		rows, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Kingdee query did not return rows.")
		}
		for _, row := range rows {
			if _, ok := row.([]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Kingdee query did not return rows.")
			}
		}
		fieldKeys := strings.Split(providers.ProviderStringValue(data["FieldKeys"]), ",")
		for i := range fieldKeys {
			fieldKeys[i] = strings.TrimSpace(fieldKeys[i])
		}
		return map[string]any{"rows": rows, "fieldKeys": fieldKeys}, nil
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kingdee business response is invalid.")
	}
	result, _ := envelope["Result"].(map[string]any)
	statusRecord := result
	if nested, ok := result["ResponseStatus"].(map[string]any); ok {
		statusRecord = nested
	}
	errors, _ := statusRecord["Errors"].([]any)
	successEntities, _ := statusRecord["SuccessEntitys"].([]any)
	isSuccess, _ := statusRecord["IsSuccess"].(bool)
	partialSuccess := len(successEntities) > 0 && (!isSuccess || len(errors) > 0)
	if (!isSuccess || len(errors) > 0) && !partialSuccess {
		return nil, providers.ProviderRedactAll(kingdeeBusinessError(statusRecord), secrets...)
	}
	if req.ActionID == "kingdee.get_record" {
		if !isSuccess || result["Result"] == nil {
			return nil, providers.ProviderRedactAll(kingdeeBusinessError(statusRecord), secrets...)
		}
		return map[string]any{"record": result["Result"], "result": result}, nil
	}
	if req.ActionID == "kingdee.query_report" {
		if !isSuccess {
			return nil, providers.ProviderRedactAll(kingdeeBusinessError(statusRecord), secrets...)
		}
		return map[string]any{"result": result}, nil
	}
	if !isSuccess && !partialSuccess {
		return nil, providers.ProviderRedactAll(kingdeeBusinessError(statusRecord), secrets...)
	}

	return map[string]any{
		"success": isSuccess && len(errors) == 0, "partialSuccess": partialSuccess,
		"errors": errors, "successfulEntities": successEntities, "result": result,
	}, nil
}

func (e *kingdeeExecutor) login(ctx context.Context, baseURL string, credential kingdeeCredential, localeID int) (string, error) {
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodPost,
		URL:            strings.TrimRight(baseURL, "/") + "/" + kingdeeLoginEndpoint,
		Headers:        map[string]string{"content-type": "application/json", "accept": "application/json"},
		ResponseHeader: &responseHeader,
		Body: map[string]any{"parameters": []any{
			credential.DataCenterID, credential.Username, credential.ApplicationID,
			credential.ApplicationSecret, localeID,
		}},
	})
	if err != nil {
		return "", providers.ProviderRedactAll(err, credential.ApplicationSecret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 || strings.HasPrefix(string(raw), "response_error:") {
		return "", providers.ProviderRedactAll(kingdeeError(raw, status), credential.ApplicationSecret)
	}
	if parseErr != nil {
		return "", providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Kingdee returned invalid JSON."), credential.ApplicationSecret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Kingdee login response is invalid.")
	}
	succeeded := false
	if value, ok := record["IsSuccessByAPI"].(bool); ok {
		succeeded = value
	} else if value, ok := providers.ProviderInteger(record["LoginResultType"]); ok {
		succeeded = value == 1
	}
	if !succeeded {
		return "", providers.ProviderRedactAll(kingdeeBusinessError(record), credential.ApplicationSecret)
	}
	sessionID := providers.ProviderOptionalString(record, "KDSVCSessionId")
	if sessionID == "" {
		sessionID = responseHeader.Get("kdservice-sessionid")
	}
	if sessionID == "" {
		for _, cookie := range responseHeader.Values("Set-Cookie") {
			pair, _, _ := strings.Cut(cookie, ";")
			key, value, found := strings.Cut(pair, "=")
			if found && key == "kdservice-sessionid" {
				sessionID = value
				break
			}
		}
	}
	if sessionID == "" || strings.ContainsAny(sessionID, "\r\n") {
		return "", providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Kingdee login returned no usable session ID."), credential.ApplicationSecret)
	}

	return sessionID, nil
}

func kingdeeError(raw []byte, status int) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: "Kingdee rate limit exceeded."}
	}
	var record map[string]any
	if json.Unmarshal(raw, &record) == nil {
		return kingdeeBusinessError(record)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "Kingdee credential was rejected.")
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "Kingdee request failed with HTTP %d.", status)
	}

	return providers.ProviderStatusError(status, "Kingdee request failed")
}

func kingdeeBusinessError(payload any) error {
	message := kingdeeBusinessMessage(payload)
	if message == "" {
		message = "Kingdee business operation failed"
	}
	if strings.Contains(strings.ToLower(message), "login") || strings.Contains(strings.ToLower(message), "session") {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func kingdeeBusinessMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return value
	case []any:
		parts := []string{}
		for _, item := range value {
			if text := kingdeeBusinessMessage(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		direct := providers.ProviderOptionalString(value, "Message")
		if direct == "" {
			direct = providers.ProviderOptionalString(value, "message")
		}
		errors := kingdeeBusinessMessage(value["Errors"])
		message := direct
		if message == "" && errors != "" {
			message = errors
		}
		if message == "" {
			message = kingdeeBusinessMessage(value["ResponseStatus"])
		}
		if message == "" {
			message = kingdeeBusinessMessage(value["Result"])
		}
		code := providers.ProviderStringOrEmpty(value["ErrorCode"])
		if code == "" {
			code = providers.ProviderStringValue(value["MessageCode"])
		}
		if code != "" {
			if message == "" {
				message = "Kingdee business operation failed"
			}
			return code + ": " + message
		}
		return message
	}

	return ""
}

func kingdeeFindQueryFailure(payload any) map[string]any {
	switch value := payload.(type) {
	case []any:
		for _, item := range value {
			if failure := kingdeeFindQueryFailure(item); failure != nil {
				return failure
			}
		}
	case map[string]any:
		if isFailure, ok := value["IsSuccess"].(bool); ok && !isFailure {
			return value
		}
		if failure := kingdeeFindQueryFailure(value["Result"]); failure != nil {
			return failure
		}
		return kingdeeFindQueryFailure(value["ResponseStatus"])
	}

	return nil
}
