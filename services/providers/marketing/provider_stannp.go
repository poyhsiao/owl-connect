package marketing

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

const (
	stannpEUBaseURL = "https://api-eu1.stannp.com"
	stannpUSBaseURL = "https://api-us1.stannp.com"
)

type stannpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStannpExecutor() *stannpExecutor {
	return &stannpExecutor{client: http.DefaultClient, baseURL: stannpEUBaseURL}
}

func (e *stannpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Stannp", true)
	if err != nil {
		return nil, err
	}
	var credential map[string]any
	_ = json.Unmarshal([]byte(req.Credentials), &credential)
	region, _ := credential["region"].(string)
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "", "eu", "uk":
		if e.baseURL == stannpEUBaseURL || e.baseURL == stannpUSBaseURL {
			e.baseURL = stannpEUBaseURL
		}
	case "us", "ca":
		if e.baseURL == stannpEUBaseURL || e.baseURL == stannpUSBaseURL {
			e.baseURL = stannpUSBaseURL
		}
	default:
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Unsupported Stannp region: %s.", region)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	query, form := url.Values{}, url.Values{}
	switch req.ActionID {
	case "stannp.get_account_balance":
		path = "/v1/accounts/balance"
	case "stannp.list_recipients":
		path = "/v1/recipients/list"
		stannpSetFields(query, map[string]any{"group_id": input["groupId"], "offset": input["offset"], "limit": input["limit"]})
	case "stannp.get_recipient":
		id, err := stannpPathID(input, "recipientId")
		if err != nil {
			return nil, err
		}
		path = "/v1/recipients/get/" + url.PathEscape(id)
	case "stannp.create_recipient":
		method, path = http.MethodPost, "/v1/recipients/new"
		fields, err := stannpRecipientFields(input)
		if err != nil {
			return nil, err
		}
		form = fields
	case "stannp.delete_recipient":
		method, path = http.MethodPost, "/v1/recipients/delete"
		stannpSetFields(form, map[string]any{"id": input["recipientId"]})
	case "stannp.list_groups":
		path = "/v1/groups/list"
		stannpSetFields(query, map[string]any{"offset": input["offset"], "limit": input["limit"]})
	case "stannp.create_group":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/groups/new"
		form.Set("name", name)
	case "stannp.add_recipients_to_group", "stannp.remove_recipients_from_group":
		groupID, err := stannpPathID(input, "groupId")
		if err != nil {
			return nil, err
		}
		ids, err := stannpRecipientIDs(input)
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		if req.ActionID == "stannp.add_recipients_to_group" {
			path = "/v1/groups/add/" + url.PathEscape(groupID)
		} else {
			path = "/v1/groups/remove/" + url.PathEscape(groupID)
		}
		form.Set("recipients", ids)
	case "stannp.delete_group":
		groupID, err := stannpPathID(input, "groupId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/groups/delete"
		form.Set("id", groupID)
		if value, ok, err := providers.ProviderOptionalBool(input, "deleteRecipients"); err != nil {
			return nil, err
		} else if ok {
			form.Set("delete_recipients", strconv.FormatBool(value))
		}
	case "stannp.validate_address":
		method, path = http.MethodPost, "/v1/addresses/validate"
		stannpSetFields(form, map[string]any{
			"company": input["company"], "address1": input["address1"], "address2": input["address2"],
			"address3": input["address3"], "city": input["city"], "postcode": input["postcode"],
			"country": input["country"], "state": input["state"], "province": input["province"],
			"zipcode": input["zipcode"],
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{
		"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":")),
		"accept":        "application/json",
	}
	var body any
	if method == http.MethodPost {
		body = form.Encode()
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, RawBody: asStannpRawBody(body), Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = "Stannp request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	wrapper, err := providers.ProviderJSONObject(raw, "Stannp response")
	if err != nil {
		return nil, err
	}
	if success, _ := wrapper["success"].(bool); !success {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = "Stannp request was unsuccessful."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), apiKey)
	}
	data := wrapper["data"]
	return stannpOutput(req.ActionID, data), nil
}

func asStannpRawBody(body any) string {
	text, _ := body.(string)
	return text
}

func stannpSetFields(target url.Values, fields map[string]any) {
	for key, value := range fields {
		if value == nil {
			continue
		}
		text := providers.ProviderStringValue(value)
		if text != "" {
			target.Set(key, text)
		}
	}
}

func stannpPathID(input map[string]any, field string) (string, error) {
	id, err := providers.ProviderRequiredInt(input, field)
	if err != nil {
		return "", err
	}
	return strconv.Itoa(id), nil
}

func stannpRecipientIDs(input map[string]any) (string, error) {
	items, ok, err := providers.ProviderOptionalList(input, "recipientIds")
	if err != nil || !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "recipientIds must contain at least one positive integer ID.")
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		value, ok := providers.ProviderInteger(item)
		if !ok || value < 1 {
			return "", contract.Errorf(contract.ErrInvalidInput, "recipientIds must contain positive integer IDs.")
		}
		parts = append(parts, strconv.Itoa(value))
	}
	return strings.Join(parts, ","), nil
}

func stannpRecipientFields(input map[string]any) (url.Values, error) {
	form := url.Values{}
	mapping := map[string]string{
		"groupId": "group_id", "title": "title", "firstname": "firstname", "lastname": "lastname",
		"company": "company", "jobTitle": "job_title", "address1": "address1", "address2": "address2",
		"address3": "address3", "city": "city", "county": "county", "postcode": "postcode",
		"country": "country", "email": "email", "phoneNumber": "phone_number", "refId": "ref_id",
		"onDuplicate": "on_duplicate", "testLevel": "test_level",
	}
	count := 0
	for inputKey, formKey := range mapping {
		value := input[inputKey]
		if value == nil {
			continue
		}
		if _, isObject := value.(map[string]any); isObject {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar value.", inputKey)
		}
		text := providers.ProviderStringValue(value)
		if text == "" {
			continue
		}
		form.Set(formKey, text)
		if inputKey != "groupId" {
			count++
		}
	}
	custom, ok, err := providers.ProviderOptionalObject(input, "customFields")
	if err != nil {
		return nil, err
	}
	if ok {
		for key, value := range custom {
			if value == nil {
				continue
			}
			if _, isObject := value.(map[string]any); isObject || isSlice(value) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "customFields.%s must be a scalar value.", key)
			}
			form.Set(key, providers.ProviderStringValue(value))
			count++
		}
	}
	if count == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "create_recipient requires recipient fields.")
	}
	return form, nil
}

