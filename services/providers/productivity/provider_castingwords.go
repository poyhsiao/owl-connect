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

const castingwordsAPIBaseURL = "https://castingwords.com/store/API4"

var castingwordsServiceTiers = map[string]bool{
	"TRANS14": true,
	"TRANS2":  true,
	"TRANS6":  true,
	"TRANS7":  true,
}

var castingwordsAddons = map[string]bool{
	"DIFFQ2":    true,
	"TSTMP1":    true,
	"VERBATIM1": true,
}

var castingwordsRunningStatuses = map[string]struct{}{
	"Audio Processing":        {},
	"Awaiting Edit":           {},
	"Awaiting Final Approval": {},
	"Billing Processing":      {},
	"Checking Audio Quality":  {},
	"Editing to Word Count":   {},
	"On Hold":                 {},
	"Order Chargeable":        {},
	"Order Processing":        {},
	"Out for edit":            {},
	"Pre-Processing":          {},
	"Processing":              {},
	"Temporary Error":         {},
	"Transcribing":            {},
}

// castingwordsExecutor implements the CastingWords transcription order, status,
// transcript and balance actions.
type castingwordsExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewCastingWordsExecutor() *castingwordsExecutor {
	return &castingwordsExecutor{
		client:              http.DefaultClient,
		baseURL:             castingwordsAPIBaseURL,
		AllowPrivateNetwork: providers.AllowPrivateNetwork(),
	}
}

func (e *castingwordsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "castingwords.submit_transcription",
		"castingwords.get_transcription_status",
		"castingwords.get_transcript",
		"castingwords.get_prepay_balance":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CastingWords", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	output, err := e.run(ctx, req, auth.QueryValue)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return output, nil
}

func (e *castingwordsExecutor) run(ctx context.Context, req contract.ExecuteRequest, apiKey string) (any, error) {
	input := req.Input

	switch req.ActionID {
	case "castingwords.submit_transcription":
		mediaURL, err := e.validateMediaURL(input["mediaUrl"])
		if err != nil {
			return nil, err
		}
		serviceTier, err := providers.ProviderInputString(input, "serviceTier")
		if err != nil {
			return nil, err
		}
		if !castingwordsServiceTiers[serviceTier] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "serviceTier must be a supported transcription SKU.")
		}
		addons, err := castingwordsAddonSKUs(input["addons"])
		if err != nil {
			return nil, err
		}
		speakerNames := castingwordsStringList(input["speakerNames"])
		body := map[string]any{"url": mediaURL}
		if len(addons) > 0 {
			sku := make([]any, 0, len(addons)+1)
			sku = append(sku, serviceTier)
			for _, addon := range addons {
				sku = append(sku, addon)
			}
			body["sku"] = sku
		} else {
			body["sku"] = serviceTier
		}
		if len(speakerNames) > 0 {
			body["names"] = speakerNames
		}
		if notes := strings.TrimSpace(providers.ProviderOptionalString(input, "notes")); notes != "" {
			body["notes"] = notes
		}
		if test, ok := input["test"].(bool); ok && test {
			body["test"] = "1"
		}
		payload, err := e.request(ctx, apiKey, "/order_url", http.MethodPost, nil, body, false, "")
		if err != nil {
			return nil, err
		}
		result, err := castingwordsRecord(payload, "CastingWords order response")
		if err != nil {
			return nil, err
		}
		audiofiles, _ := result["audiofiles"].([]any)
		if len(audiofiles) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CastingWords response is missing audiofiles[0]")
		}
		audiofileID, err := castingwordsPositiveInt(audiofiles[0])
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CastingWords response is missing audiofiles[0]")
		}

		orderID, err := castingwordsIdentifier(result["order"], "order")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"orderId":     orderID,
			"audiofileId": audiofileID,
			"message":     castingwordsNullableString(result["message"]),
			"raw":         result,
		}, nil

	case "castingwords.get_transcription_status":
		audiofileID, err := castingwordsInputPositiveInt(input, "audiofileId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, apiKey, "/audiofile/"+strconv.Itoa(audiofileID), http.MethodGet, nil, nil, false, "")
		if err != nil {
			return nil, err
		}
		result, err := castingwordsRecord(payload, "CastingWords audio file response")
		if err != nil {
			return nil, err
		}
		details, err := castingwordsRecord(result["audiofile"], "CastingWords audiofile")
		if err != nil {
			return nil, err
		}
		providerStatus, ok := details["statename"].(string)
		if !ok || strings.TrimSpace(providerStatus) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CastingWords response is missing audiofile.statename")
		}
		id := audiofileID
		if rawID, ok := details["id"]; ok && rawID != nil {
			parsed, err := castingwordsPositiveInt(rawID)
			if err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "CastingWords response is missing audiofile.id")
			}
			id = parsed
		}
		status, err := castingwordsNormalizeStatus(providerStatus)
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"audiofileId":    id,
			"status":         status,
			"providerStatus": providerStatus,
			"details":        details,
		}, nil

	case "castingwords.get_transcript":
		audiofileID, err := castingwordsInputPositiveInt(input, "audiofileId")
		if err != nil {
			return nil, err
		}
		format := "txt"
		if value, ok := input["format"].(string); ok && value == "html" {
			format = "html"
		}
		query := url.Values{}
		if test, ok := input["test"].(bool); ok && test {
			query.Set("test", "1")
		}
		accept := "text/plain"
		if format == "html" {
			accept = "text/html"
		}
		payload, err := e.request(ctx, apiKey, "/audiofile/"+strconv.Itoa(audiofileID)+"/transcript."+format, http.MethodGet, query, nil, true, accept)
		if err != nil {
			return nil, err
		}

		return map[string]any{"format": format, "transcript": castingwordsText(payload)}, nil

	default: // castingwords.get_prepay_balance
		payload, err := e.request(ctx, apiKey, "/prepay_balance", http.MethodGet, nil, nil, false, "")
		if err != nil {
			return nil, err
		}
		result, err := castingwordsRecord(payload, "CastingWords prepay balance response")
		if err != nil {
			return nil, err
		}

		balance, err := castingwordsIdentifier(result["balance"], "balance")
		if err != nil {
			return nil, err
		}

		return map[string]any{
			"balance": balance,
			"raw":     result,
		}, nil
	}
}

