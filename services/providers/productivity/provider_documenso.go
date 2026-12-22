package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const documensoBaseURL = "https://app.documenso.com/api/v2"

// DocumensoExecutor implements the Documenso envelope and template reads.
type DocumensoExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDocumensoExecutor() *DocumensoExecutor {
	return &DocumensoExecutor{}
}

func (e *DocumensoExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return documensoBaseURL
}

func (e *DocumensoExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DocumensoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "documenso.list_envelopes", "documenso.get_envelope", "documenso.list_templates", "documenso.get_template":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Documenso", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "documenso.list_envelopes":
		payload, err := e.request(ctx, auth, "/envelope", documensoQuery(req.Input, [][2]string{
			{"query", "query"}, {"page", "page"}, {"perPage", "perPage"}, {"type", "type"}, {"templateId", "templateId"},
			{"source", "source"}, {"status", "status"}, {"folderId", "folderId"}, {"orderByColumn", "orderByColumn"},
			{"orderByDirection", "orderByDirection"},
		}))
		if err != nil {
			return nil, err
		}
		record, err := documensoObject(payload, "Documenso envelope list response must be an object")
		if err != nil {
			return nil, err
		}
		envelopes, err := documensoEnvelopes(record["data"])
		if err != nil {
			return nil, err
		}
		pagination, err := documensoPagination(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"envelopes": envelopes, "pagination": pagination, "raw": record}, nil
	case "documenso.get_envelope":
		envelopeID, err := providers.ProviderInputString(req.Input, "envelopeId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, "/envelope/"+url.PathEscape(strings.TrimSpace(envelopeID)), nil)
		if err != nil {
			return nil, err
		}
		record, err := documensoObject(payload, "Documenso envelope response must be an object")
		if err != nil {
			return nil, err
		}
		envelope, err := documensoEnvelope(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"envelope": envelope, "raw": record}, nil
	case "documenso.list_templates":
		payload, err := e.request(ctx, auth, "/template", documensoQuery(req.Input, [][2]string{
			{"query", "query"}, {"page", "page"}, {"perPage", "perPage"}, {"type", "type"}, {"folderId", "folderId"},
		}))
		if err != nil {
			return nil, err
		}
		record, err := documensoObject(payload, "Documenso template list response must be an object")
		if err != nil {
			return nil, err
		}
		templates, err := documensoTemplates(record["data"])
		if err != nil {
			return nil, err
		}
		pagination, err := documensoPagination(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"templates": templates, "pagination": pagination, "raw": record}, nil
	default:
		templateID, ok, err := providers.ProviderOptionalInt(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "templateId is required")
		}
		payload, err := e.request(ctx, auth, "/template/"+strconv.Itoa(templateID), nil)
		if err != nil {
			return nil, err
		}
		record, err := documensoObject(payload, "Documenso template response must be an object")
		if err != nil {
			return nil, err
		}
		template, err := documensoTemplate(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"template": template, "raw": record}, nil
	}
}

func (e *DocumensoExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := any(map[string]any{})
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Documenso returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := documensoErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Documenso request failed with status %d", status)
		}

		return nil, documensoStatusError(status, message)
	}

	return payload, nil
}

func documensoStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(status, message)
	}
	if status >= 400 && status < 500 {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}

	return providers.ProviderStatusError(status, message)
}

func documensoErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func documensoQuery(input map[string]any, mappings [][2]string) url.Values {
	query := url.Values{}
	for _, mapping := range mappings {
		value := input[mapping[0]]
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			if strings.TrimSpace(typed) == "" {
				continue
			}
			query.Set(mapping[1], typed)
		case int:
			query.Set(mapping[1], strconv.Itoa(typed))
		case float64:
			query.Set(mapping[1], strconv.FormatFloat(typed, 'f', -1, 64))
		}
	}

	return query
}

func documensoObject(value any, message string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record, nil
}

func documensoEnvelopes(data any) ([]any, error) {
	items, _ := data.([]any)
	envelopes := make([]any, 0, len(items))
	for _, item := range items {
		record, err := documensoObject(item, "Documenso envelope response must be an object")
		if err != nil {
			return nil, err
		}
		envelope, err := documensoEnvelope(record)
		if err != nil {
			return nil, err
		}
		envelopes = append(envelopes, envelope)
	}

	return envelopes, nil
}

