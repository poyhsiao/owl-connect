package productivity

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

const (
	autotaskZoneInformationBaseURL = "https://webservices.autotask.net/atservicesrest"
	autotaskAPIVersionPath         = "v1.0"
)

// autotaskCredential is the api_key credential plus the fields Autotask needs
// for its header triple and zone-specific API base.
type autotaskCredential struct {
	Username        string
	Secret          string
	IntegrationCode string
	APIBaseURL      string
}

// autotaskExecutor implements the Autotask zone, query, record and entity
// information actions.
type autotaskExecutor struct {
	client *http.Client
	// baseURL and zoneBaseURL override the credential and zone endpoints; tests set them.
	baseURL     string
	zoneBaseURL string
}

func NewAutotaskExecutor() *autotaskExecutor {
	return &autotaskExecutor{client: http.DefaultClient, zoneBaseURL: autotaskZoneInformationBaseURL}
}

func (e *autotaskExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := autotaskReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "autotask.get_zone_information":
		return e.zoneInformation(ctx, credential.Username)
	case "autotask.query_records":
		entity, err := autotaskEntity(req.Input["entity"])
		if err != nil {
			return nil, err
		}
		body, err := autotaskSearch(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodPost, entity+"/query", body)
		if err != nil {
			return nil, err
		}
		record, err := autotaskRecord(payload, "Autotask query response")
		if err != nil {
			return nil, err
		}
		items := []any{}
		if raw, ok := record["items"].([]any); ok {
			for _, item := range raw {
				if _, ok := item.(map[string]any); !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Autotask query items must be an array of objects")
				}
				items = append(items, item)
			}
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Autotask query items must be an array")
		}
		pageDetails, ok := record["pageDetails"].(map[string]any)
		if !ok {
			pageDetails = map[string]any{}
		}

		return map[string]any{"items": items, "pageDetails": pageDetails, "raw": record}, nil
	case "autotask.get_record":
		entity, err := autotaskEntity(req.Input["entity"])
		if err != nil {
			return nil, err
		}
		id, ok, err := providers.ProviderOptionalInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
		}
		payload, err := e.request(ctx, credential, http.MethodGet, entity+"/"+strconv.Itoa(id), nil)
		if err != nil {
			return nil, err
		}
		record, err := autotaskRecord(payload, "Autotask record response")
		if err != nil {
			return nil, err
		}
		item, ok := record["item"].(map[string]any)
		if !ok {
			item = record
		}

		return map[string]any{"item": item, "raw": record}, nil
	case "autotask.get_entity_information":
		entity, err := autotaskEntity(req.Input["entity"])
		if err != nil {
			return nil, err
		}
		section := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "section"))
		suffix := ""
		switch section {
		case "", "summary":
		case "fields":
			suffix = "/fields"
		case "userDefinedFields":
			suffix = "/userDefinedFields"
		}
		payload, err := e.request(ctx, credential, http.MethodGet, entity+"/entityInformation"+suffix, nil)
		if err != nil {
			return nil, err
		}
		information, err := autotaskRecord(payload, "Autotask entity information response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"information": information, "raw": information}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *autotaskExecutor) zoneInformation(ctx context.Context, username string) (map[string]any, error) {
	base := e.zoneBaseURL
	if base == "" {
		base = autotaskZoneInformationBaseURL
	}
	target, err := url.Parse(autotaskURL(base, "zoneInformation"))
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Autotask request URL is invalid.")
	}
	query := target.Query()
	query.Set("user", username)
	target.RawQuery = query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target.String(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	payload := autotaskPayload(raw)
	if status < 200 || status >= 300 {
		return nil, autotaskStatusError(status, autotaskErrorMessage(payload), true)
	}
	record, err := autotaskRecord(payload, "Autotask zone information")
	if err != nil {
		return nil, err
	}
	rawURL, ok := record["url"].(string)
	if !ok || strings.TrimSpace(rawURL) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	apiBaseURL, message := autotaskParseBaseURL(rawURL)
	if message != "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return map[string]any{
		"apiBaseUrl": apiBaseURL,
		"zoneName":   autotaskNullableString(record["zoneName"]),
		"webUrl":     autotaskNullableString(record["webUrl"]),
		"ci":         autotaskNullableInteger(record["ci"]),
		"raw":        record,
	}, nil
}

func (e *autotaskExecutor) request(ctx context.Context, credential autotaskCredential, method, path string, body any) (any, error) {
	base := credential.APIBaseURL
	if e.baseURL != "" {
		base = e.baseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    autotaskURL(base, path),
		Body:   body,
		Headers: map[string]string{
			"accept":             "application/json",
			"Username":           credential.Username,
			"Secret":             credential.Secret,
			"APIIntegrationcode": credential.IntegrationCode,
		},
	})
	if err != nil {
		return nil, autotaskRedactError(err, credential)
	}
	payload := autotaskPayload(raw)
	if status < 200 || status >= 300 {
		return nil, autotaskStatusError(status, autotaskErrorMessage(payload), false, credential.Secret, credential.IntegrationCode)
	}

	return payload, nil
}

