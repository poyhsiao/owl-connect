package comms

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

const avomaAPIBaseURL = "https://api.avoma.com"

// avomaExecutor implements the Avoma meeting, transcription, recording and user actions.
type avomaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAvomaExecutor() *avomaExecutor {
	return &avomaExecutor{client: http.DefaultClient, baseURL: avomaAPIBaseURL}
}

func (e *avomaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Avoma", providers.APIKeyBasic(""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "avoma.list_meetings":
		query, err := avomaDateRangeQuery(req.Input)
		if err != nil {
			return nil, err
		}
		if err := avomaMeetingFilters(query, req.Input); err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, secret, "/v1/meetings/", query)
		if err != nil {
			return nil, err
		}
		return avomaPaginated(payload, "meetings")
	case "avoma.get_meeting":
		meetingUUID, err := providers.ProviderInputString(req.Input, "meetingUuid")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		avomaSetBool(query, "include_crm_associations", req.Input, "includeCrmAssociations")
		payload, _, err := e.request(ctx, auth, secret, "/v1/meetings/"+providers.JSEncode(meetingUUID)+"/", query)
		if err != nil {
			return nil, err
		}
		meeting, err := avomaRequiredObject(payload, "Avoma meeting")
		if err != nil {
			return nil, err
		}
		return map[string]any{"meeting": meeting}, nil
	case "avoma.get_meeting_insights":
		meetingUUID, err := providers.ProviderInputString(req.Input, "meetingUuid")
		if err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, secret, "/v1/meetings/"+providers.JSEncode(meetingUUID)+"/insights/", nil)
		if err != nil {
			return nil, err
		}
		insights, err := avomaRequiredObject(payload, "Avoma meeting insights")
		if err != nil {
			return nil, err
		}
		return map[string]any{"insights": insights}, nil
	case "avoma.list_transcriptions":
		query, err := avomaDateRangeQuery(req.Input)
		if err != nil {
			return nil, err
		}
		if err := avomaTranscriptionFilters(query, req.Input); err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, secret, "/v1/transcriptions/", query)
		if err != nil {
			return nil, err
		}
		return avomaPaginated(payload, "transcriptions")
	case "avoma.get_transcription":
		transcriptionUUID, err := providers.ProviderInputString(req.Input, "transcriptionUuid")
		if err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, secret, "/v1/transcriptions/"+providers.JSEncode(transcriptionUUID)+"/", nil)
		if err != nil {
			return nil, err
		}
		transcription, err := avomaRequiredObject(payload, "Avoma transcription")
		if err != nil {
			return nil, err
		}
		return map[string]any{"transcription": transcription}, nil
	case "avoma.get_recording_for_meeting":
		meetingUUID, err := providers.ProviderInputString(req.Input, "meetingUuid")
		if err != nil {
			return nil, err
		}
		payload, status, err := e.request(ctx, auth, secret, "/v1/recordings/", url.Values{"meeting_uuid": {meetingUUID}})
		if err != nil {
			return nil, err
		}
		recording, err := avomaRequiredObject(payload, "Avoma recording")
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": status, "recording": recording}, nil
	case "avoma.get_recording":
		recordingUUID, err := providers.ProviderInputString(req.Input, "recordingUuid")
		if err != nil {
			return nil, err
		}
		payload, status, err := e.request(ctx, auth, secret, "/v1/recordings/"+providers.JSEncode(recordingUUID)+"/", nil)
		if err != nil {
			return nil, err
		}
		recording, err := avomaRequiredObject(payload, "Avoma recording")
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": status, "recording": recording}, nil
	case "avoma.list_users":
		payload, _, err := e.request(ctx, auth, secret, "/v1/users/", nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Avoma users response must be an array.")
		}
		users := make([]any, 0, len(items))
		for _, item := range items {
			user, err := avomaRequiredObject(item, "Avoma user")
			if err != nil {
				return nil, err
			}
			users = append(users, user)
		}
		return map[string]any{"users": users}, nil
	case "avoma.get_user":
		userUUID, err := providers.ProviderInputString(req.Input, "userUuid")
		if err != nil {
			return nil, err
		}
		payload, _, err := e.request(ctx, auth, secret, "/v1/users/"+providers.JSEncode(userUUID)+"/", nil)
		if err != nil {
			return nil, err
		}
		user, err := avomaRequiredObject(payload, "Avoma user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *avomaExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (any, int, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		err = providers.ProviderRedactError(err, secret)
		return nil, 0, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := avomaPayload(raw)
	if status < 200 || status >= 300 {
		message := avomaErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Avoma request failed"
		}
		message = providers.ProviderRedactKey(message, secret)
		message = providers.ProviderRedactKey(message, auth.HeaderValue)
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			return nil, status, providers.ProviderStatusError(http.StatusBadRequest, message)
		}
		return nil, status, providers.ProviderStatusError(status, message)
	}

	return payload, status, nil
}

func avomaPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}

	return value
}

func avomaErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"detail", "message", "error"} {
		value := record[key]
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	for _, value := range record {
		items, ok := value.([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func avomaRequiredObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response must be an object.", label)
	}

	return record, nil
}

func avomaPaginated(payload any, itemField string) (map[string]any, error) {
	record, err := avomaRequiredObject(payload, "Avoma paginated")
	if err != nil {
		return nil, err
	}
	results, ok := record["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Avoma paginated response results must be an array.")
	}
	count, ok := record["count"].(float64)
	if !ok || count != float64(int64(count)) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Avoma response field count must be an integer.")
	}
	next, err := avomaNullableString(record["next"], "next")
	if err != nil {
		return nil, err
	}
	previous, err := avomaNullableString(record["previous"], "previous")
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(results))
	for _, item := range results {
		object, err := avomaRequiredObject(item, "Avoma "+itemField+" item")
		if err != nil {
			return nil, err
		}
		items = append(items, object)
	}

	return map[string]any{
		"count":    int64(count),
		"next":     next,
		"previous": previous,
		itemField:  items,
	}, nil
}

func avomaNullableString(value any, field string) (any, error) {
	if value == nil {
		return nil, nil
	}
	if text, ok := value.(string); ok {
		return text, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Avoma response field %s must be a string or null.", field)
}

func avomaDateRangeQuery(input map[string]any) (url.Values, error) {
	from, err := providers.ProviderInputString(input, "fromDate")
	if err != nil {
		return nil, err
	}
	to, err := providers.ProviderInputString(input, "toDate")
	if err != nil {
		return nil, err
	}

	return url.Values{"from_date": {from}, "to_date": {to}}, nil
}

func avomaMeetingFilters(query url.Values, input map[string]any) error {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	if duration, ok, err := providers.ProviderOptionalNumber(input, "recordingDurationGte"); err != nil {
		return err
	} else if ok {
		query.Set("recording_duration__gte", strconv.FormatFloat(duration, 'f', -1, 64))
	}
	avomaSetBool(query, "is_call", input, "isCall")
	avomaSetBool(query, "is_internal", input, "isInternal")
	avomaSetCSV(query, "attendee_emails", input, "attendeeEmails")
	avomaSetCSV(query, "crm_account_ids", input, "crmAccountIds")
	avomaSetCSV(query, "crm_opportunity_ids", input, "crmOpportunityIds")
	avomaSetCSV(query, "crm_contact_ids", input, "crmContactIds")
	avomaSetCSV(query, "crm_lead_ids", input, "crmLeadIds")
	avomaSetBool(query, "include_crm_associations", input, "includeCrmAssociations")
	if order := providers.ProviderOptionalString(input, "order"); strings.TrimSpace(order) != "" {
		query.Set("o", strings.TrimSpace(order))
	}

	return nil
}

func avomaTranscriptionFilters(query url.Values, input map[string]any) error {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	avomaSetCSV(query, "attendee_emails", input, "attendeeEmails")
	avomaSetCSV(query, "crm_account_ids", input, "crmAccountIds")
	avomaSetCSV(query, "crm_opportunity_ids", input, "crmOpportunityIds")
	avomaSetCSV(query, "crm_contact_ids", input, "crmContactIds")
	avomaSetCSV(query, "crm_lead_ids", input, "crmLeadIds")

	return nil
}

func avomaSetBool(query url.Values, name string, input map[string]any, field string) {
	if value, ok := input[field].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}

func avomaSetCSV(query url.Values, name string, input map[string]any, field string) {
	items, ok := input[field].([]any)
	if !ok {
		return
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text := strings.TrimSpace(providers.ProviderStringValue(item))
		if text != "" {
			values = append(values, text)
		}
	}
	if len(values) > 0 {
		query.Set(name, strings.Join(values, ","))
	}
}

type avomaProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAvomaProxy() *avomaProxy {
	return &avomaProxy{baseURL: avomaAPIBaseURL, forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey))
		},
	}}
}

// Proxy forwards caller requests to the Avoma API with HTTP Basic auth.
func (p *avomaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Avoma")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Avoma Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
