package security

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const myOtpAppAPIBaseURL = "https://api.myotp.app"

var (
	myOtpAppE164  = regexp.MustCompile(`^[1-9][0-9]{6,14}$`)
	myOtpAppOTP   = regexp.MustCompile(`^[0-9]{3,8}$`)
	myOtpAppBrand = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
)

type myOtpAppExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMyOtpAppExecutor() *myOtpAppExecutor {
	return &myOtpAppExecutor{client: http.DefaultClient, baseURL: myOtpAppAPIBaseURL}
}

func (e *myOtpAppExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := myOtpAppActionPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MyOTP.App", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	body, err := myOtpAppValidateInput(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "MyOTP.App")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := myOtpAppErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}

	return payload, nil
}

var myOtpAppActionPaths = map[string]string{
	"myotp_app.check_otp_status":        "/check_otp_status",
	"myotp_app.extend_otp":              "/extend_otp",
	"myotp_app.generate_otp":            "/generate_otp",
	"myotp_app.get_transactions_report": "/report",
	"myotp_app.verify_otp":              "/verify_otp",
}

func myOtpAppValidateInput(action string, input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}
	switch action {
	case "myotp_app.generate_otp":
		phone, err := providers.ProviderInputString(input, "phone_number")
		if err != nil {
			return nil, err
		}
		if !myOtpAppE164.MatchString(phone) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "phone_number must be an E.164 phone number.")
		}
		body["phone_number"] = phone
		if v, ok, err := providers.ProviderOptionalInt(input, "otp_length"); err != nil {
			return nil, err
		} else if ok && (v < 4 || v > 8) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "otp_length must be between 4 and 8.")
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "otp_validity"); err != nil {
			return nil, err
		} else if ok && (v < 60 || v > 86400) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "otp_validity must be between 60 and 86400.")
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "template_order"); err != nil {
			return nil, err
		} else if ok && (v < 1 || v > 5) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "template_order must be between 1 and 5.")
		}
		if channel := providers.ProviderOptionalString(input, "channel"); channel != "" && channel != "sms" && channel != "whatsapp" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "channel must be sms or whatsapp.")
		}
		if brand := providers.ProviderOptionalString(input, "brand"); brand != "" {
			if len(brand) < 3 || len(brand) > 16 || !myOtpAppBrand.MatchString(brand) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "brand must be 3-16 alphanumeric characters.")
			}
		}
		for _, key := range []string{"force_send", "return_otp"} {
			if v, present := input[key]; present {
				if _, ok := v.(bool); !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", key)
				}
			}
		}
	case "myotp_app.verify_otp":
		otp, err := providers.ProviderInputString(input, "otp")
		if err != nil {
			return nil, err
		}
		if !myOtpAppOTP.MatchString(otp) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "otp must be 3-8 digits.")
		}
		messageID := providers.ProviderOptionalString(input, "message_id")
		phone := providers.ProviderOptionalString(input, "phone_number")
		if (messageID == "") == (phone == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of message_id or phone_number.")
		}
		if phone != "" && !myOtpAppE164.MatchString(phone) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "phone_number must be an E.164 phone number.")
		}
	case "myotp_app.extend_otp":
		if v, ok, err := providers.ProviderOptionalInt(input, "duration"); err != nil {
			return nil, err
		} else if ok && (v < 60 || v > 14400) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "duration must be between 60 and 14400.")
		}
	case "myotp_app.get_transactions_report":
		if v, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok && v < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
		}
		if v, ok, err := providers.ProviderOptionalInt(input, "per_page"); err != nil {
			return nil, err
		} else if ok && (v < 1 || v > 100) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "per_page must be between 1 and 100.")
		}
	}
	return body, nil
}

func myOtpAppErrorMessage(payload map[string]any, status int) string {
	for _, key := range []string{"message", "reason", "error"} {
		if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return "MyOTP.App request failed with status " + strconv.Itoa(status)
}
