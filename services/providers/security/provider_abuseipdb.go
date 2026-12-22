package security

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const abuseipdbBaseURL = "https://api.abuseipdb.com/api/v2"

// abuseipdbExecutor implements the AbuseIPDB v2 IP reputation actions.
type abuseipdbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAbuseipdbExecutor() *abuseipdbExecutor {
	return &abuseipdbExecutor{client: http.DefaultClient, baseURL: abuseipdbBaseURL}
}

func (e *abuseipdbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AbuseIPDB", providers.APIKeyHeader("Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "abuseipdb.check_ip":
		return e.checkIP(ctx, auth, req.Input)
	case "abuseipdb.get_reports":
		return e.getReports(ctx, auth, req.Input)
	case "abuseipdb.check_block":
		return e.checkBlock(ctx, auth, req.Input)
	case "abuseipdb.blacklist":
		return e.blacklist(ctx, auth, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *abuseipdbExecutor) checkIP(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	ipAddress, err := abuseipdbInputIPAddress(input, "ipAddress")
	if err != nil {
		return nil, err
	}
	maxAgeInDays, err := abuseipdbOptionalBounds(input, "maxAgeInDays", 1, 365)
	if err != nil {
		return nil, err
	}
	verbose, err := abuseipdbOptionalBool(input, "verbose")
	if err != nil {
		return nil, err
	}

	query := url.Values{"ipAddress": {ipAddress}}
	if maxAgeInDays != nil {
		query.Set("maxAgeInDays", strconv.Itoa(*maxAgeInDays))
	}
	if verbose != nil {
		query.Set("verbose", strconv.FormatBool(*verbose))
	}

	body, err := e.request(ctx, auth, "/check", query)
	if err != nil {
		return nil, err
	}
	data, err := abuseipdbData(body, "check")
	if err != nil {
		return nil, err
	}
	summary, err := abuseipdbIPSummary(data)
	if err != nil {
		return nil, err
	}

	var reports any
	if verbose != nil && *verbose {
		reports, err = abuseipdbReportList(data["reports"])
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{"ip": summary, "reports": reports}, nil
}

func (e *abuseipdbExecutor) getReports(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	ipAddress, err := abuseipdbInputIPAddress(input, "ipAddress")
	if err != nil {
		return nil, err
	}
	maxAgeInDays, err := abuseipdbOptionalBounds(input, "maxAgeInDays", 1, 365)
	if err != nil {
		return nil, err
	}
	page, err := abuseipdbOptionalMin(input, "page", 1)
	if err != nil {
		return nil, err
	}
	perPage, err := abuseipdbOptionalMin(input, "perPage", 1)
	if err != nil {
		return nil, err
	}

	query := url.Values{"ipAddress": {ipAddress}}
	for name, value := range map[string]*int{"maxAgeInDays": maxAgeInDays, "page": page, "perPage": perPage} {
		if value != nil {
			query.Set(name, strconv.Itoa(*value))
		}
	}

	body, err := e.request(ctx, auth, "/reports", query)
	if err != nil {
		return nil, err
	}
	data, err := abuseipdbData(body, "reports")
	if err != nil {
		return nil, err
	}
	reports, err := abuseipdbReportList(data["results"])
	if err != nil {
		return nil, err
	}

	pagination := map[string]any{
		"nextPageUrl":     abuseipdbNullableString(data, "nextPageUrl"),
		"previousPageUrl": abuseipdbNullableString(data, "previousPageUrl"),
	}
	for _, field := range []string{"total", "page", "count", "perPage", "lastPage"} {
		value, err := abuseipdbRequiredInt(data, field)
		if err != nil {
			return nil, err
		}
		pagination[field] = value
	}

	return map[string]any{"reports": reports, "pagination": pagination}, nil
}

func (e *abuseipdbExecutor) checkBlock(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	network, err := abuseipdbInputCIDR(input, "network")
	if err != nil {
		return nil, err
	}
	maxAgeInDays, err := abuseipdbOptionalBounds(input, "maxAgeInDays", 1, 365)
	if err != nil {
		return nil, err
	}

	query := url.Values{"network": {network}}
	if maxAgeInDays != nil {
		query.Set("maxAgeInDays", strconv.Itoa(*maxAgeInDays))
	}

	body, err := e.request(ctx, auth, "/check-block", query)
	if err != nil {
		return nil, err
	}
	data, err := abuseipdbData(body, "check-block")
	if err != nil {
		return nil, err
	}

	block := make(map[string]any, 6)
	for _, field := range []string{"networkAddress", "netmask", "minAddress", "maxAddress", "addressSpaceDesc"} {
		value, err := abuseipdbRequiredString(data, field)
		if err != nil {
			return nil, err
		}
		block[field] = value
	}
	numPossibleHosts, err := abuseipdbRequiredInt(data, "numPossibleHosts")
	if err != nil {
		return nil, err
	}
	block["numPossibleHosts"] = numPossibleHosts

	reported := data["reportedAddress"]
	if reported == nil {
		reported = data["reportedAddresses"]
	}
	reportedAddresses, err := abuseipdbReportedAddressList(reported)
	if err != nil {
		return nil, err
	}

	return map[string]any{"block": block, "reportedAddresses": reportedAddresses}, nil
}

func (e *abuseipdbExecutor) blacklist(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	limit, err := abuseipdbOptionalMin(input, "limit", 1)
	if err != nil {
		return nil, err
	}
	ipVersion, err := abuseipdbOptionalIPVersion(input)
	if err != nil {
		return nil, err
	}
	confidenceMinimum, err := abuseipdbOptionalBounds(input, "confidenceMinimum", 1, 100)
	if err != nil {
		return nil, err
	}
	onlyCountries, err := abuseipdbCountryList(input, "onlyCountries")
	if err != nil {
		return nil, err
	}
	exceptCountries, err := abuseipdbCountryList(input, "exceptCountries")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	for name, value := range map[string]*int{"limit": limit, "ipVersion": ipVersion, "confidenceMinimum": confidenceMinimum} {
		if value != nil {
			query.Set(name, strconv.Itoa(*value))
		}
	}
	if onlyCountries != "" {
		query.Set("onlyCountries", onlyCountries)
	}
	if exceptCountries != "" {
		query.Set("exceptCountries", exceptCountries)
	}

	body, err := e.request(ctx, auth, "/blacklist", query)
	if err != nil {
		return nil, err
	}

	generatedAt := ""
	if meta, ok := body["meta"].(map[string]any); ok {
		generatedAt, _ = meta["generatedAt"].(string)
	}
	if strings.TrimSpace(generatedAt) == "" {
		generatedAt, _ = body["generatedAt"].(string)
	}
	if strings.TrimSpace(generatedAt) == "" {
		generatedAt, _ = body["generated_at"].(string)
	}
	if strings.TrimSpace(generatedAt) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB blacklist response is missing generatedAt.")
	}

	entries, err := abuseipdbBlacklistEntries(body["data"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"entries": entries, "generatedAt": strings.TrimSpace(generatedAt)}, nil
}

func (e *abuseipdbExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (map[string]any, error) {
	endpoint := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	headers := map[string]string{}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	if auth.QueryName != "" {
		encoded := url.Values{auth.QueryName: {auth.QueryValue}}.Encode()
		if strings.Contains(endpoint, "?") {
			endpoint += "&" + encoded
		} else {
			endpoint += "?" + encoded
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, abuseipdbStatusError(status, payload)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB returned a non-object JSON response.")
	}

	return record, nil
}

func abuseipdbStatusError(status int, payload any) error {
	message := abuseipdbErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("AbuseIPDB request failed with status %d.", status)
	}
	if status == http.StatusPaymentRequired && abuseipdbRateLimitLike(message) {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}

	return providers.ProviderStatusError(status, message)
}

func abuseipdbErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	errors, _ := record["errors"].([]any)
	for _, item := range errors {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, field := range []string{"detail", "message", "title"} {
			if text, ok := entry[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func abuseipdbRateLimitLike(message string) bool {
	normalized := strings.ToLower(message)

	return strings.Contains(normalized, "quota") ||
		strings.Contains(normalized, "upgrade") ||
		strings.Contains(normalized, "plan")
}

func abuseipdbInputIPAddress(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if net.ParseIP(value) == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a valid IPv4 or IPv6 address.", field)
	}

	return value, nil
}

func abuseipdbInputCIDR(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if _, _, err := net.ParseCIDR(value); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a valid IPv4 or IPv6 CIDR block.", field)
	}

	return value, nil
}

func abuseipdbOptionalBounds(input map[string]any, field string, minimum, maximum int) (*int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	if value < minimum || value > maximum {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be between %d and %d.", field, minimum, maximum)
	}

	return &value, nil
}

func abuseipdbOptionalMin(input map[string]any, field string, minimum int) (*int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	if value < minimum {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be at least %d.", field, minimum)
	}

	return &value, nil
}

func abuseipdbOptionalBool(input map[string]any, field string) (*bool, error) {
	value, ok := input[field]
	if !ok || value == nil {
		return nil, nil
	}
	boolean, ok := value.(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field)
	}

	return &boolean, nil
}

func abuseipdbOptionalIPVersion(input map[string]any) (*int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "ipVersion")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	if value != 4 && value != 6 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ipVersion must be 4 or 6.")
	}

	return &value, nil
}

// abuseipdbCountryList serializes a country filter as the comma-separated
// query value AbuseIPDB expects.
func abuseipdbCountryList(input map[string]any, field string) (string, error) {
	value, ok := input[field]
	if !ok || value == nil {
		return "", nil
	}

	var items []any
	switch list := value.(type) {
	case []any:
		items = list
	case []string:
		items = make([]any, len(list))
		for index, item := range list {
			items[index] = item
		}
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array of country codes.", field)
	}

	codes := make([]string, 0, len(items))
	for _, item := range items {
		code, ok := item.(string)
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain country code strings.", field)
		}
		code = strings.TrimSpace(code)
		if len(code) != 2 {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s country codes must have two letters.", field)
		}
		codes = append(codes, code)
	}

	return strings.Join(codes, ","), nil
}

