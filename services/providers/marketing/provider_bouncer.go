package marketing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bouncerBaseURL = "https://api.usebouncer.com"

// bouncerExecutor implements the Bouncer email, domain and batch verification
// actions.
type bouncerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBouncerExecutor() *bouncerExecutor {
	return &bouncerExecutor{client: http.DefaultClient, baseURL: bouncerBaseURL}
}

func (e *bouncerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bouncer.get_credits", "bouncer.verify_email", "bouncer.verify_domain", "bouncer.verify_emails_batch_sync",
		"bouncer.create_batch_request", "bouncer.get_batch_status", "bouncer.finish_batch", "bouncer.get_batch_results",
		"bouncer.delete_batch_request", "bouncer.create_toxicity_list_job", "bouncer.get_toxicity_list_job_status",
		"bouncer.get_toxicity_list_results", "bouncer.delete_toxicity_list_job":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bouncer", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	request := func(method, path string, query url.Values, body string) (any, error) {
		return e.request(ctx, auth, secret, method, path, query, body)
	}

	switch req.ActionID {
	case "bouncer.get_credits":
		payload, err := request(http.MethodGet, "/v1.1/credits", nil, "")
		if err != nil {
			return nil, err
		}
		record, err := bouncerObject(payload, "/v1.1/credits")
		if err != nil {
			return nil, err
		}
		credits, ok := bouncerNonNegativeInteger(record["credits"])
		if !ok {
			return nil, bouncerFieldError("/v1.1/credits", "credits")
		}

		return map[string]any{"credits": credits}, nil
	case "bouncer.verify_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		query := url.Values{"email": {email}, "timeout": {"30"}}
		payload, err := request(http.MethodGet, "/v1.1/email/verify", query, "")
		if err != nil {
			return nil, err
		}

		return bouncerNormalizeVerifyEmail(payload, "/v1.1/email/verify")
	case "bouncer.verify_domain":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		payload, err := request(http.MethodGet, "/v1.1/domain", url.Values{"domain": {domain}}, "")
		if err != nil {
			return nil, err
		}
		record, err := bouncerObject(payload, "/v1.1/domain")
		if err != nil {
			return nil, err
		}
		domainInfo, err := bouncerNormalizeDomainInfo(record["domain"], "/v1.1/domain")
		if err != nil {
			return nil, err
		}
		if domainInfo == nil {
			return nil, bouncerFieldError("/v1.1/domain", "domain")
		}
		dns, err := bouncerNormalizeDNSInfo(record["dns"], "/v1.1/domain")
		if err != nil {
			return nil, err
		}
		if dns == nil {
			return nil, bouncerFieldError("/v1.1/domain", "dns")
		}
		providerName, ok := bouncerOptionalString(record, "provider")
		if !ok {
			return nil, bouncerFieldError("/v1.1/domain", "provider")
		}
		toxic, ok := bouncerParseTriState(record["toxic"])
		if !ok {
			return nil, bouncerFieldError("/v1.1/domain", "toxic")
		}

		return map[string]any{"domain": domainInfo, "dns": dns, "provider": providerName, "toxic": toxic}, nil
	case "bouncer.verify_emails_batch_sync":
		emails, err := bouncerEmailsInput(req.Input)
		if err != nil {
			return nil, err
		}
		body, _ := json.Marshal(emails)
		payload, err := request(http.MethodPost, "/v1.1/email/verify/batch/sync", nil, string(body))
		if err != nil {
			return nil, err
		}
		results, err := bouncerNormalizeVerifyEmailList(payload, "/v1.1/email/verify/batch/sync")
		if err != nil {
			return nil, err
		}

		return map[string]any{"results": results}, nil
	case "bouncer.create_batch_request":
		emails, err := bouncerEmailsInput(req.Input)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(emails))
		for _, email := range emails {
			items = append(items, map[string]any{"email": email})
		}
		body, _ := json.Marshal(items)
		query := url.Values{}
		if callback := providers.ProviderOptionalString(req.Input, "callbackUrl"); callback != "" {
			query.Set("callback", callback)
		}
		payload, err := request(http.MethodPost, "/v1.1/email/verify/batch", query, string(body))
		if err != nil {
			return nil, err
		}
		record, err := bouncerObject(payload, "/v1.1/email/verify/batch")
		if err != nil {
			return nil, err
		}
		batchID, ok := bouncerOptionalString(record, "batchId")
		if !ok {
			return nil, bouncerFieldError("/v1.1/email/verify/batch", "batchId")
		}

		return map[string]any{"batchId": batchID, "created": true}, nil
	case "bouncer.get_batch_status":
		batchID, err := providers.ProviderInputString(req.Input, "batchId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if includeStats, ok := req.Input["includeStats"].(bool); ok && includeStats {
			query.Set("with-stats", "true")
		}
		payload, err := request(http.MethodGet, "/v1.1/email/verify/batch/"+providers.JSEncode(batchID), query, "")
		if err != nil {
			return nil, err
		}

		return bouncerNormalizeBatchStatus(payload, "/v1.1/email/verify/batch")
	case "bouncer.finish_batch":
		batchID, err := providers.ProviderInputString(req.Input, "batchId")
		if err != nil {
			return nil, err
		}
		if _, err := request(http.MethodPost, "/v1.1/email/verify/batch/"+providers.JSEncode(batchID)+"/finish", nil, ""); err != nil {
			return nil, err
		}

		return map[string]any{"batchId": batchID, "finishRequested": true}, nil
	case "bouncer.get_batch_results":
		batchID, err := providers.ProviderInputString(req.Input, "batchId")
		if err != nil {
			return nil, err
		}
		download := providers.ProviderOptionalString(req.Input, "download")
		query := url.Values{}
		if download != "" {
			query.Set("download", download)
		}
		endpoint := "/v1.1/email/verify/batch/" + providers.JSEncode(batchID) + "/download"
		payload, err := request(http.MethodGet, endpoint, query, "")
		if err != nil {
			return nil, err
		}
		results, err := bouncerNormalizeVerifyEmailList(payload, endpoint)
		if err != nil {
			return nil, err
		}
		selected := download
		if selected == "" {
			selected = "all"
		}

		return map[string]any{"batchId": batchID, "download": selected, "results": results}, nil
	case "bouncer.delete_batch_request":
		batchID, err := providers.ProviderInputString(req.Input, "batchId")
		if err != nil {
			return nil, err
		}
		if _, err := request(http.MethodDelete, "/v1.1/email/verify/batch/"+providers.JSEncode(batchID), nil, ""); err != nil {
			return nil, err
		}

		return map[string]any{"batchId": batchID, "deleted": true}, nil
	case "bouncer.create_toxicity_list_job":
		emails, err := bouncerEmailsInput(req.Input)
		if err != nil {
			return nil, err
		}
		body, _ := json.Marshal(emails)
		payload, err := request(http.MethodPost, "/v1/toxicity/list", nil, string(body))
		if err != nil {
			return nil, err
		}

		return bouncerNormalizeToxicityJob(payload, "/v1/toxicity/list")
	case "bouncer.get_toxicity_list_job_status":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		endpoint := "/v1/toxicity/list/" + providers.JSEncode(id)
		payload, err := request(http.MethodGet, endpoint, nil, "")
		if err != nil {
			return nil, err
		}

		return bouncerNormalizeToxicityJob(payload, endpoint)
	case "bouncer.get_toxicity_list_results":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		endpoint := "/v1/toxicity/list/" + providers.JSEncode(id) + "/data"
		payload, err := request(http.MethodGet, endpoint, nil, "")
		if err != nil {
			return nil, err
		}
		results, err := bouncerNormalizeToxicityResults(payload, endpoint)
		if err != nil {
			return nil, err
		}

		return map[string]any{"id": id, "results": results}, nil
	default: // bouncer.delete_toxicity_list_job
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if _, err := request(http.MethodDelete, "/v1/toxicity/list/"+providers.JSEncode(id), nil, ""); err != nil {
			return nil, err
		}

		return map[string]any{"id": id, "deleted": true}, nil
	}
}

