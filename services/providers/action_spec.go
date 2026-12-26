package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
)

// ActionFieldKind describes how an input value is validated and serialized.
type ActionFieldKind int

const (
	ActionString ActionFieldKind = iota
	ActionInt
	ActionPositiveInt
	ActionNumber
	ActionBool
	ActionCSV
	ActionStringSlice
	ActionIntSlice
	ActionObject
	ActionConst
	ActionRaw
	ActionRawString
)

// ActionField maps one input key onto an upstream query or JSON body field.
// An empty Input means Const is sent verbatim.
type ActionField struct {
	Name     string
	Input    string
	Kind     ActionFieldKind
	Const    any
	Required bool
	Enum     []string
}

// ActionSpec declares one provider action's HTTP request. Path placeholders
// use {name} for required strings and {name:int} for required positive integer
// segments; values are URL path-escaped before substitution.
type ActionSpec struct {
	Method       string
	Path         string
	Query        []ActionField
	Body         []ActionField
	Headers      map[string]string
	BodyExcluded []string
	// BodyExtra forwards remaining input keys not named in Path, Query, Body
	// or BodyExcluded into the JSON body.
	BodyExtra bool
	// RawBody sends a verbatim JSON body, taking precedence over Body and Form.
	RawBody string
	// FormBody sends Query and Body fields as application/x-www-form-urlencoded.
	FormBody               bool
	NotFoundAsInvalidInput bool
}

// ExecuteActionSpec validates input against spec, performs the HTTP call and
// returns the decoded JSON response. secret is redacted from upstream errors.
func ExecuteActionSpec(
	ctx context.Context, client *http.Client, baseURL string, spec ActionSpec,
	input map[string]any, headers map[string]string, secret string,
) (any, error) {
	out, _, err := ExecuteActionSpecDetailed(ctx, client, baseURL, spec, input, headers, secret)
	return out, err
}

// ExecuteActionSpecDetailed is ExecuteActionSpec plus the upstream response
// headers, for providers that expose pagination or rate-limit metadata.
func ExecuteActionSpecDetailed(
	ctx context.Context, client *http.Client, baseURL string, spec ActionSpec,
	input map[string]any, headers map[string]string, secret string,
) (any, http.Header, error) {
	if input == nil {
		input = map[string]any{}
	}
	path, reserved, err := renderActionPath(spec.Path, input)
	if err != nil {
		return nil, nil, err
	}
	query := url.Values{}
	form := url.Values{}
	body := map[string]any{}
	for _, field := range append(append([]ActionField{}, spec.Query...), spec.Body...) {
		value, present, err := resolveActionField(field, input)
		if err != nil {
			return nil, nil, err
		}
		if !present {
			continue
		}
		switch {
		case isQueryField(spec.Query, field):
			addActionQuery(query, field, value)
		case spec.FormBody:
			addActionQuery(form, field, value)
		default:
			body[field.Name] = value
		}
	}
	if spec.BodyExtra {
		skip := map[string]bool{}
		for _, name := range reserved {
			skip[name] = true
		}
		for _, field := range spec.Query {
			skip[field.Input] = true
		}
		for _, field := range spec.Body {
			skip[field.Input] = true
		}
		for _, name := range spec.BodyExcluded {
			skip[name] = true
		}
		for name, value := range input {
			if !skip[name] && value != nil {
				body[name] = value
			}
		}
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	requestHeaders := map[string]string{}
	for name, value := range headers {
		requestHeaders[name] = value
	}
	for name, value := range spec.Headers {
		requestHeaders[name] = value
	}
	var payload any
	if len(body) > 0 {
		payload = body
	}
	var formValues url.Values
	if spec.FormBody {
		formValues = form
	}
	responseHeader := http.Header{}
	raw, status, err := DoProviderCall(ctx, client, ProviderCall{
		Method:         spec.Method,
		URL:            target,
		Body:           payload,
		RawBody:        spec.RawBody,
		Form:           formValues,
		Headers:        requestHeaders,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, nil, ProviderRedactError(err, secret)
	}
	decoded, decodeErr := ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := ProviderRedactKey(ProviderErrorMessage(decoded, fmt.Sprintf("Provider request failed with HTTP %d.", status)), secret)
		if spec.NotFoundAsInvalidInput && status == http.StatusNotFound {
			return nil, responseHeader, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, responseHeader, ProviderStatusError(status, message)
	}
	if decodeErr != nil {
		return nil, responseHeader, decodeErr
	}

	return decoded, responseHeader, nil
}

func isQueryField(query []ActionField, field ActionField) bool {
	for _, q := range query {
		if q.Name == field.Name && q.Input == field.Input {
			return true
		}
	}
	return false
}

func renderActionPath(template string, input map[string]any) (string, []string, error) {
	var out strings.Builder
	reserved := []string{}
	start := 0
	for {
		open := strings.IndexByte(template[start:], '{')
		if open < 0 {
			out.WriteString(template[start:])
			return out.String(), reserved, nil
		}
		open += start
		close := strings.IndexByte(template[open:], '}')
		if close < 0 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "The provider action path is invalid.")
		}
		close += open
		out.WriteString(template[start:open])
		start = close + 1
		placeholder := template[open+1 : close]
		name, modifier, _ := strings.Cut(placeholder, ":")
		reserved = append(reserved, name)
		value, exists := input[name]
		if !exists || value == nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty value.", name)
		}
		switch modifier {
		case "int":
			n, ok := ProviderPositiveInt(value)
			if !ok {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
			}
			out.WriteString(strconv.Itoa(n))
			continue
		case "path":
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
			}
			segments := strings.Split(text, "/")
			for i, segment := range segments {
				if i > 0 {
					out.WriteByte('/')
				}
				out.WriteString(JSEncode(segment))
			}
			continue
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
		}
		out.WriteString(JSEncode(text))
	}
}

