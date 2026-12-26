package comms

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const smsAlertAPIBaseURL = "https://www.smsalert.co.in/api"

type smsAlertExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmsAlertExecutor() *smsAlertExecutor {
	return &smsAlertExecutor{client: http.DefaultClient, baseURL: smsAlertAPIBaseURL}
}

func (e *smsAlertExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SMS Alert", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	query.Set("apikey", secret)
	var transform func(map[string]any) (any, error)

	switch strings.TrimPrefix(req.ActionID, "sms_alert.") {
	case "get_credit_balance":
		path = "/creditstatus.json"
		transform = func(record map[string]any) (any, error) {
			desc, err := smsAlertDescription(record)
			if err != nil {
				return nil, err
			}
			routes, _ := desc["routes"].([]any)
			items := make([]any, 0, len(routes))
			for _, item := range routes {
				route, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid description.routes[]")
				}
				items = append(items, map[string]any{
					"route":       route["route"],
					"displayName": route["display_name"],
					"credits":     route["credits"],
				})
			}
			return map[string]any{"summary": desc["desc"], "routes": items}, nil
		}
	case "list_sender_ids":
		path = "/senderlist.json"
		transform = func(record map[string]any) (any, error) {
			if desc, ok := record["description"].(map[string]any); ok {
				if desc["desc"] == "no senderid available for your account" {
					return map[string]any{"senders": []any{}}, nil
				}
			}
			items, ok := record["description"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid description")
			}
			senders := make([]any, 0, len(items))
			for _, item := range items {
				wrapper, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid description[]")
				}
				sender, ok := wrapper["Senderid"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid Senderid")
				}
				senders = append(senders, map[string]any{
					"sender":    sender["sender"],
					"approved":  sender["approved"],
					"open":      sender["open"],
					"createdAt": sender["datetime"],
				})
			}
			return map[string]any{"senders": senders}, nil
		}
	case "list_templates":
		path = "/templatelist.json"
		smsAlertSetQuery(query, input, "order", "page", "limit")
		transform = func(record map[string]any) (any, error) {
			items, ok := record["description"].([]any)
			if !ok {
				return map[string]any{"templates": []any{}}, nil
			}
			templates := make([]any, 0, len(items))
			for _, item := range items {
				wrapper, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid description[]")
				}
				template, ok := wrapper["Smstemplate"].(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid Smstemplate")
				}
				templates = append(templates, map[string]any{
					"id":        template["id"],
					"title":     template["title"],
					"template":  template["template"],
					"createdAt": template["creationdate"],
				})
			}
			return map[string]any{"templates": templates}, nil
		}
	case "send_sms":
		method, path = http.MethodPost, "/push.json"
		for inputKey, upstream := range map[string]string{"senderId": "sender", "mobileNumbers": "mobileno", "message": "text"} {
			value, err := providers.ProviderInputString(input, inputKey)
			if err != nil {
				return nil, err
			}
			query.Set(upstream, value)
		}
		transform = smsAlertBatchTransform
	case "generate_otp":
		method, path = http.MethodPost, "/mverify.json"
		template, err := providers.ProviderInputString(input, "template")
		if err != nil {
			return nil, err
		}
		if !smsAlertHasOTPPlaceholder(template) {
			return nil, contract.Errorf(contract.ErrInvalidInput, `template must include an "[otp]" placeholder token`)
		}
		sender, err := providers.ProviderInputString(input, "senderId")
		if err != nil {
			return nil, err
		}
		mobile, err := providers.ProviderInputString(input, "mobileNumber")
		if err != nil {
			return nil, err
		}
		query.Set("sender", sender)
		query.Set("mobileno", mobile)
		query.Set("template", template)
		transform = smsAlertBatchTransform
	case "validate_otp":
		method, path = http.MethodPost, "/mverify.json"
		mobile, err := providers.ProviderInputString(input, "mobileNumber")
		if err != nil {
			return nil, err
		}
		code, err := providers.ProviderInputString(input, "code")
		if err != nil {
			return nil, err
		}
		query.Set("mobileno", mobile)
		query.Set("code", code)
		transform = func(record map[string]any) (any, error) {
			desc, err := smsAlertDescription(record)
			if err != nil {
				return nil, err
			}
			message, _ := desc["desc"].(string)
			return map[string]any{
				"matched": strings.EqualFold(message, "code matched successfully."),
				"message": message,
			}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: target})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status >= 400 || parseErr != nil {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "SMS Alert")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned an invalid response")
	}
	responseStatus, _ := record["status"].(string)
	if !strings.EqualFold(responseStatus, "success") {
		message := smsAlertErrorMessage(record)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
	return transform(record)
}

func smsAlertBatchTransform(record map[string]any) (any, error) {
	desc, err := smsAlertDescription(record)
	if err != nil {
		return nil, err
	}
	batches, _ := desc["batch_dtl"].([]any)
	deliveries := make([]any, 0, len(batches))
	for _, item := range batches {
		detail, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid description.batch_dtl[]")
		}
		deliveries = append(deliveries, map[string]any{
			"mobileNumber": detail["mobileno"],
			"messageId":    detail["msgid"],
			"status":       detail["status"],
		})
	}
	return map[string]any{"message": desc["desc"], "batchId": desc["batchid"], "deliveries": deliveries}, nil
}

func smsAlertDescription(record map[string]any) (map[string]any, error) {
	desc, ok := record["description"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "sms_alert returned invalid description")
	}
	return desc, nil
}

func smsAlertErrorMessage(record map[string]any) string {
	if text, ok := record["description"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if desc, ok := record["description"].(map[string]any); ok {
		if text, ok := desc["desc"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return "sms_alert request failed"
}

func smsAlertSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		value := input[name]
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, typed)
			}
		case int, float64:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
}

func smsAlertHasOTPPlaceholder(template string) bool {
	for start := 0; start < len(template); {
		token := strings.Index(template[start:], "[otp")
		if token < 0 {
			return false
		}
		index := start + token + len("[otp")
		if index < len(template) && template[index] != ']' && template[index] != ' ' && template[index] != '\t' && template[index] != '\n' {
			start = index
			continue
		}
		for ; index < len(template); index++ {
			if template[index] == ']' {
				return true
			}
			if template[index] == '[' {
				break
			}
		}
		start = start + token + len("[otp")
	}
	return false
}
