package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const serwersmsPLBaseURL = "https://api2.serwersms.pl/"

type serwersmsPLExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSerwersmsPLExecutor() *serwersmsPLExecutor {
	return &serwersmsPLExecutor{client: http.DefaultClient, baseURL: serwersmsPLBaseURL}
}

var serwersmsPLEndpoints = map[string]string{
	"serwersms_pl.send_sms":             "messages/send_sms",
	"serwersms_pl.get_delivery_reports": "messages/reports",
	"serwersms_pl.cancel_scheduled_sms": "messages/delete",
	"serwersms_pl.get_account_limits":   "account/limits",
	"serwersms_pl.list_senders":         "senders/index",
	"serwersms_pl.add_sender":           "senders/add",
}

func (e *serwersmsPLExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	endpoint, ok := serwersmsPLEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SerwerSMS.pl", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := map[string]any{}
	for key, value := range req.Input {
		input[key] = value
	}
	if req.ActionID == "serwersms_pl.send_sms" {
		if _, err := providers.ProviderInputString(input, "text"); err != nil {
			return nil, err
		}
		if _, present := input["details"]; !present {
			input["details"] = true
		}
	}
	if req.ActionID == "serwersms_pl.add_sender" {
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return nil, err
		}
	}
	if req.ActionID == "serwersms_pl.get_account_limits" {
		if _, present := input["show_type"]; !present {
			input["show_type"] = true
		}
	}
	form := url.Values{}
	for key, value := range input {
		if value == nil {
			continue
		}
		switch list := value.(type) {
		case []any:
			for index, item := range list {
				form.Set(fmt.Sprintf("%s[%d]", key, index), providers.ProviderStringValue(item))
			}
		case []string:
			for index, item := range list {
				form.Set(fmt.Sprintf("%s[%d]", key, index), item)
			}
		default:
			form.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + endpoint + ".json"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
		Form:    form,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SerwerSMS.pl returned an invalid JSON payload."), secret)
	}
	if status < 200 || status >= 300 || record["error"] != nil || record["success"] == false {
		return nil, providers.ProviderRedactError(serwersmsPLError(status, record), secret)
	}
	return record, nil
}

func serwersmsPLError(status int, record map[string]any) error {
	message := "SerwerSMS.pl request failed"
	if errObj, ok := record["error"].(map[string]any); ok {
		parts := []string{}
		for _, key := range []string{"code", "type", "message"} {
			if value := providers.ProviderStringValue(errObj[key]); value != "" {
				parts = append(parts, value)
			}
		}
		if len(parts) > 0 {
			message = "SerwerSMS.pl: " + strings.Join(parts, ": ")
		}
	} else if value := providers.ProviderStringValue(record["message"]); value != "" {
		message = value
	}
	if status >= 200 && status < 300 {
		status = http.StatusBadGateway
	}
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