func (e *bouncerExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, method, path string,
	query url.Values,
	body string,
) (any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != "" {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		RawBody: body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := bouncerPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, bouncerErrorMessage(payload)), secret)
	}

	return payload, nil
}

func bouncerPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}

	return value
}

func bouncerErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := record["error"].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func bouncerEmailsInput(input map[string]any) ([]string, error) {
	values, ok := input["emails"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "emails must be an array of strings.")
	}
	emails := make([]string, 0, len(values))
	for _, value := range values {
		email, ok := value.(string)
		if !ok || strings.TrimSpace(email) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "emails must be an array of strings.")
		}
		emails = append(emails, email)
	}

	return emails, nil
}

func bouncerFieldError(endpoint, field string) error {
	return contract.Errorf(contract.ErrProviderRequest, "bouncer %s returned invalid %s", endpoint, field)
}

func bouncerObject(payload any, endpoint string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bouncer response for %s was not a JSON object", endpoint)
	}

	return record, nil
}

func bouncerOptionalString(record map[string]any, key string) (string, bool) {
	text, ok := record[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", false
	}

	return strings.TrimSpace(text), true
}

func bouncerInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return 0, false
	}

	return int(number), true
}

func bouncerNonNegativeInteger(value any) (int, bool) {
	number, ok := bouncerInteger(value)

	return number, ok && number >= 0
}

