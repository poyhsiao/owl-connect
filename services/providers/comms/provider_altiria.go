package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type altiriaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAltiriaExecutor() *altiriaExecutor {
	return &altiriaExecutor{client: http.DefaultClient}
}

type altiriaCredential struct {
	Username      string
	APIPassword   string
	DashboardHost string
}

func altiriaParseCredential(credentials string, allowLocal bool) (*altiriaCredential, error) {
	var raw map[string]any
	if strings.TrimSpace(credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Altiria Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Altiria Connection credential must be a JSON object.")
	}
	get := func(key string) string {
		text, _ := raw[key].(string)
		return strings.TrimSpace(text)
	}
	cred := &altiriaCredential{
		Username: get("username"), APIPassword: get("apiPassword"), DashboardHost: get("dashboardHost"),
	}
	if cred.Username == "" || cred.APIPassword == "" || cred.DashboardHost == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Altiria Connection credential needs username, apiPassword and dashboardHost.")
	}
	if !allowLocal {
		parsed, err := url.Parse(cred.DashboardHost)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Altiria dashboardHost must be an absolute https URL.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Altiria dashboardHost must target a public address.")
		}
		cred.DashboardHost = parsed.Scheme + "://" + parsed.Host
	}
	return cred, nil
}

func (e *altiriaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := e.parseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	spec, err := altiriaRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	base := cred.DashboardHost
	if e.baseURL != "" {
		base = strings.TrimRight(e.baseURL, "/")
	}
	target := base + "/api/rest" + spec.Path
	if len(spec.Query) > 0 {
		target += "?" + spec.Query.Encode()
	}
	basic := base64.StdEncoding.EncodeToString([]byte(cred.Username + ":" + cred.APIPassword))
	headers := map[string]string{
		"authorization": "Basic " + basic,
		"accept":        "application/json",
	}
	var body any
	if spec.Body != nil {
		body = spec.Body
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: spec.Method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, cred.APIPassword)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = fmt.Sprintf("Altiria request failed with HTTP %d", status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, cred.APIPassword))
	}
	if parseErr != nil && req.ActionID != "altiria.delete_contact" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Altiria returned invalid JSON.")
	}
	wrapped, _ := payload.(map[string]any)
	if wrapped == nil {
		wrapped = map[string]any{}
	}
	data, _ := wrapped["data"].(any)
	dataArray, _ := data.([]any)
	dataObject, _ := data.(map[string]any)
	switch req.ActionID {
	case "altiria.send_sms":
		messages := make([]any, 0, len(dataArray))
		for _, item := range dataArray {
			messages = append(messages, altiriaNormalizeSMS(item))
		}
		return map[string]any{"accepted": true, "messages": messages, "raw": payload}, nil
	case "altiria.get_sms":
		messages := make([]any, 0, len(dataArray))
		for _, item := range dataArray {
			messages = append(messages, altiriaNormalizeSMS(item))
		}
		return map[string]any{"messages": messages, "raw": payload}, nil
	case "altiria.list_contacts":
		contacts := make([]any, 0, len(dataArray))
		for _, item := range dataArray {
			contacts = append(contacts, altiriaNormalizeContact(item))
		}
		meta := wrapped["meta"]
		if meta == nil {
			meta = nil
		}
		return map[string]any{"contacts": contacts, "meta": meta, "raw": payload}, nil
	case "altiria.get_contact", "altiria.create_contact", "altiria.update_contact":
		return map[string]any{"contact": altiriaNormalizeContact(dataObject), "raw": payload}, nil
	case "altiria.delete_contact":
		return map[string]any{"deleted": true}, nil
	case "altiria.list_groups":
		groups := make([]any, 0, len(dataArray))
		for _, item := range dataArray {
			record, _ := item.(map[string]any)
			if record == nil {
				record = map[string]any{}
			}
			groups = append(groups, map[string]any{
				"id": altiriaNullableInt(record["id"]), "name": altiriaNullableString(record["name"]), "raw": record,
			})
		}
		return map[string]any{"groups": groups, "meta": wrapped["meta"], "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *altiriaExecutor) parseCredential(credentials string) (*altiriaCredential, error) {
	return altiriaParseCredential(credentials, e.baseURL != "")
}

type altiriaRouteSpec struct {
	Method string
	Path   string
	Query  url.Values
	Body   map[string]any
}

func altiriaRoute(action string, input map[string]any) (altiriaRouteSpec, error) {
	query := url.Values{}
	spec := altiriaRouteSpec{Method: http.MethodGet, Query: query}
	switch action {
	case "altiria.send_sms":
		to, err := providers.ProviderInputStrings(input, "to")
		if err != nil || len(to) == 0 {
			return spec, contract.Errorf(contract.ErrInvalidInput, "to is required.")
		}
		from, err := providers.ProviderInputString(input, "from")
		if err != nil {
			return spec, err
		}
		message, err := providers.ProviderInputString(input, "message")
		if err != nil {
			return spec, err
		}
		body := map[string]any{"to": to, "from": from, "message": message}
		for _, key := range []string{"notificationUrl", "campaignName", "tags", "certified", "splitParts", "flash", "sub"} {
			if value := input[key]; value != nil {
				body[key] = value
			}
		}
		spec.Method, spec.Path, spec.Body = http.MethodPost, "/sms", body
	case "altiria.get_sms":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return spec, err
		}
		spec.Path = "/sms/" + url.PathEscape(id)
	case "altiria.list_contacts":
		altiriaAddIntQuery(query, input, "limit", 1, 1000)
		altiriaAddIntQuery(query, input, "page", 1, 1<<30)
		if include, ok, err := providers.ProviderOptionalStrings(input, "include"); err != nil {
			return spec, err
		} else if ok {
			query.Set("include", strings.Join(include, ","))
		}
		spec.Path = "/contacts"
	case "altiria.get_contact":
		id, err := altiriaContactID(input)
		if err != nil {
			return spec, err
		}
		if include, ok, err := providers.ProviderOptionalStrings(input, "include"); err != nil {
			return spec, err
		} else if ok {
			query.Set("include", strings.Join(include, ","))
		}
		spec.Path = "/contacts/" + id
	case "altiria.create_contact", "altiria.update_contact":
		body, err := altiriaContactBody(input)
		if err != nil {
			return spec, err
		}
		spec.Method, spec.Path, spec.Body = http.MethodPost, "/contacts", body
		if action == "altiria.update_contact" {
			id, err := altiriaContactID(input)
			if err != nil {
				return spec, err
			}
			spec.Method, spec.Path = http.MethodPut, "/contacts/"+id
		}
	case "altiria.delete_contact":
		id, err := altiriaContactID(input)
		if err != nil {
			return spec, err
		}
		spec.Method, spec.Path = http.MethodDelete, "/contacts/"+id
	case "altiria.list_groups":
		altiriaAddIntQuery(query, input, "limit", 1, 1000)
		altiriaAddIntQuery(query, input, "page", 1, 1<<30)
		spec.Path = "/groups"
	default:
		return spec, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	return spec, nil
}

func altiriaAddIntQuery(query url.Values, input map[string]any, name string, min, max int) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err == nil && ok && value >= min && value <= max {
		query.Set(name, fmt.Sprint(value))
	}
}

