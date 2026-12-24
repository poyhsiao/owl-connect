package marketing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const autoboundBaseURL = "https://signals.autobound.ai"

// autoboundExecutor implements the Autobound Signal API actions.
type autoboundExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAutoboundExecutor() *autoboundExecutor {
	return &autoboundExecutor{client: http.DefaultClient, baseURL: autoboundBaseURL}
}

func (e *autoboundExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Autobound", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "autobound.get_account":
		payload, err := e.request(ctx, http.MethodGet, "/v1/account", nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{"account": autoboundNormalizeAccount(payload)}, nil
	case "autobound.list_signal_types":
		query := url.Values{}
		if value, ok := req.Input["includeCounts"].(bool); ok {
			query.Set("include_counts", strconv.FormatBool(value))
		}
		autoboundSetQueryString(query, req.Input, "association", "association")
		autoboundSetQueryString(query, req.Input, "since", "since")
		payload, err := e.request(ctx, http.MethodGet, "/v1/signals/types", query, nil, auth, secret)
		if err != nil {
			return nil, err
		}

		return autoboundNormalizeSignalTypes(payload), nil
	case "autobound.enrich_company":
		identifier, err := autoboundCompanyIdentifier(req.Input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		autoboundSetBodyString(body, "domain", identifier["domain"])
		autoboundSetBodyString(body, "company_name", identifier["companyName"])
		autoboundSetBodyString(body, "linkedin_url", identifier["linkedinUrl"])
		autoboundSetBodySignalTypes(body, req.Input)
		autoboundSetBodyString(body, "detected_after", providers.ProviderOptionalString(req.Input, "detectedAfter"))
		autoboundSetBodyInt(body, "limit", req.Input, "limit")
		payload, err := e.request(ctx, http.MethodPost, "/v1/companies/enrich", nil, body, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"company":       autoboundNormalizeCompany(autoboundRecord(payload["company"])),
			"signals":       autoboundSignalArray(payload["signals"]),
			"signalSummary": autoboundNormalizeSignalSummary(payload["signal_summary"]),
			"coverage":      autoboundNullableRecord(payload["coverage"]),
		}, nil
	case "autobound.search_companies":
		requestedOffset, _, _ := providers.ProviderOptionalInt(req.Input, "offset")
		requestedLimit, hasLimit, _ := providers.ProviderOptionalInt(req.Input, "limit")
		if !hasLimit {
			requestedLimit = 20
		}
		body, err := autoboundSearchBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodPost, "/v1/companies/search", nil, body, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"companies": autoboundCompanySearchResults(payload["companies"]),
			"offset":    autoboundIntOr(payload["offset"], requestedOffset),
			"limit":     autoboundIntOr(payload["limit"], requestedLimit),
			"hasMore":   autoboundBoolOr(payload["has_more"], false),
		}, nil
	case "autobound.enrich_contact":
		identifier, err := autoboundContactIdentifier(req.Input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		autoboundSetBodyString(body, "contact_email", identifier["contactEmail"])
		autoboundSetBodyString(body, "contact_linkedin_url", identifier["contactLinkedinUrl"])
		autoboundSetBodySignalTypes(body, req.Input)
		autoboundSetBodyString(body, "detected_after", providers.ProviderOptionalString(req.Input, "detectedAfter"))
		autoboundSetBodyInt(body, "limit", req.Input, "limit")
		payload, err := e.request(ctx, http.MethodPost, "/v1/contacts/enrich", nil, body, auth, secret)
		if err != nil {
			return nil, err
		}

		result := map[string]any{
			"contact":        autoboundNormalizeContact(autoboundRecord(payload["contact"])),
			"company":        autoboundNormalizeCompany(autoboundRecord(payload["company"])),
			"contactSignals": autoboundSignalArray(payload["contact_signals"]),
			"signalSummary":  autoboundNormalizeSignalSummary(payload["signal_summary"]),
			"total":          nil,
			"coverage":       autoboundNullableRecord(payload["coverage"]),
		}
		if total, ok := autoboundInt(payload["total"]); ok {
			result["total"] = total
		}

		return result, nil
	case "autobound.search_contacts":
		requestedOffset, _, _ := providers.ProviderOptionalInt(req.Input, "offset")
		requestedLimit, hasLimit, _ := providers.ProviderOptionalInt(req.Input, "limit")
		if !hasLimit {
			requestedLimit = 20
		}
		body, err := autoboundSearchBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodPost, "/v1/contacts/search", nil, body, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"contacts": autoboundContactSearchResults(payload["contacts"]),
			"offset":   autoboundIntOr(payload["offset"], requestedOffset),
			"limit":    autoboundIntOr(payload["limit"], requestedLimit),
			"hasMore":  autoboundBoolOr(payload["has_more"], false),
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *autoboundExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (map[string]any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	var callBody any
	if body != nil {
		headers["content-type"] = "application/json"
		callBody = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    callBody,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := any(nil)
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Autobound returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, autoboundStatusError(status, providers.ProviderRedactKey(autoboundMessage(payload), secret))
	}
	record := autoboundRecord(payload)
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Autobound returned a non-object JSON response.")
	}

	return record, nil
}

func autoboundStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Autobound request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func autoboundMessage(payload any) string {
	record := autoboundRecord(payload)
	if record == nil {
		return ""
	}
	for _, field := range []string{"message", "error", "detail", "title"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func autoboundSetQueryString(query url.Values, input map[string]any, field, param string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		query.Set(param, value)
	}
}

func autoboundSetBodyString(body map[string]any, key string, value any) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		body[key] = text
	}
}

func autoboundSetBodyInt(body map[string]any, key string, input map[string]any, field string) {
	if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
		body[key] = value
	}
}