func isSlice(value any) bool {
	_, ok := value.([]any)
	return ok
}

func stannpString(value any) string {
	if value == nil {
		return ""
	}
	return providers.ProviderStringValue(value)
}

func stannpNullableString(value any) any {
	if value == nil {
		return nil
	}
	return stannpString(value)
}

func stannpBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	case string:
		normalized := strings.ToLower(strings.TrimSpace(typed))
		return normalized == "1" || normalized == "true" || normalized == "yes"
	default:
		return false
	}
}

func stannpNullableInt(value any) any {
	if value == nil {
		return nil
	}
	number, err := strconv.Atoi(stannpString(value))
	if err != nil {
		return nil
	}
	return number
}

func stannpOutput(action string, data any) map[string]any {
	raw := map[string]any{"raw": data}
	record, _ := data.(map[string]any)
	switch action {
	case "stannp.get_account_balance":
		balance := ""
		if record != nil {
			balance = stannpString(record["balance"])
		}
		raw["balance"] = balance
	case "stannp.list_recipients":
		items, _ := data.([]any)
		if items == nil {
			items = []any{}
		}
		raw["recipients"] = items
	case "stannp.get_recipient":
		raw["recipient"] = record
	case "stannp.create_recipient":
		recipientID, valid, created := "", any(nil), any(nil)
		if record != nil {
			recipientID = stannpString(record["id"])
			if record["valid"] != nil {
				valid = stannpBool(record["valid"])
			}
			created = stannpNullableString(record["created"])
		}
		raw["recipientId"], raw["valid"], raw["created"] = recipientID, valid, created
	case "stannp.delete_recipient", "stannp.delete_group":
		raw["deleted"] = stannpBool(data)
	case "stannp.list_groups":
		items, _ := data.([]any)
		if items == nil {
			items = []any{}
		}
		raw["groups"] = items
	case "stannp.create_group":
		raw["groupId"] = stannpString(data)
	case "stannp.add_recipients_to_group":
		raw["addedCount"] = stannpNullableInt(data)
	case "stannp.remove_recipients_from_group":
		raw["removedCount"] = stannpNullableInt(data)
	case "stannp.validate_address":
		isValid, address := false, record
		if record != nil {
			isValid = stannpBool(record["is_valid"])
		}
		raw["isValid"], raw["address"] = isValid, address
	}
	return raw
}