func abuseipdbData(body map[string]any, label string) (map[string]any, error) {
	data, ok := body["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB %s response data must be an object.", label)
	}

	return data, nil
}

func abuseipdbIPSummary(record map[string]any) (map[string]any, error) {
	summary := map[string]any{
		"countryCode":    abuseipdbNullableString(record, "countryCode"),
		"usageType":      abuseipdbNullableString(record, "usageType"),
		"isp":            abuseipdbNullableString(record, "isp"),
		"domain":         abuseipdbNullableString(record, "domain"),
		"lastReportedAt": abuseipdbNullableString(record, "lastReportedAt"),
	}
	for _, field := range []string{"ipAddress"} {
		value, err := abuseipdbRequiredString(record, field)
		if err != nil {
			return nil, err
		}
		summary[field] = value
	}
	isPublic, err := abuseipdbRequiredBool(record, "isPublic")
	if err != nil {
		return nil, err
	}
	summary["isPublic"] = isPublic
	for _, field := range []string{"ipVersion", "abuseConfidenceScore", "totalReports", "numDistinctUsers"} {
		value, err := abuseipdbRequiredInt(record, field)
		if err != nil {
			return nil, err
		}
		summary[field] = value
	}
	hostnames, err := abuseipdbStringArray(record["hostnames"], "hostnames")
	if err != nil {
		return nil, err
	}
	summary["hostnames"] = hostnames

	return summary, nil
}

