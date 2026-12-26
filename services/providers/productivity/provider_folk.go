package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const folkBaseURL = "https://api.folk.app"

var folkPersonMutableKeys = map[string]bool{
	"firstName": true, "lastName": true, "fullName": true, "description": true, "birthday": true,
	"jobTitle": true, "groups": true, "companies": true, "addresses": true, "emails": true,
	"phones": true, "urls": true, "customFieldValues": true,
}

var folkCompanyMutableKeys = map[string]bool{
	"name": true, "description": true, "fundingRaised": true, "lastFundingDate": true, "industry": true,
	"foundationYear": true, "employeeRange": true, "groups": true, "addresses": true, "emails": true,
	"phones": true, "urls": true, "customFieldValues": true,
}

type folkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFolkExecutor() *folkExecutor {
	return &folkExecutor{client: http.DefaultClient, baseURL: folkBaseURL}
}

func (e *folkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Folk", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path, itemKey string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "folk.get_current_user":
		path, itemKey = "/v1/users/me", "user"
	case "folk.list_users":
		path, itemKey = "/v1/users", "users"
		folkPageQuery(query, req.Input)
	case "folk.get_user":
		id, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path, itemKey = "/v1/users/"+providers.JSEncode(id), "user"
	case "folk.list_groups":
		path, itemKey = "/v1/groups", "groups"
		folkPageQuery(query, req.Input)
	case "folk.list_group_custom_fields":
		groupID, err := providers.ProviderInputString(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		entityType, err := providers.ProviderInputString(req.Input, "entityType")
		if err != nil {
			return nil, err
		}
		path, itemKey = "/v1/groups/"+providers.JSEncode(groupID)+"/custom-fields/"+providers.JSEncode(entityType), "customFields"
		folkPageQuery(query, req.Input)
	case "folk.list_people", "folk.list_companies":
		if req.ActionID == "folk.list_people" {
			path, itemKey = "/v1/people", "people"
		} else {
			path, itemKey = "/v1/companies", "companies"
		}
		folkListQuery(query, req.Input)
	case "folk.get_person", "folk.delete_person":
		id, err := providers.ProviderInputString(req.Input, "personId")
		if err != nil {
			return nil, err
		}
		path = "/v1/people/" + providers.JSEncode(id)
		if req.ActionID == "folk.get_person" {
			itemKey = "person"
		} else {
			method = http.MethodDelete
		}
	case "folk.create_person":
		method, path, itemKey = http.MethodPost, "/v1/people", "person"
		body = folkPersonBody(req.Input)
	case "folk.update_person":
		id, err := providers.ProviderInputString(req.Input, "personId")
		if err != nil {
			return nil, err
		}
		if err := folkMutableCheck(req.Input, folkPersonMutableKeys, "At least one mutable person field is required."); err != nil {
			return nil, err
		}
		method, path, itemKey = http.MethodPatch, "/v1/people/"+providers.JSEncode(id), "person"
		body = folkPersonBody(req.Input)
	case "folk.get_company", "folk.delete_company":
		id, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		path = "/v1/companies/" + providers.JSEncode(id)
		if req.ActionID == "folk.get_company" {
			itemKey = "company"
		} else {
			method = http.MethodDelete
		}
	case "folk.create_company":
		method, path, itemKey = http.MethodPost, "/v1/companies", "company"
		body = folkCompanyBody(req.Input)
	case "folk.update_company":
		id, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		if err := folkMutableCheck(req.Input, folkCompanyMutableKeys, "At least one mutable company field is required."); err != nil {
			return nil, err
		}
		method, path, itemKey = http.MethodPatch, "/v1/companies/"+providers.JSEncode(id), "company"
		body = folkCompanyBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := folkErrorMessage(payload)
		if message == "" {
			message = "Folk request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Folk returned an invalid response.")
	}
	data, ok := object["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Folk response is missing data.")
	}

	switch {
	case method == http.MethodDelete:
		id, _ := data["id"].(string)
		return map[string]any{"id": id}, nil
	case itemKey == "users" || itemKey == "groups" || itemKey == "customFields" || itemKey == "people" || itemKey == "companies":
		items, _ := data["items"].([]any)
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Folk returned an invalid %s item.", itemKey)
			}
			normalized = append(normalized, folkNormalize(itemKey, record))
		}
		return map[string]any{itemKey: normalized, "pagination": folkPagination(data["pagination"])}, nil
	default:
		return map[string]any{itemKey: folkNormalize(itemKey, data)}, nil
	}
}

func folkPageQuery(query url.Values, input map[string]any) {
	folkListQuery(query, input)
}

func folkListQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"limit", "cursor", "combinator"} {
		if value := input[key]; value != nil {
			query.Set(key, fmt.Sprint(value))
		}
	}
	if filter, ok := input["filter"].(map[string]any); ok {
		folkFlattenFilter(query, "filter", filter)
	}
}

func folkFlattenFilter(query url.Values, path string, value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			folkFlattenFilter(query, path+"["+key+"]", child)
		}
	case []any:
		for _, child := range typed {
			folkFlattenFilter(query, path, child)
		}
	case bool:
		if (strings.HasSuffix(path, "[empty]") || strings.HasSuffix(path, "[not_empty]")) && typed {
			query.Set(path, "")
			return
		}
		query.Set(path, strconv.FormatBool(typed))
	case nil:
	default:
		query.Set(path, fmt.Sprint(typed))
	}
}

func folkPersonBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, key := range []string{"firstName", "lastName", "fullName", "description", "jobTitle", "customFieldValues"} {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if value, ok := input["birthday"]; ok {
		body["birthday"] = value
	}
	for _, key := range []string{"groups", "companies"} {
		if list, ok := input[key].([]any); ok {
			objects := make([]any, 0, len(list))
			for _, item := range list {
				if object, ok := item.(map[string]any); ok {
					objects = append(objects, object)
				}
			}
			body[key] = objects
		}
	}
	for _, key := range []string{"addresses", "emails", "phones", "urls"} {
		if list, ok := input[key].([]any); ok {
			body[key] = list
		}
	}

	return body
}

func folkCompanyBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, key := range []string{"name", "description", "fundingRaised", "foundationYear", "customFieldValues"} {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	for _, key := range []string{"lastFundingDate", "industry", "employeeRange"} {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}
	for _, key := range []string{"groups", "addresses", "emails", "phones", "urls"} {
		if list, ok := input[key].([]any); ok {
			body[key] = list
		}
	}

	return body
}

func folkMutableCheck(input map[string]any, keys map[string]bool, message string) error {
	for key := range keys {
		if _, ok := input[key]; ok {
			return nil
		}
	}

	return contract.Errorf(contract.ErrInvalidInput, "%s", message)
}

func folkNormalize(itemKey string, record map[string]any) map[string]any {
	str := func(key string) string {
		value, _ := record[key].(string)
		return value
	}
	nullable := func(key string) any {
		if value, ok := record[key].(string); ok {
			return value
		}
		return nil
	}
	array := func(key string) []any {
		list, _ := record[key].([]any)
		if list == nil {
			return []any{}
		}
		return list
	}
	id, _ := record["id"].(string)
	out := map[string]any{}
	switch itemKey {
	case "user", "users":
		out = map[string]any{"id": id, "fullName": str("fullName"), "email": str("email")}
	case "group", "groups":
		out = map[string]any{"id": id, "name": str("name")}
	case "customFields":
		out = map[string]any{"name": str("name"), "type": str("type")}
		if options, ok := record["options"].([]any); ok {
			out["options"] = options
		} else {
			out["options"] = nil
		}
		if config, ok := record["config"].(map[string]any); ok {
			out["config"] = map[string]any{"format": strIn(config, "format"), "currency": strIn(config, "currency")}
		} else {
			out["config"] = nil
		}
	case "person", "people":
		out = map[string]any{
			"id": id, "firstName": str("firstName"), "lastName": str("lastName"), "fullName": str("fullName"),
			"description": str("description"), "birthday": nullable("birthday"), "jobTitle": str("jobTitle"),
			"createdAt": nullable("createdAt"), "createdBy": folkNullableUser(record["createdBy"]),
			"groups": folkGroupList(record["groups"]), "companies": folkCompanyRefs(record["companies"]),
			"addresses": array("addresses"), "emails": array("emails"), "phones": array("phones"), "urls": array("urls"),
			"customFieldValues": folkObjectOrEmpty(record["customFieldValues"]),
		}
		out["interactionMetadata"], out["strongestConnection"] = nil, map[string]any{}
	case "company", "companies":
		var funding any
		switch value := record["fundingRaised"].(type) {
		case string:
			funding = value
		case float64:
			funding = strconv.FormatFloat(value, 'f', -1, 64)
		}
		out = map[string]any{
			"id": id, "name": str("name"), "description": str("description"), "fundingRaised": funding,
			"lastFundingDate": nullable("lastFundingDate"), "industry": nullable("industry"),
			"foundationYear": nullable("foundationYear"), "employeeRange": nullable("employeeRange"),
			"groups": folkGroupList(record["groups"]), "addresses": array("addresses"), "emails": array("emails"),
			"phones": array("phones"), "urls": array("urls"), "createdAt": nullable("createdAt"),
			"createdBy":         folkNullableUser(record["createdBy"]),
			"customFieldValues": folkObjectOrEmpty(record["customFieldValues"]),
		}
	default:
		return record
	}

	return out
}

func folkNullableUser(value any) any {
	if object, ok := value.(map[string]any); ok {
		return folkNormalize("user", object)
	}

	return nil
}

func folkGroupList(value any) []any {
	list, _ := value.([]any)
	out := make([]any, 0, len(list))
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			out = append(out, folkNormalize("group", object))
		}
	}

	return out
}

func folkCompanyRefs(value any) []any {
	list, _ := value.([]any)
	out := make([]any, 0, len(list))
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			id, _ := object["id"].(string)
			out = append(out, map[string]any{"id": id, "name": strIn(object, "name")})
		}
	}

	return out
}

func folkObjectOrEmpty(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}

	return map[string]any{}
}

func folkPagination(value any) map[string]any {
	object, _ := value.(map[string]any)
	nextLink := strIn(object, "nextLink")
	var cursor any
	if nextLink != "" {
		if parsed, err := url.Parse(nextLink); err == nil {
			cursor = parsed.Query().Get("cursor")
		}
	}

	return map[string]any{"nextLink": folkNullableString(nextLink), "nextCursor": cursor}
}

func folkNullableString(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func strIn(object map[string]any, key string) string {
	value, _ := object[key].(string)
	return value
}

func folkErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := object["error"].(map[string]any); ok {
		if message := strIn(nested, "message"); message != "" {
			return message
		}
	}
	if message := strIn(object, "message"); message != "" {
		return message
	}

	return ""
}
