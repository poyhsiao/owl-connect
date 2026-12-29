package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dopplerMarketingBaseURL = "https://restapi.fromdoppler.com"

// DopplerMarketingAutomationExecutor implements Doppler Email Marketing list
// and subscriber actions.
type DopplerMarketingAutomationExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDopplerMarketingAutomationExecutor() *DopplerMarketingAutomationExecutor {
	return &DopplerMarketingAutomationExecutor{}
}

func (e *DopplerMarketingAutomationExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dopplerMarketingBaseURL
}

func (e *DopplerMarketingAutomationExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DopplerMarketingAutomationExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "doppler_marketing_automation.list_lists", "doppler_marketing_automation.get_list",
		"doppler_marketing_automation.create_list", "doppler_marketing_automation.update_list",
		"doppler_marketing_automation.delete_list", "doppler_marketing_automation.list_subscribers",
		"doppler_marketing_automation.list_list_subscribers", "doppler_marketing_automation.get_subscriber",
		"doppler_marketing_automation.add_subscriber_to_list", "doppler_marketing_automation.remove_subscriber_from_list":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential struct {
		APIKey       string `json:"apiKey"`
		AccountEmail string `json:"accountEmail"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Doppler Marketing Automation Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Doppler Marketing Automation Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	accountEmail := strings.TrimSpace(credential.AccountEmail)
	if apiKey == "" || accountEmail == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Doppler Marketing Automation Connection needs an apiKey and accountEmail.")
	}
	accountPath := "/accounts/" + providers.JSEncode(accountEmail)
	headers := map[string]string{"Authorization": "token " + apiKey}

	switch req.ActionID {
	case "doppler_marketing_automation.list_lists", "doppler_marketing_automation.list_subscribers",
		"doppler_marketing_automation.list_list_subscribers":
		query, err := dopplerMarketingPagination(req.Input)
		if err != nil {
			return nil, err
		}
		path := accountPath
		switch req.ActionID {
		case "doppler_marketing_automation.list_subscribers":
			path += "/subscribers"
		case "doppler_marketing_automation.list_list_subscribers":
			listID, err := dopplerMarketingListID(req.Input)
			if err != nil {
				return nil, err
			}
			path += "/lists/" + listID + "/subscribers"
		default:
			path += "/lists"
		}
		payload, err := e.request(ctx, headers, apiKey, path, http.MethodGet, query, nil)
		if err != nil {
			return nil, err
		}
		record, err := dopplerMarketingRecord(payload, "collection")
		if err != nil {
			return nil, err
		}
		items, ok := record["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Doppler Email Marketing collection items must be an array")
		}
		out := map[string]any{"data": record}
		if req.ActionID == "doppler_marketing_automation.list_lists" {
			lists := make([]any, 0, len(items))
			for _, item := range items {
				entry, err := dopplerMarketingItemRecord(item, "list")
				if err != nil {
					return nil, err
				}
				lists = append(lists, dopplerMarketingList(entry))
			}
			out["lists"] = lists
		} else {
			subscribers := make([]any, 0, len(items))
			for _, item := range items {
				entry, err := dopplerMarketingItemRecord(item, "subscriber")
				if err != nil {
					return nil, err
				}
				subscribers = append(subscribers, dopplerMarketingSubscriber(entry))
			}
			out["subscribers"] = subscribers
		}
		for _, field := range []string{"pageSize", "itemsCount", "currentPage", "pagesCount", "lastPage"} {
			out[field] = dopplerMarketingIntOrNil(record[field])
		}

		return out, nil
	case "doppler_marketing_automation.get_list":
		listID, err := dopplerMarketingListID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/lists/"+listID, http.MethodGet, nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := dopplerMarketingRecord(payload, "Doppler list")
		if err != nil {
			return nil, err
		}

		return map[string]any{"list": dopplerMarketingList(record), "data": record}, nil
	case "doppler_marketing_automation.get_subscriber":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/subscribers/"+providers.JSEncode(email), http.MethodGet, nil, nil)
		if err != nil {
			return nil, err
		}
		record, err := dopplerMarketingRecord(payload, "Doppler subscriber")
		if err != nil {
			return nil, err
		}

		return map[string]any{"subscriber": dopplerMarketingSubscriber(record), "data": record}, nil
	case "doppler_marketing_automation.create_list":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/lists", http.MethodPost, nil, map[string]any{"name": name})
		if err != nil {
			return nil, err
		}
		record, err := dopplerMarketingRecord(payload, "Doppler creation result")
		if err != nil {
			return nil, err
		}
		created := record["createdResourceId"]
		var createdID any
		switch typed := created.(type) {
		case string, float64, int:
			createdID = fmt.Sprint(typed)
		}
		message, err := dopplerMarketingRequiredString(record, "message")
		if err != nil {
			return nil, err
		}

		return map[string]any{"createdResourceId": createdID, "message": message, "data": record}, nil
	case "doppler_marketing_automation.update_list":
		listID, err := dopplerMarketingListID(req.Input)
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/lists/"+listID, http.MethodPut, nil, map[string]any{"name": name})
		if err != nil {
			return nil, err
		}

		return dopplerMarketingMessageResult(payload)
	case "doppler_marketing_automation.delete_list":
		listID, err := dopplerMarketingListID(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/lists/"+listID, http.MethodDelete, nil, nil)
		if err != nil {
			return nil, err
		}

		return dopplerMarketingMessageResult(payload)
	case "doppler_marketing_automation.add_subscriber_to_list":
		listID, err := dopplerMarketingListID(req.Input)
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"email": email}
		if fields, ok := req.Input["fields"]; ok && fields != nil {
			items, ok := fields.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an array.")
			}
			normalized := make([]any, 0, len(items))
			for _, item := range items {
				record, ok := item.(map[string]any)
				if !ok {
					normalized = append(normalized, item)
					continue
				}
				copyRecord := make(map[string]any, len(record))
				for key, value := range record {
					copyRecord[key] = value
				}
				if name, ok := record["name"].(string); ok {
					copyRecord["name"] = strings.TrimSpace(name)
				}
				normalized = append(normalized, copyRecord)
			}
			body["fields"] = normalized
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/lists/"+listID+"/subscribers", http.MethodPost, nil, body)
		if err != nil {
			return nil, err
		}

		return dopplerMarketingMessageResult(payload)
	default:
		listID, err := dopplerMarketingListID(req.Input)
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, headers, apiKey, accountPath+"/lists/"+listID+"/subscribers/"+providers.JSEncode(email), http.MethodDelete, nil, nil)
		if err != nil {
			return nil, err
		}

		return dopplerMarketingMessageResult(payload)
	}
}

func (e *DopplerMarketingAutomationExecutor) request(ctx context.Context, headers map[string]string, secret, path, method string, query url.Values, body any) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dopplerMarketingErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Doppler Email Marketing request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func dopplerMarketingPagination(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"page", "perPage"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			target := "page"
			if name == "perPage" {
				target = "per_page"
			}
			query.Set(target, strconv.Itoa(value))
		}
	}

	return query, nil
}

func dopplerMarketingListID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "listId")
	if err != nil || !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "listId is required and must be an integer.")
	}

	return strconv.Itoa(id), nil
}

func dopplerMarketingRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doppler Email Marketing %s must be an object", label)
	}

	return record, nil
}

func dopplerMarketingItemRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Doppler Email Marketing %s item must be an object", label)
	}

	return record, nil
}

func dopplerMarketingRequiredString(record map[string]any, key string) (string, error) {
	text, ok := record[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Doppler Email Marketing response missing string field: %s", key)
	}

	return text, nil
}

func dopplerMarketingMessageResult(payload any) (map[string]any, error) {
	record, err := dopplerMarketingRecord(payload, "operation result")
	if err != nil {
		return nil, err
	}
	message, err := dopplerMarketingRequiredString(record, "message")
	if err != nil {
		return nil, err
	}

	return map[string]any{"message": message, "data": record}, nil
}

func dopplerMarketingErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, key := range []string{"detail", "message", "title", "error"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func dopplerMarketingIntOrNil(value any) any {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": value}, "v")
	if err != nil || !ok {
		return nil
	}

	return number
}

func dopplerMarketingBoolOrNil(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func dopplerMarketingObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func dopplerMarketingStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func dopplerMarketingList(record map[string]any) map[string]any {
	id, err := dopplerMarketingRequiredStringOrNumber(record, "listId")
	if err != nil {
		return map[string]any{}
	}
	name, err := dopplerMarketingRequiredString(record, "name")
	if err != nil {
		name = ""
	}
	currentStatus, _ := record["currentStatus"].(string)

	return map[string]any{
		"listId": id, "name": name,
		"currentStatus":         dopplerMarketingNullableString(currentStatus),
		"subscribersCount":      dopplerMarketingIntOrNil(record["subscribersCount"]),
		"creationDate":          dopplerMarketingNullableString(record["creationDate"]),
		"hasScheduledCampaigns": dopplerMarketingBoolOrNil(record["hasScheduledCampaigns"]),
		"hasFormsAssociated":    dopplerMarketingBoolOrNil(record["hasFormsAssociated"]),
		"hasSegmentsAssociated": dopplerMarketingBoolOrNil(record["hasSegmentsAssociated"]),
		"hasEventsAssociated":   dopplerMarketingBoolOrNil(record["hasEventsAssociated"]),
		"data":                  record,
	}
}

func dopplerMarketingSubscriber(record map[string]any) map[string]any {
	email, err := dopplerMarketingRequiredString(record, "email")
	if err != nil {
		email = ""
	}
	status, _ := record["status"].(string)

	return map[string]any{
		"email": email, "fields": dopplerMarketingObjectArray(record["fields"]),
		"belongsToLists":             dopplerMarketingStringArray(record["belongsToLists"]),
		"status":                     dopplerMarketingNullableString(status),
		"unsubscriptionDate":         dopplerMarketingNullableString(record["unsubscriptionDate"]),
		"canBeReactivated":           dopplerMarketingBoolOrNil(record["canBeReactivated"]),
		"isBeingReactivated":         dopplerMarketingBoolOrNil(record["isBeingReactivated"]),
		"unsubscriptionType":         dopplerMarketingNullableString(record["unsubscriptionType"]),
		"manualUnsubscriptionReason": dopplerMarketingNullableString(record["manualUnsubscriptionReason"]),
		"unsubscriptionComment":      dopplerMarketingNullableString(record["unsubscriptionComment"]),
		"score":                      dopplerMarketingIntOrNil(record["score"]), "data": record,
	}
}

func dopplerMarketingRequiredStringOrNumber(record map[string]any, key string) (any, error) {
	switch value := record[key].(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return value, nil
		}
	case float64, int:
		return value, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Doppler Email Marketing response missing field: %s", key)
}

func dopplerMarketingNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}