func bouncerParseStatus(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	switch text {
	case "deliverable", "risky", "undeliverable", "unknown":
		return text, true
	default:
		return "", false
	}
}

func bouncerParseTriState(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	switch text {
	case "yes", "no", "unknown":
		return text, true
	default:
		return "", false
	}
}

func bouncerNormalizeVerifyEmail(payload any, endpoint string) (map[string]any, error) {
	record, err := bouncerObject(payload, endpoint)
	if err != nil {
		return nil, err
	}
	email, ok := bouncerOptionalString(record, "email")
	if !ok {
		return nil, bouncerFieldError(endpoint, "email")
	}
	status, ok := bouncerParseStatus(record["status"])
	if !ok {
		return nil, bouncerFieldError(endpoint, "status")
	}
	reason, ok := bouncerOptionalString(record, "reason")
	if !ok {
		return nil, bouncerFieldError(endpoint, "reason")
	}
	score, ok := bouncerInteger(record["score"])
	if !ok {
		return nil, bouncerFieldError(endpoint, "score")
	}
	toxic, ok := bouncerParseTriState(record["toxic"])
	if !ok {
		return nil, bouncerFieldError(endpoint, "toxic")
	}

	result := map[string]any{"email": email, "status": status, "reason": reason, "score": score, "toxic": toxic}
	if domain, err := bouncerNormalizeDomainInfo(record["domain"], endpoint); err != nil {
		return nil, err
	} else if domain != nil {
		result["domain"] = domain
	}
	if account, err := bouncerNormalizeAccountInfo(record["account"], endpoint); err != nil {
		return nil, err
	} else if account != nil {
		result["account"] = account
	}
	if dns, err := bouncerNormalizeDNSInfo(record["dns"], endpoint); err != nil {
		return nil, err
	} else if dns != nil {
		result["dns"] = dns
	}
	if provider, ok := bouncerOptionalString(record, "provider"); ok {
		result["provider"] = provider
	}
	if toxicity, present, err := bouncerNormalizeOptionalToxicity(record["toxicity"], endpoint); err != nil {
		return nil, err
	} else if present {
		result["toxicity"] = toxicity
	}

	return result, nil
}

func bouncerNormalizeVerifyEmailList(payload any, endpoint string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bouncer %s response was not an array", endpoint)
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		normalized, err := bouncerNormalizeVerifyEmail(item, endpoint)
		if err != nil {
			return nil, err
		}
		results = append(results, normalized)
	}

	return results, nil
}

func bouncerNormalizeDomainInfo(value any, endpoint string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	name, ok := bouncerOptionalString(record, "name")
	if !ok {
		return nil, bouncerFieldError(endpoint, "domain.name")
	}
	acceptAll, ok := bouncerParseTriState(record["acceptAll"])
	if !ok {
		return nil, bouncerFieldError(endpoint, "domain.acceptAll")
	}
	disposable, ok := bouncerParseTriState(record["disposable"])
	if !ok {
		return nil, bouncerFieldError(endpoint, "domain.disposable")
	}
	free, ok := bouncerParseTriState(record["free"])
	if !ok {
		return nil, bouncerFieldError(endpoint, "domain.free")
	}

	return map[string]any{"name": name, "acceptAll": acceptAll, "disposable": disposable, "free": free}, nil
}

