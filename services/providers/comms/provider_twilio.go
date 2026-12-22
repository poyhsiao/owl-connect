package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const twilioAPIBaseURL = "https://api.twilio.com/2010-04-01"

type twilioCredential struct {
	AccountSID string `json:"accountSid"`
	AuthToken  string `json:"authToken"`
}

// twilioExecutor implements the Twilio account, usage, message, and call
// actions, the account identity query, and the Twilio proxy.
type twilioExecutor struct {
	client *http.Client
	apiURL string
}

func NewTwilioExecutor() *twilioExecutor {
	return &twilioExecutor{client: http.DefaultClient, apiURL: twilioAPIBaseURL}
}

func (e *twilioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readTwilioCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	accountPath := "/Accounts/" + url.PathEscape(credential.AccountSID)

	switch req.ActionID {
	case "twilio.get_account":
		payload, err := e.request(ctx, credential, http.MethodGet, accountPath+".json", nil, nil, false)
		if err != nil {
			return nil, err
		}
		return twilioAccount(payload), nil
	case "twilio.list_usage_records":
		query := url.Values{}
		for field, name := range map[string]string{"category": "Category", "startDate": "StartDate", "endDate": "EndDate"} {
			if value, ok := twilioOptionalString(req.Input, field); ok {
				query.Set(name, value)
			}
		}
		if pageSize, ok, err := twilioOptionalPositiveInteger(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("PageSize", strconv.Itoa(pageSize))
		}
		payload, err := e.request(ctx, credential, http.MethodGet, accountPath+"/Usage/Records.json", query, nil, false)
		if err != nil {
			return nil, err
		}
		usage := make([]any, 0)
		for _, record := range twilioRecordArray(payload["usage_records"]) {
			usage = append(usage, twilioUsageRecord(record))
		}
		return map[string]any{
			"usageRecords": usage,
			"page":         twilioNullableInteger(payload["page"]),
			"pageSize":     twilioNullableInteger(payload["page_size"]),
			"nextPageUri":  twilioNullableString(payload["next_page_uri"]),
		}, nil
	case "twilio.list_messages":
		query := url.Values{}
		for field, name := range map[string]string{"to": "To", "from": "From", "pageToken": "PageToken"} {
			if value, ok := twilioOptionalString(req.Input, field); ok {
				query.Set(name, value)
			}
		}
		if pageSize, ok, err := twilioOptionalPositiveInteger(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("PageSize", strconv.Itoa(pageSize))
		}
		payload, err := e.request(ctx, credential, http.MethodGet, accountPath+"/Messages.json", query, nil, false)
		if err != nil {
			return nil, err
		}
		messages := make([]any, 0)
		for _, record := range twilioRecordArray(payload["messages"]) {
			messages = append(messages, twilioMessage(record))
		}
		return map[string]any{"messages": messages, "nextPageUri": twilioNullableString(payload["next_page_uri"])}, nil
	case "twilio.get_message":
		messageSID, err := providers.ProviderInputString(req.Input, "messageSid")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodGet, accountPath+"/Messages/"+url.PathEscape(messageSID)+".json", nil, nil, false)
		if err != nil {
			return nil, err
		}
		return twilioMessage(payload), nil
	case "twilio.send_message":
		form := url.Values{}
		for field, name := range map[string]string{"to": "To", "from": "From", "body": "Body"} {
			value, err := providers.ProviderInputString(req.Input, field)
			if err != nil {
				return nil, err
			}
			form.Set(name, value)
		}
		payload, err := e.request(ctx, credential, http.MethodPost, accountPath+"/Messages.json", nil, form, false)
		if err != nil {
			return nil, err
		}
		return twilioMessage(payload), nil
	case "twilio.list_calls":
		query := url.Values{}
		for field, name := range map[string]string{
			"to": "To", "from": "From", "status": "Status", "startTime": "StartTime>",
			"endTime": "StartTime<", "parentCallSid": "ParentCallSid", "pageToken": "PageToken",
		} {
			if value, ok := twilioOptionalString(req.Input, field); ok {
				query.Set(name, value)
			}
		}
		if pageSize, ok, err := twilioOptionalPositiveInteger(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("PageSize", strconv.Itoa(pageSize))
		}
		payload, err := e.request(ctx, credential, http.MethodGet, accountPath+"/Calls.json", query, nil, false)
		if err != nil {
			return nil, err
		}
		calls := make([]any, 0)
		for _, record := range twilioRecordArray(payload["calls"]) {
			calls = append(calls, twilioCall(record))
		}
		return map[string]any{
			"calls":           calls,
			"page":            twilioNullableInteger(payload["page"]),
			"pageSize":        twilioNullableInteger(payload["page_size"]),
			"nextPageUri":     twilioNullableString(payload["next_page_uri"]),
			"previousPageUri": twilioNullableString(payload["previous_page_uri"]),
		}, nil
	case "twilio.get_call":
		callSID, err := providers.ProviderInputString(req.Input, "callSid")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodGet, accountPath+"/Calls/"+url.PathEscape(callSID)+".json", nil, nil, false)
		if err != nil {
			return nil, err
		}
		return twilioCall(payload), nil
	case "twilio.create_call":
		form := url.Values{}
		for field, name := range map[string]string{"to": "To", "from": "From"} {
			value, err := providers.ProviderInputString(req.Input, field)
			if err != nil {
				return nil, err
			}
			form.Set(name, value)
		}
		callURL, hasURL := twilioOptionalString(req.Input, "url")
		twiml, hasTwiml := twilioOptionalString(req.Input, "twiml")
		if hasURL == hasTwiml {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of url or twiml is required")
		}
		if hasURL {
			form.Set("Url", callURL)
		} else {
			form.Set("Twiml", twiml)
		}
		for field, name := range map[string]string{
			"method": "Method", "fallbackUrl": "FallbackUrl", "fallbackMethod": "FallbackMethod",
			"statusCallback": "StatusCallback", "statusCallbackMethod": "StatusCallbackMethod",
		} {
			if value, ok := twilioOptionalString(req.Input, field); ok {
				form.Set(name, value)
			}
		}
		if events, ok := req.Input["statusCallbackEvent"].([]any); ok {
			for _, event := range events {
				if text, ok := event.(string); ok {
					form.Add("StatusCallbackEvent", text)
				}
			}
		}
		payload, err := e.request(ctx, credential, http.MethodPost, accountPath+"/Calls.json", nil, form, false)
		if err != nil {
			return nil, err
		}
		return twilioCall(payload), nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the account resource to prove the SID/token pair works.