func autoboundSetBodySignalTypes(body map[string]any, input map[string]any) {
	if signalTypes := autoboundOptionalSignalTypes(input["signalTypes"]); len(signalTypes) > 0 {
		body["signal_types"] = signalTypes
	}
}

func autoboundSearchBody(input map[string]any) (map[string]any, error) {
	signalTypes := autoboundOptionalSignalTypes(input["signalTypes"])
	if len(signalTypes) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "signalTypes must contain at least one value")
	}
	body := map[string]any{"signal_types": signalTypes}
	autoboundSetBodyString(body, "signal_subtype", providers.ProviderOptionalString(input, "signalSubtype"))
	autoboundSetBodyString(body, "detected_after", providers.ProviderOptionalString(input, "detectedAfter"))
	autoboundSetBodyString(body, "detected_before", providers.ProviderOptionalString(input, "detectedBefore"))
	autoboundSetBodyInt(body, "limit", input, "limit")
	autoboundSetBodyInt(body, "offset", input, "offset")
	autoboundSetBodyInt(body, "signals_per_entity", input, "signalsPerEntity")

	return body, nil
}

func autoboundCompanyIdentifier(input map[string]any) (map[string]string, error) {
	identifier := map[string]string{}
	for _, field := range []string{"domain", "companyName", "linkedinUrl"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			identifier[field] = value
		}
	}
	if len(identifier) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of domain, companyName, or linkedinUrl.")
	}

	return identifier, nil
}

func autoboundContactIdentifier(input map[string]any) (map[string]string, error) {
	identifier := map[string]string{}
	for _, field := range []string{"contactEmail", "contactLinkedinUrl"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			identifier[field] = value
		}
	}
	if len(identifier) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of contactEmail or contactLinkedinUrl.")
	}

	return identifier, nil
}

func autoboundOptionalSignalTypes(value any) []string {
	items, ok := value.([]any)
	if !ok {
		if texts, ok := value.([]string); ok {
			return texts
		}

		return nil
	}
	signalTypes := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			signalTypes = append(signalTypes, strings.TrimSpace(text))
		}
	}

	return signalTypes
}

func autoboundRecord(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func autoboundNullableRecord(value any) any {
	if record := autoboundRecord(value); record != nil {
		return record
	}

	return nil
}

func autoboundString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func autoboundInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return int(number), true
		}
	case int:
		return number, true
	}

	return 0, false
}

func autoboundIntOr(value any, fallback int) int {
	if number, ok := autoboundInt(value); ok {
		return number
	}

	return fallback
}

func autoboundBoolOr(value any, fallback bool) bool {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return fallback
}

func autoboundNormalizeAccount(payload map[string]any) map[string]any {
	out := map[string]any{"raw": payload}
	if value := autoboundString(payload["customer_id"]); value != "" {
		out["customerId"] = value
	}
	if value := autoboundString(payload["customer_name"]); value != "" {
		out["customerName"] = value
	}
	if value, ok := autoboundInt(payload["rate_limit"]); ok {
		out["rateLimit"] = value
	}
	if value, ok := autoboundInt(payload["credit_balance"]); ok {
		out["creditBalance"] = value
	}

	return out
}

func autoboundNormalizeCompany(payload map[string]any) any {
	if payload == nil {
		return nil
	}
	out := map[string]any{"raw": payload}
	if value := autoboundString(payload["name"]); value != "" {
		out["name"] = value
	}
	if value := autoboundString(payload["domain"]); value != "" {
		out["domain"] = value
	}
	if value := autoboundString(payload["linkedin_url"]); value != "" {
		out["linkedinUrl"] = value
	} else if value := autoboundString(payload["linkedinUrl"]); value != "" {
		out["linkedinUrl"] = value
	}

	return out
}

func autoboundNormalizeContact(payload map[string]any) any {
	if payload == nil {
		return nil
	}
	out := map[string]any{"raw": payload}
	if value := autoboundString(payload["email"]); value != "" {
		out["email"] = value
	}
	if value := autoboundString(payload["linkedin_url"]); value != "" {
		out["linkedinUrl"] = value
	} else if value := autoboundString(payload["linkedinUrl"]); value != "" {
		out["linkedinUrl"] = value
	}
	if value := autoboundString(payload["name"]); value != "" {
		out["name"] = value
	}
	if value := autoboundString(payload["title"]); value != "" {
		out["title"] = value
	}
	if company := autoboundRecord(payload["company"]); company != nil {
		out["company"] = autoboundNormalizeCompany(company)
	}

	return out
}

