package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	vonageAPIBaseURL        = "https://rest.nexmo.com"
	vonageReportsAPIBaseURL = "https://api.nexmo.com"
)

var vonageInvalidInputSMSStatuses = map[string]bool{
	"2": true, "3": true, "6": true, "7": true, "12": true, "15": true,
	"17": true, "22": true, "23": true, "29": true, "33": true,
}

type vonageCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
}

// vonageExecutor implements the Vonage balance, SMS, and SMS report actions,
// the balance identity query, and the Vonage proxy.
type vonageExecutor struct {
	client         *http.Client
	baseURL        string
	reportsBaseURL string
}

func NewVonageExecutor() *vonageExecutor {
	return &vonageExecutor{
		client:         http.DefaultClient,
		baseURL:        vonageAPIBaseURL,
		reportsBaseURL: vonageReportsAPIBaseURL,
	}
}

func (e *vonageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readVonageCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "vonage.get_balance":
		payload, err := e.request(ctx, credential, e.baseURL, "/account/get-balance", http.MethodGet, nil, nil, false)
		if err != nil {
			return nil, err
		}
		return vonageBalance(payload)
	case "vonage.send_sms":
		form, err := vonageSMSForm(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, e.baseURL, "/sms/json", http.MethodPost, form, nil, false)
		if err != nil {
			return nil, err
		}
		return vonageSMS(payload)
	case "vonage.list_sms_records":
		direction, err := providers.ProviderInputString(req.Input, "direction")
		if err != nil {
			return nil, err
		}
		if err := vonageValidateShowConcatenated(direction, req.Input["showConcatenated"]); err != nil {
			return nil, err
		}
		query := url.Values{
			"product":    {"SMS"},
			"account_id": {credential.APIKey},
			"direction":  {direction},
		}
		vonageSetOptionalStrings(query, req.Input, map[string]string{
			"dateStart": "date_start", "dateEnd": "date_end", "cursor": "cursor", "iv": "iv",
			"status": "status", "from": "from", "to": "to", "country": "country",
			"network": "network", "accountRef": "account_ref",
		})
		vonageSetOptionalBools(query, req.Input, map[string]string{
			"includeMessage": "include_message", "showConcatenated": "show_concatenated",
		})
		payload, err := e.request(ctx, credential, e.reportsBaseURL, "/v2/reports/records", http.MethodGet, nil, query, false)
		if err != nil {
			return nil, err
		}
		return vonageSMSReport(payload)
	case "vonage.get_sms_record":
		messageID, err := providers.ProviderInputString(req.Input, "messageId")
		if err != nil {
			return nil, err
		}
		direction, err := providers.ProviderInputString(req.Input, "direction")
		if err != nil {
			return nil, err
		}
		if err := vonageValidateShowConcatenated(direction, req.Input["showConcatenated"]); err != nil {
			return nil, err
		}
		query := url.Values{
			"product":    {"SMS"},
			"account_id": {credential.APIKey},
			"direction":  {direction},
			"id":         {messageID},
		}
		vonageSetOptionalBools(query, req.Input, map[string]string{
			"includeMessage": "include_message", "showConcatenated": "show_concatenated",
		})
		payload, err := e.request(ctx, credential, e.reportsBaseURL, "/v2/reports/records", http.MethodGet, nil, query, false)
		if err != nil {
			return nil, err
		}
		return vonageSMSReport(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the account balance to prove the key/secret work.
func (e *vonageExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readVonageCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, parsed, e.baseURL, "/account/get-balance", http.MethodGet, nil, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := vonageBalance(payload); err != nil {
		return "", err
	}

	return "vonage:" + parsed.APIKey, nil
}

func readVonageCredential(credentials string) (vonageCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return vonageCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Vonage Connection credential is required.")
	}
	var credential vonageCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return vonageCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Vonage Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APIKey == "" || credential.APISecret == "" {
		return vonageCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Vonage Connection credential needs apiKey and apiSecret.")
	}

	return credential, nil
}

func (e *vonageExecutor) request(ctx context.Context, credential vonageCredential, baseURL, path, method string, form, query url.Values, validate bool) (any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Form:    form,
		Headers: map[string]string{"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.APIKey+":"+credential.APISecret))},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, vonageError(status, payload, validate)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage returned invalid JSON.")
	}

	return payload, nil
}

func vonageError(status int, payload any, validate bool) error {
	message := vonageErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Vonage request failed (%d).", status)
	}
	if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func vonageErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"detail", "title", "message", "error-text"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func vonageBalance(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage balance response must be an object.")
	}
	value, valueOK := record["value"].(float64)
	autoReload, reloadOK := record["autoReload"].(bool)
	if !valueOK || !reloadOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage returned an invalid balance response.")
	}

	return map[string]any{"value": value, "autoReload": autoReload}, nil
}

