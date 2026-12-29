package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const delightedAPIBaseURL = "https://api.delighted.com/v1"

type delightedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDelightedExecutor() *delightedExecutor {
	return &delightedExecutor{client: http.DefaultClient, baseURL: delightedAPIBaseURL}
}

var delightedActionNames = map[string]bool{
	"delighted.create_or_update_person":  true,
	"delighted.list_people":              true,
	"delighted.list_unsubscribed_people": true,
	"delighted.list_bounced_people":      true,
	"delighted.unsubscribe_person":       true,
	"delighted.delete_person":            true,
	"delighted.list_survey_responses":    true,
	"delighted.get_metrics":              true,
}

func (e *delightedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !delightedActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	// Delighted uses HTTP Basic auth with the API key as username and an empty password.
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Delighted", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "delighted.create_or_update_person":
		email := providers.ProviderOptionalString(req.Input, "email")
		phone := providers.ProviderOptionalString(req.Input, "phone_number")
		if email == "" && phone == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either email or phone_number is required.")
		}
		if providers.ProviderOptionalString(req.Input, "channel") == "sms" && phone == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "phone_number is required when channel is sms.")
		}
		method, path = http.MethodPost, "/people.json"
		body = delightedPick(req.Input, "email", "phone_number", "channel", "name", "delay", "properties", "send", "last_sent_at", "email_update", "phone_number_update")
	case "delighted.list_people":
		if providers.ProviderOptionalString(req.Input, "email") != "" && providers.ProviderOptionalString(req.Input, "phone_number") != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Only one of email or phone_number may be provided.")
		}
		path = "/people.json"
		query = delightedQuery(req.Input, "per_page", "since", "until", "email", "phone_number", "page_info")
	case "delighted.list_unsubscribed_people":
		path = "/unsubscribes.json"
		query = delightedPagedQuery(req.Input)
	case "delighted.list_bounced_people":
		path = "/bounces.json"
		query = delightedPagedQuery(req.Input)
	case "delighted.unsubscribe_person":
		email := providers.ProviderOptionalString(req.Input, "person_email")
		if strings.TrimSpace(email) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "person_email is required.")
		}
		method, path = http.MethodPost, "/unsubscribes.json"
		body = map[string]any{"person_email": email}
	case "delighted.delete_person":
		method = http.MethodDelete
		path, err = delightedDeletePath(req.Input)
		if err != nil {
			return nil, err
		}
	case "delighted.list_survey_responses":
		path = "/survey_responses.json"
		query = delightedPagedQuery(req.Input)
		for _, key := range []string{"since", "until", "updated_since", "updated_until", "trend", "person_id", "person_email", "order"} {
			delightedAddQuery(query, req.Input, key)
		}
		if expand, ok := req.Input["expand"].([]any); ok && len(expand) > 0 {
			for _, item := range expand {
				query.Add("expand[]", delightedScalar(item))
			}
		} else {
			query.Add("expand[]", "notes")
		}
	case "delighted.get_metrics":
		path = "/metrics.json"
		query = url.Values{}
		for _, key := range []string{"since", "until", "trend"} {
			delightedAddQuery(query, req.Input, key)
		}
		if groups, ok := req.Input["groups"].([]any); ok {
			for _, group := range groups {
				query.Add("groups[]", delightedScalar(group))
			}
		}
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var responseHeaders http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body, ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := delightedErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	switch req.ActionID {
	case "delighted.create_or_update_person":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Delighted person response must be an object."), secret)
		}
		return map[string]any{"person": record}, nil
	case "delighted.list_people":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Delighted people response must be an array."), secret)
		}
		nextURL := delightedNextLink(responseHeaders.Get("link"))
		pageInfo := ""
		if nextURL != "" {
			if parsed, err := url.Parse(nextURL); err == nil {
				pageInfo = parsed.Query().Get("page_info")
			}
		}
		var nextInfo any
		if pageInfo != "" {
			nextInfo = pageInfo
		}
		var nextLink any
		if nextURL != "" {
			nextLink = providers.ProviderRedactKey(nextURL, secret)
		}
		return map[string]any{"people": items, "next_page_info": nextInfo, "next_page_url": nextLink}, nil
	case "delighted.list_unsubscribed_people", "delighted.list_bounced_people", "delighted.list_survey_responses":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Delighted list response must be an array."), secret)
		}
		perPage, page := delightedPaging(req.Input)
		var nextPage any
		if len(items) >= perPage {
			nextPage = page + 1
		}
		outputKey := "unsubscribes"
		if req.ActionID == "delighted.list_bounced_people" {
			outputKey = "bounces"
		} else if req.ActionID == "delighted.list_survey_responses" {
			outputKey = "responses"
		}
		return map[string]any{outputKey: items, "next_page": nextPage}, nil
	case "delighted.get_metrics":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Delighted metrics response must be an object."), secret)
		}
		return map[string]any{"metrics": record}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok || record["ok"] != true {
			return nil, providers.ProviderRedactError(
				providers.ProviderStatusError(http.StatusBadGateway, "Delighted mutation response must include ok=true."), secret)
		}
		return map[string]any{"ok": true}, nil
	}
}

func delightedDeletePath(input map[string]any) (string, error) {
	id := providers.ProviderOptionalString(input, "id")
	email := providers.ProviderOptionalString(input, "email")
	phone := providers.ProviderOptionalString(input, "phone_number")
	count := 0
	for _, value := range []string{id, email, phone} {
		if value != "" {
			count++
		}
	}
	if count != 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "Exactly one delete person identifier is required.")
	}
	switch {
	case id != "":
		return "/people/" + providers.JSEncode(id), nil
	case email != "":
		return "/people/email:" + providers.JSEncode(email), nil
	default:
		return "/people/phone_number:" + providers.JSEncode(phone), nil
	}
}

func delightedPagedQuery(input map[string]any) url.Values {
	perPage, page := delightedPaging(input)
	query := url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
	for _, key := range []string{"since", "until"} {
		delightedAddQuery(query, input, key)
	}

	return query
}

func delightedPaging(input map[string]any) (int, int) {
	perPage, page := 20, 1
	if value, ok, err := providers.ProviderOptionalInt(input, "per_page"); err == nil && ok && value > 0 {
		perPage = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok && value > 0 {
		page = value
	}

	return perPage, page
}

func delightedQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		delightedAddQuery(query, input, key)
	}

	return query
}

func delightedAddQuery(query url.Values, input map[string]any, key string) {
	if text := delightedScalar(input[key]); text != "" {
		query.Set(key, text)
	}
}

func delightedPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}

	return out
}

func delightedScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}

func delightedNextLink(header string) string {
	for _, segment := range strings.Split(header, ",") {
		if !strings.Contains(segment, `rel="next"`) {
			continue
		}
		start := strings.Index(segment, "<")
		end := strings.Index(segment, ">")
		if start >= 0 && end > start {
			return segment[start+1 : end]
		}
	}

	return ""
}

func delightedErrorMessage(payload any) string {
	switch typed := payload.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{"message", "error", "detail"} {
			if value, ok := typed[key].(string); ok && value != "" {
				return value
			}
		}
		if errors, ok := typed["errors"].([]any); ok {
			for _, item := range errors {
				if text, ok := item.(string); ok && text != "" {
					return text
				}
				if record, ok := item.(map[string]any); ok {
					if text, ok := record["message"].(string); ok && text != "" {
						return text
					}
				}
			}
		}
	}

	return ""
}
