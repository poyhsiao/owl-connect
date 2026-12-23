package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const callrailBaseURL = "https://api.callrail.com"

// callrailExecutor implements the CallRail account, company, call and form
// submission read actions.
type callrailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCallrailExecutor() *callrailExecutor {
	return &callrailExecutor{client: http.DefaultClient, baseURL: callrailBaseURL}
}

func (e *callrailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "callrail.list_accounts", "callrail.list_companies", "callrail.list_calls",
		"callrail.get_call", "callrail.list_form_submissions", "callrail.get_form_submission":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CallRail", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Authorization": callrailToken(auth.HeaderValue)}
	input := req.Input

	switch req.ActionID {
	case "callrail.list_accounts":
		query := url.Values{}
		if err := callrailPagination(query, input); err != nil {
			return nil, err
		}
		if value, ok := input["hipaaAccount"].(bool); ok {
			query.Set("hipaa_account", strconv.FormatBool(value))
		}
		payload, err := e.request(ctx, secret, "/v3/a.json", query, headers)
		if err != nil {
			return nil, err
		}
		return callrailAccountsPayload(payload), nil

	case "callrail.list_companies":
		accountID, err := providers.ProviderInputString(input, "accountId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := callrailPagination(query, input); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, secret, "/v3/a/"+providers.JSEncode(accountID)+"/companies.json", query, headers)
		if err != nil {
			return nil, err
		}
		return callrailCompaniesPayload(payload), nil

	case "callrail.list_calls":
		accountID, err := providers.ProviderInputString(input, "accountId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := callrailPagination(query, input); err != nil {
			return nil, err
		}
		callrailFieldsQuery(query, input)
		for _, name := range []string{"companyId", "trackerId", "startDate", "endDate"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(map[string]string{
					"companyId": "company_id", "trackerId": "tracker_id",
					"startDate": "start_date", "endDate": "end_date",
				}[name], value)
			}
		}
		if value, ok := input["relativePagination"].(bool); ok {
			query.Set("relative_pagination", strconv.FormatBool(value))
		}
		payload, err := e.request(ctx, secret, "/v3/a/"+providers.JSEncode(accountID)+"/calls.json", query, headers)
		if err != nil {
			return nil, err
		}
		return callrailCallsPayload(payload), nil

	case "callrail.get_call":
		accountID, err := providers.ProviderInputString(input, "accountId")
		if err != nil {
			return nil, err
		}
		callID, err := providers.ProviderInputString(input, "callId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		callrailFieldsQuery(query, input)
		payload, err := e.request(ctx, secret,
			"/v3/a/"+providers.JSEncode(accountID)+"/calls/"+providers.JSEncode(callID)+".json", query, headers)
		if err != nil {
			return nil, err
		}
		record := callrailRecord(payload)

		return map[string]any{"call": callrailCall(record), "raw": record}, nil

	case "callrail.list_form_submissions":
		accountID, err := providers.ProviderInputString(input, "accountId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if err := callrailPagination(query, input); err != nil {
			return nil, err
		}
		callrailFieldsQuery(query, input)
		for _, name := range []string{"companyId", "startDate", "endDate"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(map[string]string{
					"companyId": "company_id", "startDate": "start_date", "endDate": "end_date",
				}[name], value)
			}
		}
		payload, err := e.request(ctx, secret,
			"/v3/a/"+providers.JSEncode(accountID)+"/form_submissions.json", query, headers)
		if err != nil {
			return nil, err
		}
		return callrailFormSubmissionsPayload(payload), nil

	default: // callrail.get_form_submission
		accountID, err := providers.ProviderInputString(input, "accountId")
		if err != nil {
			return nil, err
		}
		submissionID, err := providers.ProviderInputString(input, "formSubmissionId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, secret,
			"/v3/a/"+providers.JSEncode(accountID)+"/form_submissions/"+providers.JSEncode(submissionID)+".json",
			nil, headers)
		if err != nil {
			return nil, err
		}
		record := callrailRecord(payload)

		return map[string]any{"formSubmission": callrailFormSubmission(record), "raw": record}, nil
	}
}

func (e *callrailExecutor) request(
	ctx context.Context, secret, path string, query url.Values, headers map[string]string,
) (any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, callrailStatusError(status, providers.ProviderRedactKey(callrailErrorMessage(payload), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func callrailToken(apiKey string) string {
	return `Token token="` + apiKey + `"`
}

func callrailPagination(query url.Values, input map[string]any) error {
	for _, name := range []string{"page", "perPage"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return err
		}
		if ok {
			query.Set(map[string]string{"page": "page", "perPage": "per_page"}[name], strconv.Itoa(value))
		}
	}

	return nil
}

func callrailFieldsQuery(query url.Values, input map[string]any) {
	if fields := callrailStringList(input["fields"]); len(fields) > 0 {
		query.Set("fields", strings.Join(fields, ","))
	}
}

func callrailStringList(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, providers.ProviderStringValue(item))
		}
		return out
	case []string:
		return items
	default:
		return nil
	}
}

