package productivity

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

const neetoCalAPIBaseURL = "https://%s.neetocal.com/api/external/v2"

var neetoCalActionNames = map[string]bool{
	"neetocal.get_booking":           true,
	"neetocal.get_scheduling_link":   true,
	"neetocal.list_available_slots":  true,
	"neetocal.list_bookings":         true,
	"neetocal.list_scheduling_links": true,
}

type neetoCalExecutor struct {
	client              *http.Client
	baseURLForSubdomain func(subdomain string) string
}

func NewNeetoCalExecutor() *neetoCalExecutor {
	return &neetoCalExecutor{
		client:              http.DefaultClient,
		baseURLForSubdomain: func(subdomain string) string { return fmt.Sprintf(neetoCalAPIBaseURL, subdomain) },
	}
}

func (e *neetoCalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !neetoCalActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey    string `json:"apiKey"`
		Subdomain string `json:"subdomain"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoCal Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoCal Connection credential must be JSON with apiKey and subdomain.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The NeetoCal Connection credential needs an apiKey.")
	}
	subdomain, err := neetoCalSubdomain(credential.Subdomain)
	if err != nil {
		return nil, err
	}

	path, query, err := neetoCalRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURLForSubdomain(subdomain) + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := neetoCalErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, apiKey)), apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(
			contract.Errorf(contract.ErrProviderRequest, "NeetoCal %s response must be an object.", req.ActionID), apiKey)
	}

	switch req.ActionID {
	case "neetocal.list_scheduling_links":
		items, ok := record["meetings"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NeetoCal meetings must be an array.")
		}
		return map[string]any{"meetings": items, "pagination": neetoCalNullableObject(record["pagination"])}, nil
	case "neetocal.list_bookings":
		items, ok := record["bookings"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NeetoCal bookings must be an array.")
		}
		return map[string]any{"bookings": items, "pagination": neetoCalNullableObject(record["pagination"])}, nil
	case "neetocal.list_available_slots":
		items, ok := record["slots"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NeetoCal slots must be an array.")
		}
		return map[string]any{"slots": items}, nil
	default:
		return record, nil
	}
}

func neetoCalSubdomain(value string) (string, error) {
	subdomain := strings.ToLower(strings.TrimSpace(value))
	if subdomain == "" || len(subdomain) > 63 || strings.HasPrefix(subdomain, "-") || strings.HasSuffix(subdomain, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The NeetoCal Connection credential needs a valid subdomain.")
	}
	for _, r := range subdomain {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "NeetoCal subdomain may only contain lowercase letters, numbers, and hyphens.")
		}
	}
	return subdomain, nil
}

func neetoCalRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "neetocal.list_scheduling_links":
		for _, field := range []struct{ input, query string }{
			{"pageNumber", "page_number"}, {"pageSize", "page_size"}, {"search", "search"},
		} {
			value, err := neetoCalQueryParam(input, field.input)
			if err != nil {
				return "", nil, err
			}
			if value != "" {
				query.Set(field.query, value)
			}
		}
		if hosts, ok := input["hostEmails"].([]any); ok {
			for _, host := range hosts {
				if email, ok := host.(string); ok && strings.TrimSpace(email) != "" {
					query.Add("host_email[]", email)
				}
			}
		}
		return "/meetings", query, nil
	case "neetocal.get_scheduling_link":
		sid, err := providers.ProviderInputString(input, "schedulingLinkSid")
		if err != nil {
			return "", nil, err
		}
		return "/meetings/" + providers.JSEncode(sid), query, nil
	case "neetocal.list_bookings":
		for _, field := range []struct{ input, query string }{
			{"type", "type"}, {"pageNumber", "page_number"}, {"pageSize", "page_size"},
			{"hostEmail", "host_email"}, {"clientEmail", "client_email"},
			{"parentBookingId", "parent_booking_id"}, {"sortingOrder", "sorting_order"},
		} {
			value, err := neetoCalQueryParam(input, field.input)
			if err != nil {
				return "", nil, err
			}
			if value != "" {
				query.Set(field.query, value)
			}
		}
		return "/bookings", query, nil
	case "neetocal.get_booking":
		sid, err := providers.ProviderInputString(input, "bookingSid")
		if err != nil {
			return "", nil, err
		}
		return "/bookings/" + providers.JSEncode(sid), query, nil
	case "neetocal.list_available_slots":
		sid, err := providers.ProviderInputString(input, "schedulingLinkSid")
		if err != nil {
			return "", nil, err
		}
		timeZone, err := providers.ProviderInputString(input, "timeZone")
		if err != nil {
			return "", nil, err
		}
		query.Set("time_zone", timeZone)
		for _, field := range []string{"year", "month", "day"} {
			value, err := neetoCalQueryParam(input, field)
			if err != nil {
				return "", nil, err
			}
			if value != "" {
				query.Set(field, value)
			}
		}
		return "/meetings/" + providers.JSEncode(sid) + "/slots", query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func neetoCalQueryParam(input map[string]any, field string) (string, error) {
	switch value := input[field].(type) {
	case nil:
		return "", nil
	case string:
		return value, nil
	case int:
		return strconv.Itoa(value), nil
	case float64:
		if value != float64(int(value)) {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", field)
		}
		return strconv.Itoa(int(value)), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a string or integer.", field)
	}
}

func neetoCalNullableObject(value any) any {
	record, _ := value.(map[string]any)
	if record == nil {
		return nil
	}
	return record
}

func neetoCalErrorMessage(payload any, status int) string {
	if message, ok := payload.(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message"} {
			if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
	}
	return "NeetoCal API request failed with status " + strconv.Itoa(status)
}