func vonageSMSForm(input map[string]any) (url.Values, error) {
	form := url.Values{}
	for _, field := range []string{"from", "to", "text"} {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return nil, err
		}
		form.Set(field, value)
	}
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "type")); value != "" {
		form.Set("type", value)
	}
	if ttl, ok, err := providers.ProviderOptionalInt(input, "ttl"); err != nil {
		return nil, err
	} else if ok {
		form.Set("ttl", strconv.Itoa(ttl))
	}
	for field, name := range map[string]string{"statusReportRequired": "status-report-req"} {
		if value, ok := input[field].(bool); ok {
			form.Set(name, strconv.FormatBool(value))
		}
	}
	for _, field := range []string{"callback", "clientRef"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			form.Set(map[string]string{"callback": "callback", "clientRef": "client-ref"}[field], value)
		}
	}

	return form, nil
}

func vonageSMS(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage SMS response must be an object.")
	}
	rawMessages, _ := record["messages"].([]any)
	if len(rawMessages) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage returned no SMS submission result.")
	}
	messages := make([]any, 0, len(rawMessages))
	for _, item := range rawMessages {
		message, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage SMS result must be an object.")
		}
		status, ok := message["status"].(string)
		if !ok || status == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage response is missing status.")
		}
		if status != "0" {
			errorText, _ := message["error-text"].(string)
			return nil, vonageSMSError(status, errorText)
		}
		to, _ := message["to"].(string)
		messageID, _ := message["message-id"].(string)
		if to == "" || messageID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage response is missing to or message-id.")
		}
		messages = append(messages, map[string]any{
			"to":               to,
			"messageId":        messageID,
			"status":           status,
			"remainingBalance": vonageNullable(message, "remaining-balance"),
			"messagePrice":     vonageNullable(message, "message-price"),
			"network":          vonageNullable(message, "network"),
			"clientRef":        vonageNullable(message, "client-ref"),
		})
	}
	count := len(messages)
	if declared, err := strconv.Atoi(strings.TrimSpace(providerString(record["message-count"]))); err == nil {
		count = declared
	}

	return map[string]any{"messageCount": count, "messages": messages}, nil
}

func vonageSMSError(status, message string) error {
	text := message
	if strings.TrimSpace(text) == "" {
		text = fmt.Sprintf("Vonage rejected the SMS with status %s.", status)
	}
	switch {
	case status == "1" || status == "9" || status == "10":
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: text}
	case status == "4" || status == "8" || status == "11" || status == "14" || status == "32":
		return providers.ProviderStatusError(http.StatusUnauthorized, text)
	case vonageInvalidInputSMSStatuses[status]:
		return contract.Errorf(contract.ErrInvalidInput, "%s", text)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", text)
	}
}

func vonageSMSReport(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage SMS report response must be an object.")
	}
	rawRecords, ok := record["records"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vonage SMS report response records must be an array.")
	}
	records := make([]any, 0, len(rawRecords))
	for _, item := range rawRecords {
		records = append(records, vonageSMSRecord(item))
	}

	return map[string]any{
		"records":       records,
		"requestId":     vonageNullable(record, "request_id"),
		"requestStatus": vonageNullable(record, "request_status"),
		"itemsCount":    vonageNullableInteger(record["items_count"]),
		"idsNotFound":   vonageNullable(record, "ids_not_found"),
		"nextCursor":    vonageNullable(record, "cursor"),
		"iv":            vonageNullable(record, "iv"),
	}, nil
}

func vonageSMSRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	out := make(map[string]any, len(vonageSMSRecordFields))
	for field, upstream := range vonageSMSRecordFields {
		out[field] = vonageNullable(record, upstream)
	}

	return out
}

var vonageSMSRecordFields = map[string]string{
	"recordId": "id", "messageId": "message_id", "accountId": "account_id",
	"direction": "direction", "from": "from", "to": "to", "status": "status",
	"dateReceived": "date_received", "dateFinalized": "date_finalized",
	"totalPrice": "total_price", "currency": "currency", "clientRef": "client_ref",
	"network": "network", "networkName": "network_name", "country": "country",
	"countryName": "country_name", "messageBody": "message_body",
	"errorCode": "error_code", "errorCodeDescription": "error_code_description",
	"concatenated": "concatenated",
}

func vonageValidateShowConcatenated(direction string, value any) error {
	if show, ok := value.(bool); ok && show && direction == "inbound" {
		return contract.Errorf(contract.ErrInvalidInput, "showConcatenated is only supported for outbound SMS records.")
	}

	return nil
}

func vonageSetOptionalStrings(query url.Values, input map[string]any, fields map[string]string) {
	for field, name := range fields {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			query.Set(name, value)
		}
	}
}

func vonageSetOptionalBools(query url.Values, input map[string]any, fields map[string]string) {
	for field, name := range fields {
		if value, ok := input[field].(bool); ok {
			query.Set(name, strconv.FormatBool(value))
		}
	}
}

func vonageNullable(record map[string]any, field string) any {
	if value, ok := record[field].(string); ok {
		return value
	}

	return nil
}

func vonageNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}

	return nil
}

func providerString(value any) string {
	text, _ := value.(string)

	return text
}

// vonageProxy forwards caller requests to the Vonage API with HTTP Basic
// authentication, reusing the bounded generic proxy.
type vonageProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewVonageProxy() *vonageProxy {
	return &vonageProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + apiKey
		},
	}}
}

func (p *vonageProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readVonageCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": vonageAPIBaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.APIKey + ":" + credential.APISecret)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Vonage Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