func autoboundNormalizeSignal(payload map[string]any) map[string]any {
	out := map[string]any{"raw": payload}
	if value := autoboundString(payload["signal_id"]); value != "" {
		out["signalId"] = value
	}
	if value := autoboundString(payload["signal_type"]); value != "" {
		out["signalType"] = value
	}
	if value := autoboundString(payload["signal_subtype"]); value != "" {
		out["signalSubtype"] = value
	}
	if value := autoboundString(payload["signal_name"]); value != "" {
		out["signalName"] = value
	}
	if value := autoboundString(payload["detected_at"]); value != "" {
		out["detectedAt"] = value
	}
	if value := autoboundString(payload["association"]); value != "" {
		out["association"] = value
	}
	out["company"] = autoboundNormalizeCompany(autoboundRecord(payload["company"]))
	out["contact"] = autoboundNormalizeContact(autoboundRecord(payload["contact"]))
	if data := autoboundRecord(payload["data"]); data != nil {
		out["data"] = data
	} else {
		out["data"] = map[string]any{}
	}

	return out
}

func autoboundNormalizeSignalSummary(payload any) any {
	record := autoboundRecord(payload)
	if record == nil {
		return nil
	}
	out := map[string]any{}
	if value, ok := autoboundInt(record["total"]); ok {
		out["total"] = value
	}
	if byType := autoboundRecord(record["by_type"]); byType != nil {
		counts := map[string]any{}
		for key, child := range byType {
			if value, ok := autoboundInt(child); ok {
				counts[key] = value
			}
		}
		out["byType"] = counts
	}

	return out
}

func autoboundNormalizeSignalTypes(payload map[string]any) map[string]any {
	out := map[string]any{"signalTypes": autoboundSignalTypeEntries(payload["signal_types"])}
	if value, ok := autoboundInt(payload["total_signals"]); ok {
		out["totalSignals"] = value
	}
	if value := autoboundString(payload["counted_at"]); value != "" {
		out["countedAt"] = value
	}

	return out
}

func autoboundSignalTypeEntries(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	entries := make([]any, 0, len(items))
	for _, item := range items {
		if entry := autoboundSignalTypeEntry(item); entry != nil {
			entries = append(entries, entry)
		}
	}

	return entries
}

func autoboundSignalTypeEntry(value any) any {
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return map[string]any{"type": trimmed}
		}

		return nil
	}
	record := autoboundRecord(value)
	if record == nil {
		return nil
	}
	signalType := autoboundString(record["type"])
	if signalType == "" {
		return nil
	}
	out := map[string]any{"type": signalType}
	for field, key := range map[string]string{"association": "association", "description": "description", "refresh_cadence": "refreshCadence"} {
		if text := autoboundString(record[field]); text != "" {
			out[key] = text
		}
	}
	for field, key := range map[string]string{"count": "count", "refresh_hours": "refreshHours"} {
		if number, ok := autoboundInt(record[field]); ok {
			out[key] = number
		}
	}

	return out
}

func autoboundSignalArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	signals := make([]any, 0, len(items))
	for _, item := range items {
		if record := autoboundRecord(item); record != nil {
			signals = append(signals, autoboundNormalizeSignal(record))
		}
	}

	return signals
}

func autoboundCompanySearchResults(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		record := autoboundRecord(item)
		if record == nil {
			continue
		}
		result := map[string]any{"raw": record, "signals": autoboundSignalArray(record["signals"])}
		if text := autoboundString(record["name"]); text != "" {
			result["name"] = text
		}
		if text := autoboundString(record["domain"]); text != "" {
			result["domain"] = text
		}
		if text := autoboundString(record["linkedin_url"]); text != "" {
			result["linkedinUrl"] = text
		}
		if number, ok := autoboundInt(record["signal_count"]); ok {
			result["signalCount"] = number
		}
		if text := autoboundString(record["most_recent_signal_at"]); text != "" {
			result["mostRecentSignalAt"] = text
		}
		results = append(results, result)
	}

	return results
}

func autoboundContactSearchResults(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		record := autoboundRecord(item)
		if record == nil {
			continue
		}
		result := map[string]any{
			"raw":     record,
			"signals": autoboundSignalArray(record["signals"]),
			"company": autoboundNormalizeCompany(autoboundRecord(record["company"])),
		}
		if text := autoboundString(record["email"]); text != "" {
			result["email"] = text
		}
		if text := autoboundString(record["linkedin_url"]); text != "" {
			result["linkedinUrl"] = text
		}
		if text := autoboundString(record["name"]); text != "" {
			result["name"] = text
		}
		if text := autoboundString(record["title"]); text != "" {
			result["title"] = text
		}
		if number, ok := autoboundInt(record["signal_count"]); ok {
			result["signalCount"] = number
		}
		if text := autoboundString(record["most_recent_signal_at"]); text != "" {
			result["mostRecentSignalAt"] = text
		}
		results = append(results, result)
	}

	return results
}
