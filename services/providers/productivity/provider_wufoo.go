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

const wufooAPIBaseURL = "https://{subdomain}.wufoo.com/api/v3"

type wufooExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWufooExecutor() *wufooExecutor {
	return &wufooExecutor{client: http.DefaultClient, baseURL: wufooAPIBaseURL}
}

func (e *wufooExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		providers.APIKeyCredential
		Values   map[string]string `json:"values"`
		Metadata map[string]string `json:"metadata"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wufoo Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wufoo Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wufoo Connection credential needs an apiKey.")
	}
	subdomain := strings.TrimSpace(credential.Values["subdomain"])
	if subdomain == "" {
		subdomain = strings.TrimSpace(credential.Metadata["subdomain"])
	}
	subdomain, err := wufooNormalizeSubdomain(subdomain)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query, form, err := wufooRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}

	base := strings.ReplaceAll(e.baseURL, "{subdomain}", subdomain)
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Wufoo", providers.APIKeyBasic(":footastic"))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": auth.HeaderValue,
	}
	call := providers.ProviderCall{Method: http.MethodGet, URL: target, Headers: headers}
	if form != nil {
		call.Method = http.MethodPost
		call.Form = form
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "Text", "ErrorText")
		if message == "" {
			message = "Wufoo request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Wufoo returned invalid JSON."), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Wufoo returned an invalid response."), secret)
	}
	return wufooOutput(req.ActionID, record, input)
}

func wufooNormalizeSubdomain(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "subdomain is required in the Wufoo Connection credential.")
	}
	if strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://") {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "subdomain must be a Wufoo subdomain or URL.")
		}
		value = parsed.Hostname()
	}
	value = strings.TrimSuffix(value, ".wufoo.com")
	if len(value) == 0 || len(value) > 63 || value[0] == '-' || value[len(value)-1] == '-' {
		return "", contract.Errorf(contract.ErrInvalidInput, "subdomain must be a valid Wufoo subdomain.")
	}
	for _, char := range value {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
			return "", contract.Errorf(contract.ErrInvalidInput, "subdomain must be a valid Wufoo subdomain.")
		}
	}
	return value, nil
}

func wufooRoute(action string, input map[string]any) (string, url.Values, url.Values, error) {
	query := url.Values{}
	switch action {
	case "wufoo.list_forms":
		wufooQueryBool(query, input, "includeTodayCount", "includeTodayCount")
		wufooQueryInt(query, input, "page", "page")
		wufooQueryInt(query, input, "limit", "limit")
		return "/forms.json", query, nil, nil
	case "wufoo.get_form", "wufoo.list_form_fields", "wufoo.list_entries", "wufoo.count_entries", "wufoo.submit_entry":
		formIdentifier, err := providers.ProviderInputString(input, "formIdentifier")
		if err != nil {
			return "", nil, nil, err
		}
		segment := providers.JSEncode(formIdentifier)
		switch action {
		case "wufoo.get_form":
			wufooQueryBool(query, input, "includeTodayCount", "includeTodayCount")
			return "/forms/" + segment + ".json", query, nil, nil
		case "wufoo.list_form_fields":
			wufooQueryBool(query, input, "includeSystemFields", "system")
			return "/forms/" + segment + "/fields.json", query, nil, nil
		case "wufoo.list_entries":
			wufooQueryBool(query, input, "includeSystemFields", "system")
			wufooQueryInt(query, input, "pageStart", "pageStart")
			wufooQueryInt(query, input, "pageSize", "pageSize")
			if sort := providers.ProviderOptionalString(input, "sortFieldId"); sort != "" {
				query.Set("sort", sort)
			}
			if direction := providers.ProviderOptionalString(input, "sortDirection"); direction != "" {
				query.Set("sortDirection", direction)
			}
			if err := wufooAppendFilters(query, input); err != nil {
				return "", nil, nil, err
			}
			return "/forms/" + segment + "/entries.json", query, nil, nil
		case "wufoo.count_entries":
			if err := wufooAppendFilters(query, input); err != nil {
				return "", nil, nil, err
			}
			return "/forms/" + segment + "/entries/count.json", query, nil, nil
		case "wufoo.submit_entry":
			fields, ok := input["fields"].(map[string]any)
			if !ok || len(fields) == 0 {
				return "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "fields must be a non-empty object.")
			}
			form := url.Values{}
			for key, value := range fields {
				text, ok := value.(string)
				if !ok {
					return "", nil, nil, contract.Errorf(contract.ErrInvalidInput, "fields.%s must be a string.", key)
				}
				form.Set(key, text)
			}
			return "/forms/" + segment + "/entries.json", query, form, nil
		}
	}
	return "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func wufooAppendFilters(query url.Values, input map[string]any) error {
	filters, ok := input["filters"].([]any)
	if !ok || len(filters) == 0 {
		return nil
	}
	for index, raw := range filters {
		filter, ok := raw.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "filters.%d must be an object.", index)
		}
		fieldID, err := providers.ProviderInputString(filter, "fieldId")
		if err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "filters.%d.fieldId is required.", index)
		}
		operator, err := providers.ProviderInputString(filter, "operator")
		if err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "filters.%d.operator is required.", index)
		}
		value, ok := filter["value"].(string)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "filters.%d.value must be a string.", index)
		}
		query.Set("Filter"+strconv.Itoa(index+1), fieldID+" "+operator+" "+value)
	}
	match := providers.ProviderOptionalString(input, "match")
	if match == "" {
		match = "AND"
	}
	query.Set("match", match)
	return nil
}

func wufooQueryBool(query url.Values, input map[string]any, field, key string) {
	if value, ok := input[field]; ok && value != nil {
		query.Set(key, providers.ProviderStringValue(value))
	}
}

func wufooQueryInt(query url.Values, input map[string]any, field, key string) {
	if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
		query.Set(key, strconv.Itoa(value))
	}
}

func wufooOutput(action string, record map[string]any, input map[string]any) (any, error) {
	switch action {
	case "wufoo.list_forms":
		return map[string]any{"forms": wufooArray(record, "Forms")}, nil
	case "wufoo.get_form":
		forms := wufooArray(record, "Forms")
		if len(forms) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Wufoo form was not found.")
		}
		return map[string]any{"form": forms[0]}, nil
	case "wufoo.list_form_fields":
		return map[string]any{"fields": wufooArray(record, "Fields")}, nil
	case "wufoo.list_entries":
		return map[string]any{"entries": wufooArray(record, "Entries")}, nil
	case "wufoo.count_entries":
		count, err := strconv.Atoi(providers.ProviderStringValue(record["EntryCount"]))
		if err != nil || count < 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wufoo returned an invalid entry count.")
		}
		return map[string]any{"count": float64(count)}, nil
	case "wufoo.submit_entry":
		successMarker := providers.ProviderStringValue(record["Success"])
		if successMarker != "0" && successMarker != "1" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wufoo returned an invalid submission result.")
		}
		entryID := 0
		if text := providers.ProviderStringValue(record["EntryId"]); text != "" {
			parsed, err := strconv.Atoi(text)
			if err != nil || parsed <= 0 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Wufoo returned an invalid submission result.")
			}
			entryID = parsed
		}
		if successMarker == "1" && entryID == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wufoo returned an invalid submission result.")
		}
		fieldErrors := []any{}
		if raw, ok := record["FieldErrors"].([]any); ok {
			for _, item := range raw {
				entry, _ := item.(map[string]any)
				fieldErrors = append(fieldErrors, map[string]any{
					"fieldId": providers.ProviderStringOrEmpty(entry["ID"]),
					"message": providers.ProviderStringOrEmpty(entry["ErrorText"]),
				})
			}
		}
		out := map[string]any{
			"success":     successMarker == "1",
			"entryId":     float64(entryID),
			"entryLink":   record["EntryLink"],
			"redirectUrl": record["RedirectUrl"],
			"errorText":   record["ErrorText"],
			"fieldErrors": fieldErrors,
		}
		if successMarker == "0" {
			out["entryId"] = nil
		}
		return out, nil
	}
	return record, nil
}

func wufooArray(record map[string]any, key string) []any {
	items, _ := record[key].([]any)
	if items == nil {
		items = []any{}
	}
	return items
}