func (e *twilioExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readTwilioCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, parsed, http.MethodGet, "/Accounts/"+url.PathEscape(parsed.AccountSID)+".json", nil, nil, true)
	if err != nil {
		return "", err
	}
	if sid, ok := payload["sid"].(string); ok && sid != "" {
		return sid, nil
	}

	return parsed.AccountSID, nil
}

func readTwilioCredential(credentials string) (twilioCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return twilioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Twilio Connection credential is required.")
	}
	var credential twilioCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return twilioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Twilio Connection credential must be a JSON object.")
	}
	credential.AccountSID = strings.TrimSpace(credential.AccountSID)
	credential.AuthToken = strings.TrimSpace(credential.AuthToken)
	if credential.AccountSID == "" || credential.AuthToken == "" {
		return twilioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Twilio Connection credential needs accountSid and authToken.")
	}

	return credential, nil
}

func twilioAuthorization(credential twilioCredential) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.AccountSID+":"+credential.AuthToken))
}

func (e *twilioExecutor) request(ctx context.Context, credential twilioCredential, method, path string, query, form url.Values, validate bool) (map[string]any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Form:    form,
		Headers: map[string]string{"accept": "application/json", "authorization": twilioAuthorization(credential)},
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := twilioErrorMessage(record, status)
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		if validate && status == http.StatusUnauthorized {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil || record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Twilio returned invalid JSON.")
	}

	return record, nil
}

func twilioErrorMessage(record map[string]any, status int) string {
	message, _ := record["message"].(string)
	if message == "" {
		message, _ = record["detail"].(string)
	}
	if message == "" {
		message = "Twilio request failed with " + strconv.Itoa(status)
	}
	if code, ok := record["code"].(string); ok && code != "" {
		return message + " (" + code + ")"
	}
	if code, ok := record["code"].(float64); ok {
		return message + " (" + strconv.FormatFloat(code, 'f', -1, 64) + ")"
	}

	return message
}

func twilioOptionalString(input map[string]any, field string) (string, bool) {
	value, ok := input[field]
	if !ok || value == nil {
		return "", false
	}
	text, ok := value.(string)

	return text, ok
}

func twilioOptionalPositiveInteger(input map[string]any, field string) (int, bool, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil || !ok {
		return 0, false, err
	}
	if value < 1 {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return value, true, nil
}

func twilioRecordArray(value any) []map[string]any {
	array, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(array))
	for _, item := range array {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func twilioNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func twilioNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int64(number)
	}

	return nil
}

func twilioAccount(payload map[string]any) map[string]any {
	sid, _ := payload["sid"].(string)

	return map[string]any{
		"accountSid":   sid,
		"friendlyName": twilioNullableString(payload["friendly_name"]),
		"status":       twilioNullableString(payload["status"]),
		"type":         twilioNullableString(payload["type"]),
	}
}

func twilioUsageRecord(payload map[string]any) map[string]any {
	out := map[string]any{}
	for field, name := range map[string]string{
		"accountSid": "account_sid", "category": "category", "count": "count", "countUnit": "count_unit",
		"usage": "usage", "usageUnit": "usage_unit", "price": "price", "priceUnit": "price_unit",
		"startDate": "start_date", "endDate": "end_date",
	} {
		out[field] = twilioNullableString(payload[name])
	}

	return out
}

func twilioMessage(payload map[string]any) map[string]any {
	sid, _ := payload["sid"].(string)

	return map[string]any{
		"messageSid": sid,
		"accountSid": twilioNullableString(payload["account_sid"]),
		"status":     twilioNullableString(payload["status"]),
		"to":         twilioNullableString(payload["to"]),
		"from":       twilioNullableString(payload["from"]),
		"body":       twilioNullableString(payload["body"]),
	}
}

func twilioCall(payload map[string]any) map[string]any {
	sid, _ := payload["sid"].(string)
	out := map[string]any{"callSid": sid}
	for field, name := range map[string]string{
		"accountSid": "account_sid", "status": "status", "direction": "direction", "to": "to",
		"from": "from", "duration": "duration", "price": "price", "priceUnit": "price_unit",
		"startTime": "start_time", "endTime": "end_time", "dateCreated": "date_created",
		"dateUpdated": "date_updated", "phoneNumberSid": "phone_number_sid",
		"parentCallSid": "parent_call_sid", "queueTime": "queue_time", "uri": "uri",
	} {
		out[field] = twilioNullableString(payload[name])
	}

	return out
}

// twilioProxy forwards caller requests to the Twilio API with Basic auth,
// reusing the bounded generic proxy.
type twilioProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewTwilioProxy() *twilioProxy {
	return &twilioProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + apiKey
		},
	}}
}

func (p *twilioProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readTwilioCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": twilioAPIBaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.AccountSID + ":" + credential.AuthToken)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Twilio Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
