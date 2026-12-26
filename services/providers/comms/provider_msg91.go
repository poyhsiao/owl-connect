package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const msg91APIBaseURL = "https://control.msg91.com"

var msg91ActionNames = map[string]bool{
	"msg91.resend_otp":    true,
	"msg91.send_flow_sms": true,
	"msg91.send_otp":      true,
	"msg91.verify_otp":    true,
}

type msg91Executor struct {
	client  *http.Client
	baseURL string
}

func NewMsg91Executor() *msg91Executor {
	return &msg91Executor{client: http.DefaultClient, baseURL: msg91APIBaseURL}
}

func (e *msg91Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !msg91ActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MSG91", providers.APIKeyHeader("authkey", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	headerAuth := false
	switch req.ActionID {
	case "msg91.send_flow_sms":
		var shortURLExpiry string
		if value, exists := req.Input["shortUrlExpirySeconds"]; exists && value != nil {
			if shortURL, ok := req.Input["shortUrl"].(bool); !ok || !shortURL {
				return nil, contract.Errorf(contract.ErrInvalidInput, "shortUrlExpirySeconds requires shortUrl to be true.")
			}
			n, ok, err := providers.ProviderOptionalInt(req.Input, "shortUrlExpirySeconds")
			if err != nil || !ok || n < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "shortUrlExpirySeconds must be a positive integer.")
			}
			shortURLExpiry = strconv.Itoa(n)
		}
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		recipients, ok := req.Input["recipients"].([]any)
		if !ok || len(recipients) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recipients must be a non-empty array.")
		}
		built := make([]any, 0, len(recipients))
		for i, item := range recipients {
			recipient, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients[%d] must be an object.", i)
			}
			mobile, err := providers.ProviderInputString(recipient, "mobile")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients[%d].mobile is required.", i)
			}
			entry := map[string]any{"mobiles": mobile}
			for k, v := range msg91Variables(recipient["variables"]) {
				entry[k] = v
			}
			built = append(built, entry)
		}
		body = map[string]any{"template_id": templateID, "recipients": built}
		if value, ok := req.Input["shortUrl"].(bool); ok {
			body["short_url"] = msg91Flag(value)
		}
		if value, ok := req.Input["realTimeResponse"].(bool); ok {
			body["realTimeResponse"] = msg91Flag(value)
		}
		if shortURLExpiry != "" {
			body["short_url_expiry"] = shortURLExpiry
		}
		method, path, headerAuth = http.MethodPost, "/api/v5/flow", true
	case "msg91.send_otp":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		mobile, err := providers.ProviderInputString(req.Input, "mobile")
		if err != nil {
			return nil, err
		}
		if err := msg91ValidateRange(req.Input, "otpLength", 4, 9); err != nil {
			return nil, err
		}
		if err := msg91ValidateRange(req.Input, "otpExpiryMinutes", 1, 10080); err != nil {
			return nil, err
		}
		query.Set("template_id", templateID)
		query.Set("mobile", mobile)
		for _, key := range []string{"otp", "userIp"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				target := key
				if key == "userIp" {
					target = "userip"
				}
				query.Set(target, value)
			}
		}
		query.Set(auth.QueryName, auth.QueryValue)
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "otpLength"); err != nil {
			return nil, err
		} else if ok {
			query.Set("otp_length", strconv.Itoa(n))
		}
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "otpExpiryMinutes"); err != nil {
			return nil, err
		} else if ok {
			query.Set("otp_expiry", strconv.Itoa(n))
		}
		for _, key := range []string{"unicode", "invisible", "realTimeResponse"} {
			if value, ok := req.Input[key].(bool); ok {
				query.Set(key, msg91Flag(value))
			}
		}
		body = msg91Variables(req.Input["variables"])
		method, path = http.MethodPost, "/api/v5/otp"
	case "msg91.verify_otp":
		otp, err := providers.ProviderInputString(req.Input, "otp")
		if err != nil {
			return nil, err
		}
		mobile, err := providers.ProviderInputString(req.Input, "mobile")
		if err != nil {
			return nil, err
		}
		query.Set("otp", otp)
		query.Set("mobile", mobile)
		path, headerAuth = "/api/v5/otp/verify", true
	case "msg91.resend_otp":
		retryType, err := providers.ProviderInputString(req.Input, "retryType")
		if err != nil {
			return nil, err
		}
		if retryType != "voice" && retryType != "text" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "retryType must be voice or text.")
		}
		mobile, err := providers.ProviderInputString(req.Input, "mobile")
		if err != nil {
			return nil, err
		}
		query.Set("retrytype", retryType)
		query.Set("mobile", mobile)
		query.Set(auth.QueryName, auth.QueryValue)
		path = "/api/v5/otp/retry"
	}

	headers := map[string]string{"accept": "application/json"}
	if headerAuth {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := msg91ErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "MSG91 returned an invalid JSON response."), secret)
	}
	if message := msg91ErrorMessage(payload, 0); message != "" {
		lower := strings.ToLower(message)
		if strings.Contains(lower, "rate limit") || strings.Contains(lower, "too many") || strings.Contains(lower, "maxed out") ||
			strings.Contains(lower, "maximum retry") || strings.Contains(lower, "max retry") {
			return nil, providers.ProviderRedactError(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: providers.ProviderRedactKey(message, secret)}, secret)
		}
		if providers.ProviderOptionalString(record, "type") == "error" || strings.Contains(lower, "authkey") || strings.Contains(lower, "auth key") {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadRequest, providers.ProviderRedactKey(message, secret)), secret)
		}
	}

	responseType := providers.ProviderOptionalString(record, "type")
	if responseType == "" {
		responseType = "success"
	}
	message := providers.ProviderOptionalString(record, "message")
	switch req.ActionID {
	case "msg91.send_flow_sms":
		requestID := providers.ProviderOptionalString(record, "request_id")
		if requestID == "" {
			requestID = message
		}
		return map[string]any{"accepted": responseType == "success", "type": responseType, "message": message, "requestId": requestID, "raw": record}, nil
	case "msg91.send_otp":
		requestID := providers.ProviderOptionalString(record, "request_id")
		if requestID == "" {
			requestID = providers.ProviderOptionalString(record, "requestId")
		}
		return map[string]any{"sent": responseType == "success", "type": responseType, "message": message, "requestId": requestID, "raw": record}, nil
	case "msg91.verify_otp":
		return map[string]any{"verified": responseType == "success", "type": responseType, "message": message, "code": providers.ProviderOptionalString(record, "code"), "raw": record}, nil
	case "msg91.resend_otp":
		return map[string]any{"sent": responseType == "success", "type": responseType, "message": message, "raw": record}, nil
	}

	return record, nil
}

func msg91Variables(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for key, item := range object {
		text, ok := item.(string)
		if trimmed := strings.TrimSpace(key); trimmed != "" && ok && text != "" {
			out[trimmed] = text
		}
	}
	if len(out) == 0 {
		return nil
	}

	return out
}

func msg91Flag(value bool) string {
	if value {
		return "1"
	}

	return "0"
}

func msg91ValidateRange(input map[string]any, name string, min, max int) error {
	if input[name] == nil {
		return nil
	}
	n, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || n < min || n > max {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer between %d and %d.", name, min, max)
	}

	return nil
}

func msg91ErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "errors"} {
			if message := providers.ProviderOptionalString(object, key); message != "" {
				return message
			}
		}
	}
	if status != 0 {
		return "msg91 request failed with HTTP " + strconv.Itoa(status)
	}

	return ""
}