func bouncerNormalizeAccountInfo(value any, endpoint string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	result := map[string]any{}
	for _, field := range []string{"role", "disabled", "fullMailbox"} {
		state, ok := bouncerParseTriState(record[field])
		if !ok {
			return nil, bouncerFieldError(endpoint, "account."+field)
		}
		result[field] = state
	}

	return result, nil
}

func bouncerNormalizeDNSInfo(value any, endpoint string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	recordType, ok := bouncerOptionalString(record, "type")
	if !ok {
		return nil, bouncerFieldError(endpoint, "dns.type")
	}
	result := map[string]any{"type": recordType}
	if recordValue, ok := bouncerOptionalString(record, "record"); ok {
		result["record"] = recordValue
	}

	return result, nil
}

func bouncerNormalizeOptionalToxicity(value any, endpoint string) (int, bool, error) {
	if value == nil {
		return 0, false, nil
	}
	toxicity, ok := bouncerInteger(value)
	if !ok || toxicity < 0 || toxicity > 5 {
		return 0, false, bouncerFieldError(endpoint, "toxicity")
	}

	return toxicity, true, nil
}

func bouncerNormalizeBatchStatus(payload any, endpoint string) (map[string]any, error) {
	record, err := bouncerObject(payload, endpoint)
	if err != nil {
		return nil, err
	}
	batchID, ok := bouncerOptionalString(record, "batchId")
	if !ok {
		return nil, bouncerFieldError(endpoint, "batchId")
	}
	status, ok := bouncerOptionalString(record, "status")
	if !ok {
		return nil, bouncerFieldError(endpoint, "status")
	}
	result := map[string]any{"batchId": batchID, "status": status}
	for _, field := range []string{"processed", "credits"} {
		if record[field] == nil {
			continue
		}
		value, ok := bouncerNonNegativeInteger(record[field])
		if !ok {
			return nil, bouncerFieldError(endpoint, field)
		}
		result[field] = value
	}
	if statsRecord, ok := record["stats"].(map[string]any); ok {
		stats := map[string]any{}
		for _, field := range []string{"deliverable", "risky", "undeliverable", "unknown"} {
			value, ok := bouncerNonNegativeInteger(statsRecord[field])
			if !ok {
				return nil, bouncerFieldError(endpoint, "stats."+field)
			}
			stats[field] = value
		}
		result["stats"] = stats
	}

	return result, nil
}

func bouncerNormalizeToxicityJob(payload any, endpoint string) (map[string]any, error) {
	record, err := bouncerObject(payload, endpoint)
	if err != nil {
		return nil, err
	}
	id, ok := bouncerOptionalString(record, "id")
	if !ok {
		return nil, bouncerFieldError(endpoint, "id")
	}
	status, ok := bouncerOptionalString(record, "status")
	if !ok {
		return nil, bouncerFieldError(endpoint, "status")
	}
	result := map[string]any{"id": id, "status": status}
	if record["processed"] != nil {
		processed, ok := bouncerNonNegativeInteger(record["processed"])
		if !ok {
			return nil, bouncerFieldError(endpoint, "processed")
		}
		result["processed"] = processed
	}

	return result, nil
}

func bouncerNormalizeToxicityResults(payload any, endpoint string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bouncer %s response was not an array", endpoint)
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		record, err := bouncerObject(item, endpoint)
		if err != nil {
			return nil, err
		}
		email, ok := bouncerOptionalString(record, "email")
		if !ok {
			return nil, bouncerFieldError(endpoint, "email")
		}
		toxicity, ok := bouncerNonNegativeInteger(record["toxicity"])
		if !ok {
			return nil, bouncerFieldError(endpoint, "toxicity")
		}
		results = append(results, map[string]any{"email": email, "toxicity": toxicity})
	}

	return results, nil
}