func resolveActionField(field ActionField, input map[string]any) (any, bool, error) {
	if field.Input == "" {
		return field.Const, field.Const != nil, nil
	}
	value, exists := input[field.Input]
	if !exists || value == nil {
		if field.Required {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field.Input)
		}
		return nil, false, nil
	}

	var result any
	switch field.Kind {
	case ActionString:
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field.Input)
		}
		result = text
	case ActionInt, ActionPositiveInt:
		n, ok := ProviderInteger(value)
		if !ok || (field.Kind == ActionPositiveInt && n <= 0) {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be %s.", field.Input, map[bool]string{true: "a positive integer", false: "an integer"}[field.Kind == ActionPositiveInt])
		}
		result = n
	case ActionNumber:
		n, ok := value.(float64)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", field.Input)
		}
		result = n
	case ActionBool:
		b, ok := value.(bool)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field.Input)
		}
		result = b
	case ActionCSV:
		items, ok := actionStringItems(value)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", field.Input)
		}
		result = strings.Join(items, ",")
	case ActionStringSlice:
		items, ok := actionStringItems(value)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", field.Input)
		}
		result = items
	case ActionIntSlice:
		values, ok := value.([]any)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of integers.", field.Input)
		}
		items := make([]int, 0, len(values))
		for _, item := range values {
			n, ok := item.(float64)
			if !ok || n != float64(int(n)) {
				return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of integers.", field.Input)
			}
			items = append(items, int(n))
		}
		result = items
	case ActionObject:
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field.Input)
		}
		result = object
	case ActionRawString:
		result = ProviderStringValue(value)
	default:
		result = value
	}
	if len(field.Enum) > 0 {
		text, _ := result.(string)
		allowed := false
		for _, candidate := range field.Enum {
			if text == candidate {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", field.Input, strings.Join(field.Enum, ", "))
		}
	}

	return result, true, nil
}

func actionStringItems(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false
		}
		out = append(out, text)
	}
	return out, true
}

func addActionQuery(query url.Values, field ActionField, value any) {
	switch typed := value.(type) {
	case int:
		query.Set(field.Name, strconv.Itoa(typed))
	case bool:
		query.Set(field.Name, strconv.FormatBool(typed))
	case string:
		query.Set(field.Name, typed)
	case []string:
		for _, item := range typed {
			query.Add(field.Name, item)
		}
	case []int:
		for _, item := range typed {
			query.Add(field.Name, strconv.Itoa(item))
		}
	default:
		raw, err := json.Marshal(typed)
		if err == nil {
			query.Set(field.Name, string(raw))
		}
	}
}

// ProviderPositiveInt converts a JSON number into a positive integer.
func ProviderPositiveInt(value any) (int, bool) {
	n, ok := ProviderInteger(value)
	return n, ok && n > 0
}

// ResolveProviderBaseURL validates a self-hosted provider baseUrl from a
// Connection credential. Private networks require the deployment opt-in.
func ResolveProviderBaseURL(value, label string, allowPrivate bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s baseUrl must be an absolute http(s) URL without credentials.", label)
	}
	if !allowPrivate {
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s baseUrl must use https.", label)
		}
		if err := CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s baseUrl must target a public address.", label)
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return strings.TrimRight(parsed.String(), "/"), nil
}

// ProviderErrorMessage extracts a provider's error message from a decoded
// upstream JSON body, falling back to fallback when none is present.
func ProviderErrorMessage(payload any, fallback string) string {
	switch typed := payload.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return strings.TrimSpace(typed)
		}
	case map[string]any:
		for _, key := range []string{"error_description", "errorDescription", "message", "error", "detail", "title", "description", "statusText", "err"} {
			if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if nested, ok := typed["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if errors, ok := typed["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				if text, ok := first["message"].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}

	return fallback
}
