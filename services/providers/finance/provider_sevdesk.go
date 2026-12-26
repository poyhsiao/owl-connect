package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sevdeskBaseURL = "https://my.sevdesk.de/api/v1"

type sevdeskExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSevdeskExecutor() *sevdeskExecutor {
	return &sevdeskExecutor{client: http.DefaultClient, baseURL: sevdeskBaseURL}
}

var sevdeskContactFields = []string{
	"name", "status", "customerNumber", "parent", "surename", "familyname", "titel", "category",
	"description", "academicTitle", "gender", "name2", "birthday", "vatNumber", "bankAccount",
	"bankNumber", "defaultCashbackTime", "defaultCashbackPercent", "defaultTimeToPay", "taxNumber",
	"taxOffice", "exemptVat", "defaultDiscountAmount", "defaultDiscountPercentage", "buyerReference",
	"governmentAgency",
}

func (e *sevdeskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "sevdesk", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/Contact"
	query := url.Values{}
	var body any
	action := req.ActionID
	switch action {
	case "sevdesk.list_contacts":
		if depth, present := input["depth"]; present && depth != nil {
			text := providers.ProviderStringValue(depth)
			if text != "0" && text != "1" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "depth must be 0 or 1.")
			}
			query.Set("depth", text)
		}
		for _, key := range []string{"customerNumber", "countAll"} {
			if value, present := input[key]; present && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		limit, err := sevdeskBoundedInt(input, "limit", 1, 1000)
		if err != nil {
			return nil, err
		}
		if limit != nil {
			query.Set("limit", strconv.Itoa(*limit))
		}
		offset, err := sevdeskBoundedInt(input, "offset", 0, 0)
		if err != nil {
			return nil, err
		}
		if offset != nil {
			query.Set("offset", strconv.Itoa(*offset))
		}
		if embed := sevdeskEmbed(input); embed != "" {
			query.Set("embed", embed)
		}
	case "sevdesk.get_contact", "sevdesk.delete_contact", "sevdesk.update_contact":
		contactID, err := sevdeskPositiveInt(input, "contactId")
		if err != nil {
			return nil, err
		}
		path += "/" + strconv.Itoa(contactID)
		if action == "sevdesk.get_contact" {
			if embed := sevdeskEmbed(input); embed != "" {
				query.Set("embed", embed)
			}
		} else if action == "sevdesk.update_contact" {
			method = http.MethodPut
			body = providers.ProviderPickMap(input, sevdeskContactFields...)
		} else {
			method = http.MethodDelete
		}
	case "sevdesk.create_contact":
		if _, err := providers.ProviderInputString(input, "category"); err != nil {
			return nil, err
		}
		method = http.MethodPost
		body = providers.ProviderPickMap(input, sevdeskContactFields...)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "Accept": "application/json"}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(sevdeskStatusError(status, payload), secret)
	}
	if action == "sevdesk.delete_contact" {
		return map[string]any{"deleted": true}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "sevdesk returned an invalid JSON payload."), secret)
	}
	if action == "sevdesk.list_contacts" {
		objects, ok := record["objects"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "sevdesk returned an invalid objects payload.")
		}
		var total any
		switch value := record["total"].(type) {
		case nil:
			total = nil
		case float64:
			total = int(value)
		case string:
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "sevdesk returned an invalid total payload.")
			}
			total = n
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "sevdesk returned an invalid total payload.")
		}
		return map[string]any{"contacts": objects, "total": total}, nil
	}
	if objects, ok := record["objects"].([]any); ok {
		if len(objects) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "sevdesk returned an invalid contact payload.")
		}
		first, ok := objects[0].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "sevdesk returned an invalid contact payload.")
		}
		return map[string]any{"contact": first}, nil
	}
	return map[string]any{"contact": record}, nil
}

func sevdeskPositiveInt(input map[string]any, name string) (int, error) {
	n, ok := providers.ProviderInteger(input[name])
	if !ok || n <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return n, nil
}

func sevdeskBoundedInt(input map[string]any, name string, min, max int) (*int, error) {
	value, present := input[name]
	if !present || value == nil {
		return nil, nil
	}
	n, ok := providers.ProviderInteger(value)
	if !ok || n < min || (max > 0 && n > max) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", name)
	}
	return &n, nil
}

func sevdeskEmbed(input map[string]any) string {
	list, ok := input["embed"].([]any)
	if !ok {
		return ""
	}
	parts := []string{}
	for _, item := range list {
		if text, ok := item.(string); ok && text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, ",")
}

func sevdeskStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
