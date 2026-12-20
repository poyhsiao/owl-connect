package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// dataCiteExecutor implements the DataCite JSON:API DOI actions.
type dataCiteExecutor struct {
	client  *http.Client
	baseURL string
}

func newDataCiteExecutor() *dataCiteExecutor {
	return &dataCiteExecutor{client: http.DefaultClient, baseURL: "https://api.datacite.org"}
}

func (e *dataCiteExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "datacite.get_doi":
		return e.getDOI(ctx, req)
	case "datacite.list_dois":
		return e.listDOIs(ctx, req)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *dataCiteExecutor) getDOI(ctx context.Context, req ExecuteRequest) (any, error) {
	doi, err := providerInputString(req.Input, "doi")
	if err != nil {
		return nil, err
	}
	normalized, err := dataCiteNormalizeDOI(doi)
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	if affiliation, ok, err := dataCiteOptionalBool(req.Input, "affiliation"); err != nil {
		return nil, err
	} else if ok {
		params.Set("affiliation", strconv.FormatBool(affiliation))
	}
	if publisher, ok, err := dataCiteOptionalBool(req.Input, "publisher"); err != nil {
		return nil, err
	} else if ok {
		params.Set("publisher", strconv.FormatBool(publisher))
	}

	apiKey, err := dataCiteAPIKey(req.Credentials)
	if err != nil {
		return nil, err
	}

	return e.request(ctx, "/dois/"+url.PathEscape(normalized), params, apiKey)
}

func (e *dataCiteExecutor) listDOIs(ctx context.Context, req ExecuteRequest) (any, error) {
	apiKey, err := dataCiteAPIKey(req.Credentials)
	if err != nil {
		return nil, err
	}

	return e.request(ctx, "/dois", dataCiteListParams(req.Input), apiKey)
}

func (e *dataCiteExecutor) request(ctx context.Context, path string, params url.Values, apiKey string) (map[string]any, error) {
	endpoint := e.baseURL + path
	if encoded := params.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	headers := map[string]string{"accept": "application/vnd.api+json"}
	if apiKey != "" {
		headers["authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: endpoint, Headers: headers})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, dataCiteStatusError(raw, status)
	}

	value, err := providerJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "DataCite returned an invalid payload.")
	}

	return record, nil
}

// dataCiteListParams maps the list_dois filters onto DataCite query names.
// Optional filters of the wrong shape are ignored, matching the upstream
// readOptional* helpers; only the JSON:API cursor keys are paged.
func dataCiteListParams(input map[string]any) url.Values {
	params := url.Values{}
	for _, filter := range []struct{ input, param string }{
		{"query", "query"},
		{"prefix", "prefix"},
		{"clientId", "client-id"},
		{"providerId", "provider-id"},
		{"consortiumId", "consortium-id"},
		{"subject", "subject"},
		{"userId", "user-id"},
		{"affiliationId", "affiliation-id"},
		{"funderId", "funder-id"},
		{"published", "published"},
		{"created", "created"},
		{"registered", "registered"},
		{"sort", "sort"},
		{"pageCursor", "page[cursor]"},
	} {
		dataCiteStringParam(params, filter.param, input[filter.input])
	}
	for _, filter := range []struct{ input, param string }{
		{"resourceTypeIds", "resource-type-id"},
		{"states", "state"},
	} {
		dataCiteStringArrayParam(params, filter.param, input[filter.input])
	}
	for _, filter := range []struct{ input, param string }{
		{"hasCitations", "has-citations"},
		{"hasReferences", "has-references"},
		{"pageNumber", "page[number]"},
		{"pageSize", "page[size]"},
	} {
		dataCiteIntegerParam(params, filter.param, input[filter.input])
	}
	for _, filter := range []struct{ input, param string }{
		{"detail", "detail"},
		{"affiliation", "affiliation"},
		{"publisher", "publisher"},
	} {
		dataCiteBoolParam(params, filter.param, input[filter.input])
	}

	return params
}

func dataCiteStringParam(params url.Values, name string, value any) {
	text, ok := value.(string)
	if !ok {
		return
	}
	if text = strings.TrimSpace(text); text != "" {
		params.Set(name, text)
	}
}

func dataCiteStringArrayParam(params url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprint(item))
	}
	if len(parts) > 0 {
		params.Set(name, strings.Join(parts, ","))
	}
}

func dataCiteIntegerParam(params url.Values, name string, value any) {
	switch number := value.(type) {
	case int:
		params.Set(name, strconv.Itoa(number))
	case float64:
		if number == math.Trunc(number) {
			params.Set(name, strconv.Itoa(int(number)))
		}
	}
}

func dataCiteBoolParam(params url.Values, name string, value any) {
	if flag, ok := value.(bool); ok {
		params.Set(name, strconv.FormatBool(flag))
	}
}

func dataCiteOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, runtimeErr(ErrInvalidInput, "%s must be a boolean.", name)
	}
}

// dataCiteNormalizeDOI trims a DOI and strips a doi.org resolver prefix.
func dataCiteNormalizeDOI(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"https://doi.org/", "http://doi.org/"} {
		if strings.HasPrefix(lower, prefix) {
			decoded, err := url.PathUnescape(trimmed[len(prefix):])
			if err != nil {
				return "", runtimeErr(ErrInvalidInput, "doi contains invalid percent encoding.")
			}

			return decoded, nil
		}
	}

	return trimmed, nil
}

// dataCiteAPIKey parses the optional api_key connection credential. An empty
// credential means the keyless public path.
func dataCiteAPIKey(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}

	var credential struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return "", runtimeErr(ErrCredentialInvalid, "The Connection credential needs an apiKey.")
	}

	return apiKey, nil
}

func dataCiteStatusError(raw []byte, status int) error {
	message := ""
	if value, err := providerJSONValue(raw); err == nil {
		if body, ok := value.(map[string]any); ok {
			if errors, ok := body["errors"].([]any); ok && len(errors) > 0 {
				if first, ok := errors[0].(map[string]any); ok {
					message, _ = first["detail"].(string)
					if message == "" {
						message, _ = first["title"].(string)
					}
				}
			}
			if message == "" {
				message, _ = body["message"].(string)
			}
			if message == "" {
				message, _ = body["error"].(string)
			}
		}
	}
	if message == "" {
		message = fmt.Sprintf("DataCite request failed with status %d", status)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		status = http.StatusBadGateway
	}

	return providerStatusError(status, message)
}