func (e *castingwordsExecutor) request(
	ctx context.Context,
	apiKey, path, method string,
	query url.Values,
	body map[string]any,
	textResponse bool,
	accept string,
) (any, error) {
	base := e.baseURL
	if strings.TrimSpace(base) == "" {
		base = castingwordsAPIBaseURL
	}
	requestURL := strings.TrimRight(base, "/") + path
	queryParams := url.Values{}
	for key, values := range query {
		queryParams[key] = values
	}
	if method == http.MethodGet {
		queryParams.Set("api_key", apiKey)
	}
	if encoded := queryParams.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}

	var payloadBody any
	if method == http.MethodPost {
		payload := make(map[string]any, len(body)+1)
		for key, value := range body {
			payload[key] = value
		}
		payload["api_key"] = apiKey
		payloadBody = payload
	}
	headers := map[string]string{}
	if accept != "" {
		headers["accept"] = accept
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Body:    payloadBody,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}

	text := string(raw)
	payload := castingwordsPayload(text)
	if status < 200 || status >= 300 {
		message := castingwordsErrorMessage(payload)
		if message == "" {
			message = "CastingWords request failed with status " + strconv.Itoa(status)
		}
		switch status {
		case http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(status, message)
		case http.StatusBadRequest:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}
	if textResponse {
		return text, nil
	}
	if payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CastingWords returned an empty response")
	}

	return payload, nil
}

func castingwordsPayload(text string) any {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}

	return payload
}

func castingwordsErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"message", "error", "error_message"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func castingwordsRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is invalid", label)
	}

	return record, nil
}

func castingwordsIdentifier(value any, field string) (string, error) {
	switch typed := value.(type) {
	case string:
		if text := strings.TrimSpace(typed); text != "" {
			return text, nil
		}
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(typed), nil
	case json.Number:
		return typed.String(), nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "CastingWords response is missing %s", field)
}

func castingwordsPositiveInt(value any) (int, error) {
	switch typed := value.(type) {
	case int:
		if typed > 0 {
			return typed, nil
		}
	case float64:
		if typed == float64(int(typed)) && typed > 0 {
			return int(typed), nil
		}
	case json.Number:
		if parsed, err := typed.Int64(); err == nil && parsed > 0 {
			return int(parsed), nil
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil && parsed > 0 {
			return parsed, nil
		}
	}

	return 0, fmt.Errorf("not a positive integer")
}

// validateMediaURL ensures CastingWords only fetches public http(s) media on
// behalf of callers, never caller-controlled internal or non-HTTP targets.
func (e *castingwordsExecutor) validateMediaURL(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "mediaUrl must be a non-empty string.")
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "mediaUrl must be an absolute http(s) URL without credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "mediaUrl must not target a private address.")
		}
	}

	return parsed.String(), nil
}

func castingwordsAddonSKUs(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "addons must be a non-empty array of supported SKUs.")
	}
	addons := make([]string, 0, len(items))
	for _, item := range items {
		sku, ok := item.(string)
		if !ok || !castingwordsAddons[sku] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "addons contains an unsupported SKU.")
		}
		addons = append(addons, sku)
	}

	return addons, nil
}

func castingwordsInputPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func castingwordsStringList(value any) []string {
	items, _ := value.([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}

	return result
}

func castingwordsNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func castingwordsText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}

	return fmt.Sprint(value)
}

func castingwordsNormalizeStatus(providerStatus string) (string, error) {
	switch providerStatus {
	case "Delivered":
		return "succeeded", nil
	case "Order Cancelled":
		return "cancelled", nil
	case "Refunded":
		return "refunded", nil
	case "Error", "Technical Difficulty":
		return "failed", nil
	}
	if _, ok := castingwordsRunningStatuses[providerStatus]; ok {
		return "running", nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "CastingWords returned an unknown transcription status: %s", providerStatus)
}