func documensoTemplates(data any) ([]any, error) {
	items, _ := data.([]any)
	templates := make([]any, 0, len(items))
	for _, item := range items {
		record, err := documensoObject(item, "Documenso template response must be an object")
		if err != nil {
			return nil, err
		}
		template, err := documensoTemplate(record)
		if err != nil {
			return nil, err
		}
		templates = append(templates, template)
	}

	return templates, nil
}

func documensoEnvelope(record map[string]any) (map[string]any, error) {
	envelope := map[string]any{}
	for _, field := range []string{"id", "type", "status", "source", "title", "createdAt", "updatedAt"} {
		value, err := documensoRequiredString(record, field)
		if err != nil {
			return nil, err
		}
		envelope[field] = value
	}
	for _, field := range []string{"externalId", "completedAt", "deletedAt", "folderId"} {
		value, err := documensoNullableString(record, field)
		if err != nil {
			return nil, err
		}
		envelope[field] = value
	}
	templateID, err := documensoNullableInteger(record, "templateId")
	if err != nil {
		return nil, err
	}
	envelope["templateId"] = templateID
	for _, field := range []string{"teamId", "userId"} {
		value, err := documensoRequiredInteger(record, field)
		if err != nil {
			return nil, err
		}
		envelope[field] = value
	}
	envelope["recipientCount"] = documensoArrayLength(record["recipients"])

	return envelope, nil
}

func documensoTemplate(record map[string]any) (map[string]any, error) {
	template := map[string]any{}
	id, err := documensoRequiredInteger(record, "id")
	if err != nil {
		return nil, err
	}
	template["id"] = id
	for _, field := range []string{"envelopeId", "title", "type", "visibility", "createdAt", "updatedAt"} {
		value, err := documensoRequiredString(record, field)
		if err != nil {
			return nil, err
		}
		template[field] = value
	}
	for _, field := range []string{"externalId", "folderId"} {
		value, err := documensoNullableString(record, field)
		if err != nil {
			return nil, err
		}
		template[field] = value
	}
	for _, field := range []string{"teamId", "userId"} {
		value, err := documensoRequiredInteger(record, field)
		if err != nil {
			return nil, err
		}
		template[field] = value
	}
	template["recipientCount"] = documensoArrayLength(record["recipients"])
	template["fieldCount"] = documensoArrayLength(record["fields"])
	directLink, _ := record["directLink"].(map[string]any)
	if enabled, ok := directLink["enabled"].(bool); ok {
		template["directLinkEnabled"] = enabled
	} else {
		template["directLinkEnabled"] = nil
	}

	return template, nil
}

func documensoPagination(record map[string]any) (map[string]any, error) {
	pagination := map[string]any{}
	for _, field := range []string{"count", "currentPage", "perPage", "totalPages"} {
		value, err := documensoRequiredInteger(record, field)
		if err != nil {
			return nil, err
		}
		pagination[field] = value
	}

	return pagination, nil
}

func documensoRequiredString(record map[string]any, key string) (string, error) {
	value, ok := record[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Documenso response missing %s", key)
	}

	return strings.TrimSpace(value), nil
}

func documensoNullableString(record map[string]any, key string) (any, error) {
	value, ok := record[key]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Documenso response missing %s", key)
	}
	if value == nil {
		return nil, nil
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text), nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Documenso response missing %s", key)
}

func documensoRequiredInteger(record map[string]any, key string) (int, error) {
	value, ok := documensoInteger(record[key])
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Documenso response missing %s", key)
	}

	return value, nil
}

func documensoNullableInteger(record map[string]any, key string) (any, error) {
	value, ok := record[key]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Documenso response missing %s", key)
	}
	if value == nil {
		return nil, nil
	}
	number, ok := documensoInteger(value)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Documenso response missing %s", key)
	}

	return number, nil
}

func documensoInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || number != math.Trunc(number) {
		return 0, false
	}

	return int(number), true
}

func documensoArrayLength(value any) int {
	items, _ := value.([]any)

	return len(items)
}