func autotaskReadCredential(credentials string) (autotaskCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return autotaskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Autotask Connection credential is required.")
	}
	var raw struct {
		APIKey          string `json:"apiKey"`
		Secret          string `json:"secret"`
		IntegrationCode string `json:"integrationCode"`
		APIBaseURL      string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return autotaskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Autotask Connection credential must be a JSON object.")
	}
	username := strings.TrimSpace(raw.APIKey)
	if username == "" {
		return autotaskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Autotask Connection credential needs apiKey.")
	}
	secret := strings.TrimSpace(raw.Secret)
	if secret == "" {
		return autotaskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Autotask Connection credential needs secret.")
	}
	integrationCode := strings.TrimSpace(raw.IntegrationCode)
	if integrationCode == "" {
		return autotaskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Autotask Connection credential needs integrationCode.")
	}
	baseURL, message := autotaskParseBaseURL(raw.APIBaseURL)
	if message != "" {
		return autotaskCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Autotask Connection %s", message)
	}

	return autotaskCredential{Username: username, Secret: secret, IntegrationCode: integrationCode, APIBaseURL: baseURL}, nil
}

// autotaskParseBaseURL normalizes an Autotask REST base to its origin plus the
// atservicesrest segment. It returns a message instead of an error so a bad
// credential and a bad zone response can map to different runtime errors.
func autotaskParseBaseURL(value string) (string, string) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", "apiBaseUrl is required."
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", "apiBaseUrl must be a valid URL."
	}
	if parsed.Scheme != "https" {
		return "", "apiBaseUrl must use https."
	}
	if !autotaskOfficialHost(strings.ToLower(parsed.Hostname())) {
		return "", "apiBaseUrl must be an official autotask.net REST API URL."
	}
	segments := make([]string, 0)
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment = strings.TrimSpace(segment); segment != "" {
			segments = append(segments, segment)
		}
	}
	restIndex := -1
	for index, segment := range segments {
		if strings.EqualFold(segment, "atservicesrest") {
			restIndex = index
			break
		}
	}
	if restIndex == -1 {
		return "", "apiBaseUrl must include atservicesrest."
	}

	return parsed.Scheme + "://" + parsed.Host + "/" + strings.Join(segments[:restIndex+1], "/"), ""
}

func autotaskOfficialHost(hostname string) bool {
	return (strings.HasPrefix(hostname, "webservices") && strings.HasSuffix(hostname, ".autotask.net")) ||
		hostname == "prde.autotask.net" || hostname == "pres.autotask.net"
}

func autotaskURL(baseURL, path string) string {
	segments := make([]string, 0)
	for _, segment := range strings.Split(path, "/") {
		if segment = strings.TrimSpace(segment); segment != "" {
			segments = append(segments, url.PathEscape(segment))
		}
	}

	return strings.TrimRight(baseURL, "/") + "/" + autotaskAPIVersionPath + "/" + strings.Join(segments, "/")
}

func autotaskEntity(value any) (string, error) {
	switch value {
	case "Companies", "Contacts", "Tickets":
		return value.(string), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "entity must be Companies, Contacts, or Tickets")
	}
}

func autotaskSearch(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	if value, ok := input["maxRecords"]; ok && value != nil {
		number, ok, err := providers.ProviderOptionalInt(input, "maxRecords")
		if err != nil {
			return nil, err
		}
		if ok {
			body["MaxRecords"] = number
		}
	}
	if value, ok := input["includeFields"]; ok {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "includeFields must be an array")
		}
		fields := make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "includeFields must be an array of strings")
			}
			fields = append(fields, strings.TrimSpace(text))
		}
		body["IncludeFields"] = fields
	}
	if value, present := input["filter"]; !present {
		body["filter"] = []any{map[string]any{"op": "exist", "field": "id"}}
	} else {
		items, ok := value.([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filter must be a non-empty array")
		}
		expressions := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Autotask filter expression must be a JSON object")
			}
			expressions = append(expressions, record)
		}
		body["filter"] = expressions
	}

	return body, nil
}

func autotaskPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func autotaskErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		trimmed := strings.TrimSpace(text)
		if runes := []rune(trimmed); len(runes) > 300 {
			trimmed = string(runes[:300])
		}

		return trimmed
	}
	record, _ := payload.(map[string]any)
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	for _, field := range []string{"error", "message"} {
		if text, ok := autotaskOptionalString(record[field]); ok {
			return text
		}
	}

	return ""
}

func autotaskStatusError(status int, message string, validate bool, secrets ...string) error {
	if strings.TrimSpace(message) == "" {
		message = "Autotask request failed with status " + strconv.Itoa(status)
	}
	for _, secret := range secrets {
		message = providers.ProviderRedactKey(message, secret)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		if validate {
			return contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return providers.ProviderStatusError(status, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func autotaskRedactError(err error, credential autotaskCredential) error {
	err = providers.ProviderRedactError(err, credential.Secret)

	return providers.ProviderRedactError(err, credential.IntegrationCode)
}

func autotaskRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON object", label)
	}

	return record, nil
}

func autotaskNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := autotaskOptionalString(value); ok {
		return text
	}

	return nil
}

func autotaskNullableInteger(value any) any {
	switch typed := value.(type) {
	case nil:
		return nil
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	case int:
		return typed
	}

	return nil
}

func autotaskOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}

	return trimmed, true
}
