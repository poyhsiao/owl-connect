package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	highLevelDefaultBaseURL = "https://services.leadconnectorhq.com"
	highLevelAPIVersion     = "2021-07-28"
)

type highLevelExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHighLevelExecutor() *highLevelExecutor {
	return &highLevelExecutor{client: http.DefaultClient, baseURL: highLevelDefaultBaseURL}
}

func (e *highLevelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey     string `json:"apiKey"`
		LocationID string `json:"locationId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.LocationID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The HighLevel Connection credential needs apiKey and locationId.")
	}
	apiKey, locationID := strings.TrimSpace(credential.APIKey), strings.TrimSpace(credential.LocationID)

	action := strings.TrimPrefix(req.ActionID, "high_level.")
	method := http.MethodGet
	var path string
	var body any
	switch action {
	case "get_contact":
		id, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(id)
	case "create_contact":
		fields, err := providers.RequiredObject(req.Input, "fields")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/contacts/"
		payload := make(map[string]any, len(fields)+1)
		for key, value := range fields {
			payload[key] = value
		}
		if override := providers.ProviderOptionalString(req.Input, "locationId"); override != "" {
			payload["locationId"] = override
		} else {
			payload["locationId"] = locationID
		}
		body = payload
	case "update_contact":
		id, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		fields, err := providers.RequiredObject(req.Input, "fields")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/contacts/"+providers.JSEncode(id)
		body = fields
	case "delete_contact":
		id, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/contacts/"+providers.JSEncode(id)
	case "search_contacts":
		method, path = http.MethodPost, "/contacts/search"
		payload := map[string]any{"locationId": locationID}
		if override := providers.ProviderOptionalString(req.Input, "locationId"); override != "" {
			payload["locationId"] = override
		}
		for _, key := range []string{"query", "page", "pageLimit"} {
			if value, exists := req.Input[key]; exists && value != nil {
				payload[key] = value
			}
		}
		for _, key := range []string{"filters", "sort"} {
			if items, ok := req.Input[key].([]any); ok {
				payload[key] = items
			}
		}
		body = payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{
		"Authorization": "Bearer " + apiKey,
		"Version":       highLevelAPIVersion,
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "HighLevel", providers.APIKeyAuth{}, apiKey, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HighLevel response must be an object.")
	}

	switch action {
	case "delete_contact":
		success := true
		if value, exists := object["success"]; exists {
			success = value == true
		} else if value, exists := object["succeeded"]; exists {
			success = value == true
		}
		return map[string]any{"success": success, "message": providers.ProviderOptionalString(object, "message"), "raw": object}, nil
	case "search_contacts":
		rawContacts := object["contacts"]
		if rawContacts == nil {
			rawContacts = object["data"]
		}
		items, ok := rawContacts.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HighLevel returned invalid contacts payload.")
		}
		contacts := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "HighLevel contact must be an object.")
			}
			contacts = append(contacts, record)
		}
		return map[string]any{"contacts": contacts, "total": len(contacts), "raw": object}, nil
	default:
		contact := object
		if nested, ok := object["contact"].(map[string]any); ok {
			contact = nested
		} else if nested, ok := object["data"].(map[string]any); ok {
			contact = nested
		}
		return map[string]any{"contact": contact, "raw": object}, nil
	}
}
