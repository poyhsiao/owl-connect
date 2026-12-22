package security

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const threatfoxBaseURL = "https://threatfox-api.abuse.ch"

// threatfoxExecutor implements the ThreatFox IOC lookup action.
type threatfoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewThreatfoxExecutor() *threatfoxExecutor {
	return &threatfoxExecutor{client: http.DefaultClient, baseURL: threatfoxBaseURL}
}

func (e *threatfoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "threatfox.lookup_ioc" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "ThreatFox", providers.APIKeyHeader("Auth-Key", ""))
	if err != nil {
		return nil, err
	}
	ioc, err := threatfoxIOC(req.Input["ioc"])
	if err != nil {
		return nil, err
	}
	query := map[string]any{"query": "search_ioc", "search_term": ioc, "exact_match": true}
	if threatfoxIsHash(ioc) {
		query = map[string]any{"query": "search_hash", "hash": ioc}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/api/v1/",
		Body:    query,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		message := strings.TrimSpace(string(raw))
		if len(message) > 200 {
			message = message[:200]
		}
		if message == "" {
			message = fmt.Sprintf("ThreatFox request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ThreatFox returned malformed JSON.")
	}
	record, _ := payload.(map[string]any)
	queryStatus := ""
	if value, ok := record["query_status"].(string); ok {
		queryStatus = strings.TrimSpace(value)
	}
	if queryStatus == "no_result" || queryStatus == "no_results" {
		return map[string]any{"found": false, "query_status": queryStatus}, nil
	}
	if queryStatus != "ok" || record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ThreatFox returned an unexpected query_status: %s.", threatfoxStatusLabel(queryStatus))
	}
	entries, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ThreatFox returned ok without an entry array.")
	}
	normalized := make([]any, 0, len(entries))
	for _, item := range entries {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ThreatFox array item must be an object.")
		}
		value, err := threatfoxNormalizeIOCEntry(entry)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, value)
	}

	return map[string]any{"found": true, "query_status": queryStatus, "entries": normalized}, nil
}

func threatfoxStatusLabel(status string) string {
	if status == "" {
		return "missing"
	}

	return status
}

func threatfoxIOC(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "ioc must be a non-empty indicator of compromise.")
	}
	ioc := strings.TrimSpace(text)
	if ioc == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "ioc must be a non-empty indicator of compromise.")
	}
	if strings.ContainsAny(ioc, " \t\r\n") {
		return "", contract.Errorf(contract.ErrInvalidInput, "ioc must not contain whitespace.")
	}
	if len(ioc) > 2048 {
		return "", contract.Errorf(contract.ErrInvalidInput, "ioc must not exceed 2048 characters.")
	}

	return ioc, nil
}

func threatfoxIsHash(value string) bool {
	if len(value) != 32 && len(value) != 64 {
		return false
	}
	for _, character := range strings.ToLower(value) {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}

	return true
}

func threatfoxNormalizeIOCEntry(record map[string]any) (map[string]any, error) {
	entry := make(map[string]any, len(record)+16)
	for name, value := range record {
		entry[name] = value
	}
	entry["id"] = threatfoxID(record["id"])
	for _, name := range []string{"ioc", "threat_type", "threat_type_desc", "ioc_type", "ioc_type_desc", "malware", "malware_printable", "first_seen", "reporter"} {
		entry[name] = threatfoxTrimmedString(record[name])
	}
	if level, ok := record["confidence_level"].(float64); ok && level == float64(int(level)) {
		entry["confidence_level"] = int(level)
	} else {
		entry["confidence_level"] = 0
	}
	entry["last_seen"] = threatfoxStringOrNull(record["last_seen"])
	entry["reference"] = threatfoxStringOrNull(record["reference"])
	entry["tags"] = threatfoxStringArray(record["tags"])
	samples := []any{}
	if items, ok := record["malware_samples"].([]any); ok {
		samples = make([]any, 0, len(items))
		for _, item := range items {
			sample, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "ThreatFox array item must be an object.")
			}
			samples = append(samples, threatfoxNormalizeMalwareSample(sample))
		}
	}
	entry["malware_samples"] = samples

	return entry, nil
}

func threatfoxNormalizeMalwareSample(record map[string]any) map[string]any {
	sample := make(map[string]any, len(record)+4)
	for name, value := range record {
		sample[name] = value
	}
	for _, name := range []string{"time_stamp", "md5_hash", "sha256_hash", "malware_bazaar"} {
		sample[name] = threatfoxTrimmedString(record[name])
	}

	return sample
}

func threatfoxID(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return fmt.Sprintf("%d", int64(typed))
	default:
		return ""
	}
}

func threatfoxTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func threatfoxStringOrNull(value any) any {
	if text := threatfoxTrimmedString(value); text != "" {
		return text
	}

	return nil
}

func threatfoxStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return []any{}
		}
		result = append(result, text)
	}

	return result
}