func callrailRecord(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func callrailObjectArray(record map[string]any, key string) []map[string]any {
	items, ok := record[key].([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, callrailRecord(item))
	}

	return out
}

func callrailPaginationInfo(record map[string]any) map[string]any {
	return map[string]any{
		"page":         callrailNullableInteger(record["page"]),
		"perPage":      callrailNullableInteger(record["per_page"]),
		"totalPages":   callrailNullableInteger(record["total_pages"]),
		"totalRecords": callrailNullableInteger(record["total_records"]),
		"hasNextPage":  callrailNullableBoolean(record["has_next_page"]),
		"nextPageUrl":  callrailNullableString(record["next_page"]),
	}
}

func callrailAccountsPayload(payload any) map[string]any {
	record := callrailRecord(payload)
	out := callrailPaginationInfo(record)
	accounts := make([]any, 0)
	for _, item := range callrailObjectArray(record, "accounts") {
		accounts = append(accounts, callrailAccount(item))
	}
	out["accounts"] = accounts
	out["raw"] = record

	return out
}

func callrailCompaniesPayload(payload any) map[string]any {
	record := callrailRecord(payload)
	out := callrailPaginationInfo(record)
	companies := make([]any, 0)
	for _, item := range callrailObjectArray(record, "companies") {
		companies = append(companies, callrailCompany(item))
	}
	out["companies"] = companies
	out["raw"] = record

	return out
}

func callrailCallsPayload(payload any) map[string]any {
	record := callrailRecord(payload)
	out := callrailPaginationInfo(record)
	calls := make([]any, 0)
	for _, item := range callrailObjectArray(record, "calls") {
		calls = append(calls, callrailCall(item))
	}
	out["calls"] = calls
	out["raw"] = record

	return out
}

func callrailFormSubmissionsPayload(payload any) map[string]any {
	record := callrailRecord(payload)
	out := callrailPaginationInfo(record)
	submissions := make([]any, 0)
	for _, item := range callrailObjectArray(record, "form_submissions") {
		submissions = append(submissions, callrailFormSubmission(item))
	}
	out["formSubmissions"] = submissions
	out["raw"] = record

	return out
}

func callrailAccount(record map[string]any) map[string]any {
	return map[string]any{
		"id":                       callrailNullableString(record["id"]),
		"name":                     callrailNullableString(record["name"]),
		"outboundRecordingEnabled": callrailNullableBoolean(record["outbound_recording_enabled"]),
		"hipaaAccount":             callrailNullableBoolean(record["hipaa_account"]),
		"raw":                      record,
	}
}

func callrailCompany(record map[string]any) map[string]any {
	return map[string]any{
		"id":         callrailNullableString(record["id"]),
		"name":       callrailNullableString(record["name"]),
		"status":     callrailNullableString(record["status"]),
		"timeZone":   callrailNullableString(record["time_zone"]),
		"createdAt":  callrailNullableString(record["created_at"]),
		"disabledAt": callrailNullableString(record["disabled_at"]),
		"raw":        record,
	}
}

func callrailCall(record map[string]any) map[string]any {
	return map[string]any{
		"id":                  callrailNullableString(record["id"]),
		"companyId":           callrailNullableString(record["company_id"]),
		"customerName":        callrailNullableString(record["customer_name"]),
		"customerPhoneNumber": callrailNullableString(record["customer_phone_number"]),
		"trackingPhoneNumber": callrailNullableString(record["tracking_phone_number"]),
		"businessPhoneNumber": callrailNullableString(record["business_phone_number"]),
		"direction":           callrailNullableString(record["direction"]),
		"answered":            callrailNullableBoolean(record["answered"]),
		"duration":            callrailNullableInteger(record["duration"]),
		"startTime":           callrailNullableString(record["start_time"]),
		"source":              callrailNullableString(record["source"]),
		"recording":           callrailNullableString(record["recording"]),
		"raw":                 record,
	}
}

func callrailFormSubmission(record map[string]any) map[string]any {
	var formData map[string]any
	if value, ok := record["form_data"].(map[string]any); ok {
		formData = value
	} else {
		formData = map[string]any{}
	}

	return map[string]any{
		"id":                  callrailNullableString(record["id"]),
		"companyId":           callrailNullableString(record["company_id"]),
		"personId":            callrailNullableString(record["person_id"]),
		"customerName":        callrailNullableString(record["customer_name"]),
		"customerEmail":       callrailNullableString(record["customer_email"]),
		"customerPhoneNumber": callrailNullableString(record["customer_phone_number"]),
		"formUrl":             callrailNullableString(record["form_url"]),
		"landingPageUrl":      callrailNullableString(record["landing_page_url"]),
		"submittedAt":         callrailNullableString(record["submitted_at"]),
		"source":              callrailNullableString(record["source"]),
		"formData":            formData,
		"raw":                 record,
	}
}

func callrailNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func callrailNullableInteger(value any) any {
	switch number := value.(type) {
	case float64:
		if number == float64(int64(number)) {
			return number
		}
	case int:
		return number
	}

	return nil
}

func callrailNullableBoolean(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func callrailErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, name := range []string{"error", "message", "detail"} {
		if text, ok := record[name].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func callrailStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "CallRail request failed with status " + strconv.Itoa(status) + "."
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// callrailProxy forwards caller requests to the CallRail API with the
// connection's API key.
type callrailProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewCallrailProxy() *callrailProxy {
	return &callrailProxy{
		baseURL: callrailBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", callrailToken(apiKey)
			},
		},
	}
}

func (p *callrailProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "CallRail")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The CallRail Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