func abuseipdbReportList(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response reports must be an array.")
	}

	reports := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response reports must contain objects.")
		}
		report := map[string]any{
			"reporterCountryCode": abuseipdbNullableString(record, "reporterCountryCode"),
			"reporterCountryName": abuseipdbNullableString(record, "reporterCountryName"),
		}
		for _, field := range []string{"reportedAt", "comment"} {
			value, err := abuseipdbRequiredString(record, field)
			if err != nil {
				return nil, err
			}
			report[field] = value
		}
		categories, err := abuseipdbIntArray(record["categories"], "categories")
		if err != nil {
			return nil, err
		}
		report["categories"] = categories
		reporterID, err := abuseipdbRequiredInt(record, "reporterId")
		if err != nil {
			return nil, err
		}
		report["reporterId"] = reporterID
		reports = append(reports, report)
	}

	return reports, nil
}

func abuseipdbReportedAddressList(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response reportedAddress must be an array.")
	}

	addresses := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response reportedAddress must contain objects.")
		}
		address := map[string]any{
			"mostRecentReport": abuseipdbNullableString(record, "mostRecentReport"),
			"countryCode":      abuseipdbNullableString(record, "countryCode"),
		}
		ipAddress, err := abuseipdbRequiredString(record, "ipAddress")
		if err != nil {
			return nil, err
		}
		address["ipAddress"] = ipAddress
		for _, field := range []string{"numReports", "abuseConfidenceScore"} {
			value, err := abuseipdbRequiredInt(record, field)
			if err != nil {
				return nil, err
			}
			address[field] = value
		}
		addresses = append(addresses, address)
	}

	return addresses, nil
}

func abuseipdbBlacklistEntries(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB blacklist data must be an array.")
	}

	entries := make([]any, 0, len(items))
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB blacklist entries must be objects.")
		}
		entries = append(entries, entry)
	}

	return entries, nil
}

func abuseipdbRequiredString(record map[string]any, field string) (string, error) {
	text, ok := record[field].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response is missing string field: %s.", field)
	}

	return strings.TrimSpace(text), nil
}

// abuseipdbNullableString normalizes an optional string field: absent, null,
// non-string and blank values all become nil.
func abuseipdbNullableString(record map[string]any, field string) any {
	text, ok := record[field].(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return text
}

func abuseipdbRequiredInt(record map[string]any, field string) (int, error) {
	switch number := record[field].(type) {
	case float64:
		if !math.IsNaN(number) && !math.IsInf(number, 0) && number == math.Trunc(number) {
			return int(number), nil
		}
	case int:
		return number, nil
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response is missing integer field: %s.", field)
}

func abuseipdbRequiredBool(record map[string]any, field string) (bool, error) {
	value, ok := record[field].(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response is missing boolean field: %s.", field)
	}

	return value, nil
}

func abuseipdbStringArray(value any, field string) ([]string, error) {
	if value == nil {
		return []string{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response field %s must be an array.", field)
	}

	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response field %s must contain strings.", field)
		}
		out = append(out, strings.TrimSpace(text))
	}

	return out, nil
}

func abuseipdbIntArray(value any, field string) ([]int, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response field %s must be an array.", field)
	}

	out := make([]int, 0, len(items))
	for _, item := range items {
		switch number := item.(type) {
		case float64:
			if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response field %s must contain integers.", field)
			}
			out = append(out, int(number))
		case int:
			out = append(out, number)
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "AbuseIPDB response field %s must contain integers.", field)
		}
	}

	return out, nil
}