func altiriaContactID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil || !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "id must be an integer.")
	}
	return fmt.Sprint(id), nil
}

func altiriaContactBody(input map[string]any) (map[string]any, error) {
	_, hasEmail := input["email"]
	_, hasPhone := input["phone"]
	_, hasLandline := input["landline"]
	if !hasEmail && !hasPhone && !hasLandline {
		return nil, contract.Errorf(contract.ErrInvalidInput, "email, phone, or landline is required.")
	}
	_, hasCountry := input["countryIso"]
	if (hasPhone || hasLandline) && !hasCountry {
		return nil, contract.Errorf(contract.ErrInvalidInput, "countryIso is required when phone or landline is specified.")
	}
	_, hasGroupsIDs := input["groupsIds"]
	_, hasGroupsNames := input["groupsNames"]
	if !hasGroupsIDs && !hasGroupsNames {
		return nil, contract.Errorf(contract.ErrInvalidInput, "groupsIds or groupsNames is required.")
	}
	body := providers.ProviderCompactMap(providers.ProviderPickMap(input,
		"email", "phone", "landline", "countryIso", "groupsIds", "groupsNames", "name", "surname", "customFields"))
	return body, nil
}

func altiriaNormalizeSMS(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	return map[string]any{
		"id": altiriaNullableString(record["id"]), "from": altiriaNullableString(record["from"]),
		"to": altiriaNullableString(record["to"]), "message": altiriaNullableString(record["message"]),
		"campaignId": altiriaNullableInt(record["campaignId"]), "sendingId": altiriaNullableInt(record["sendingId"]),
		"isDelivered": altiriaNullableBool(record["isDelivered"]), "isClicked": altiriaNullableBool(record["isClicked"]),
		"raw": record,
	}
}

func altiriaNormalizeContact(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	return map[string]any{
		"id": altiriaNullableInt(record["id"]), "email": altiriaNullableString(record["email"]),
		"phone": altiriaNullableString(record["phone"]), "landline": altiriaNullableString(record["landline"]),
		"countryIso": altiriaNullableString(record["countryIso"]), "name": altiriaNullableString(record["name"]),
		"surname": altiriaNullableString(record["surname"]), "createdAt": altiriaNullableString(record["createdAt"]),
		"updatedAt": altiriaNullableString(record["updatedAt"]), "raw": record,
	}
}

func altiriaNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return nil
}

func altiriaNullableInt(value any) any {
	if n, ok := providers.ProviderInteger(value); ok {
		return n
	}
	return nil
}

func altiriaNullableBool(value any) any {
	if b, ok := value.(bool); ok {
		return b
	}
	return nil
}
