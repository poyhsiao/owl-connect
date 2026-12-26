package marketing

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bigmailerBaseURL = "https://api.bigmailer.io"

// bigmailerExecutor implements the BigMailer brand, list and contact actions.
type bigmailerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBigmailerExecutor() *bigmailerExecutor {
	return &bigmailerExecutor{client: http.DefaultClient, baseURL: bigmailerBaseURL}
}

func (e *bigmailerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bigmailer.list_brands", "bigmailer.get_brand", "bigmailer.list_lists", "bigmailer.create_list",
		"bigmailer.get_list", "bigmailer.update_list", "bigmailer.delete_list", "bigmailer.list_contacts",
		"bigmailer.create_contact", "bigmailer.get_contact", "bigmailer.update_contact", "bigmailer.upsert_contact",
		"bigmailer.delete_contact":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BigMailer", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "bigmailer.list_brands":
		path = "/v1/brands"
		if err := bigmailerPaginationQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "bigmailer.get_brand":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		path = "/v1/brands/" + brandID
	case "bigmailer.list_lists":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		path = "/v1/brands/" + brandID + "/lists"
		if err := bigmailerPaginationQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "bigmailer.create_list":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/v1/brands/"+brandID+"/lists", map[string]any{"name": name}
	case "bigmailer.get_list":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		listID, err := bigmailerPathID(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path = "/v1/brands/" + brandID + "/lists/" + listID
	case "bigmailer.update_list":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		listID, err := bigmailerPathID(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/v1/brands/"+brandID+"/lists/"+listID, map[string]any{"name": name}
	case "bigmailer.delete_list":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		listID, err := bigmailerPathID(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/brands/"+brandID+"/lists/"+listID
	case "bigmailer.list_contacts":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		path = "/v1/brands/" + brandID + "/contacts"
		if err := bigmailerPaginationQuery(query, req.Input); err != nil {
			return nil, err
		}
		if listID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "listId")); listID != "" {
			query.Set("list_id", listID)
		}
	case "bigmailer.create_contact":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		payload, err := bigmailerContactPayload(req.Input, true)
		if err != nil {
			return nil, err
		}
		bigmailerContactValidateQuery(query, req.Input)
		method, path, body = http.MethodPost, "/v1/brands/"+brandID+"/contacts", payload
	case "bigmailer.get_contact":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		contactID, err := bigmailerPathID(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/v1/brands/" + brandID + "/contacts/" + contactID
	case "bigmailer.update_contact":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		contactID, err := bigmailerPathID(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		payload, err := bigmailerContactPayload(req.Input, false)
		if err != nil {
			return nil, err
		}
		for field, parameter := range map[string]string{
			"fieldValuesOp": "field_values_op", "listIdsOp": "list_ids_op", "unsubscribeIdsOp": "unsubscribe_ids_op",
		} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, field)); value != "" {
				query.Set(parameter, value)
			}
		}
		method, path, body = http.MethodPost, "/v1/brands/"+brandID+"/contacts/"+contactID, payload
	case "bigmailer.upsert_contact":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		payload, err := bigmailerContactPayload(req.Input, true)
		if err != nil {
			return nil, err
		}
		bigmailerContactValidateQuery(query, req.Input)
		method, path, body = http.MethodPost, "/v1/brands/"+brandID+"/contacts/upsert", payload
	case "bigmailer.delete_contact":
		brandID, err := bigmailerPathID(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		contactID, err := bigmailerPathID(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/brands/"+brandID+"/contacts/"+contactID
	}

	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "BigMailer returned invalid JSON."), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, bigmailerErrorMessage(payload)), secret)
	}
	response := map[string]any{}
	if payload != nil {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BigMailer returned an invalid payload")
		}
		response = record
	}

	switch req.ActionID {
	case "bigmailer.list_brands":
		return map[string]any{"page": bigmailerPage(response), "brands": bigmailerObjectArray(response["data"], bigmailerBrand)}, nil
	case "bigmailer.get_brand":
		return map[string]any{"brand": bigmailerBrand(response)}, nil
	case "bigmailer.list_lists":
		return map[string]any{"page": bigmailerPage(response), "lists": bigmailerObjectArray(response["data"], bigmailerList)}, nil
	case "bigmailer.get_list":
		return map[string]any{"list": bigmailerList(response)}, nil
	case "bigmailer.list_contacts":
		return map[string]any{"page": bigmailerPage(response), "contacts": bigmailerObjectArray(response["data"], bigmailerContact)}, nil
	case "bigmailer.get_contact":
		return map[string]any{"contact": bigmailerContact(response)}, nil
	default:
		return bigmailerIDResult(response), nil
	}
}

func bigmailerPathID(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return providers.JSEncode(strings.TrimSpace(value)), nil
}

func bigmailerPaginationQuery(query url.Values, input map[string]any) error {
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return err
	}
	if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor := strings.TrimSpace(providers.ProviderOptionalString(input, "cursor")); cursor != "" {
		query.Set("cursor", cursor)
	}

	return nil
}

func bigmailerContactValidateQuery(query url.Values, input map[string]any) {
	if validate, ok := input["validate"].(bool); ok {
		query.Set("validate", strconv.FormatBool(validate))
	}
}

func bigmailerContactPayload(input map[string]any, requireEmail bool) (map[string]any, error) {
	payload := map[string]any{}
	if requireEmail {
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		payload["email"] = strings.TrimSpace(email)
	} else if email := strings.TrimSpace(providers.ProviderOptionalString(input, "email")); email != "" {
		payload["email"] = email
	}
	if fieldValues, ok := input["fieldValues"].([]any); ok {
		normalized := make([]any, 0, len(fieldValues))
		for _, item := range fieldValues {
			record, _ := item.(map[string]any)
			count := 0
			for _, field := range []string{"string", "integer", "date"} {
				if _, present := record[field]; present {
					count++
				}
			}
			if count != 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of string, integer, or date must be provided.")
			}
			name, err := providers.ProviderInputString(record, "name")
			if err != nil {
				return nil, err
			}
			value := map[string]any{"name": strings.TrimSpace(name)}
			if text := strings.TrimSpace(providers.ProviderOptionalString(record, "string")); text != "" {
				value["string"] = text
			}
			if integer, ok, err := providers.ProviderOptionalInt(record, "integer"); err != nil {
				return nil, err
			} else if ok {
				value["integer"] = integer
			}
			if date := strings.TrimSpace(providers.ProviderOptionalString(record, "date")); date != "" {
				value["date"] = date
			}
			normalized = append(normalized, value)
		}
		payload["field_values"] = normalized
	}
	if listIDs, ok := input["listIds"].([]any); ok {
		payload["list_ids"] = bigmailerStringArray(listIDs)
	}
	if unsubscribeAll, ok := input["unsubscribeAll"].(bool); ok {
		payload["unsubscribe_all"] = unsubscribeAll
	}
	if unsubscribeIDs, ok := input["unsubscribeIds"].([]any); ok {
		payload["unsubscribe_ids"] = bigmailerStringArray(unsubscribeIDs)
	}

	return payload, nil
}

func bigmailerStringArray(values []any) []any {
	normalized := make([]any, 0, len(values))
	for _, value := range values {
		normalized = append(normalized, providers.ProviderStringValue(value))
	}

	return normalized
}

func bigmailerPage(response map[string]any) map[string]any {
	return map[string]any{
		"hasMore": bigmailerNullableBool(response["has_more"]),
		"cursor":  bigmailerNullableString(response["cursor"]),
		"total":   bigmailerNullableInteger(response["total"]),
	}
}

func bigmailerObjectArray(value any, normalize func(map[string]any) map[string]any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			normalized = append(normalized, normalize(record))
		}
	}

	return normalized
}

func bigmailerBrand(record map[string]any) map[string]any {
	return map[string]any{
		"id":           bigmailerNullableString(record["id"]),
		"name":         bigmailerNullableString(record["name"]),
		"fromName":     bigmailerNullableString(record["from_name"]),
		"fromEmail":    bigmailerNullableString(record["from_email"]),
		"url":          bigmailerNullableString(record["url"]),
		"contactLimit": bigmailerNullableInteger(record["contact_limit"]),
		"numContacts":  bigmailerNullableInteger(record["num_contacts"]),
		"created":      bigmailerNullableInteger(record["created"]),
		"engagement":   bigmailerNullableObject(record["engagement"]),
		"raw":          record,
	}
}

func bigmailerList(record map[string]any) map[string]any {
	return map[string]any{
		"id":          bigmailerNullableString(record["id"]),
		"name":        bigmailerNullableString(record["name"]),
		"all":         bigmailerNullableBool(record["all"]),
		"numContacts": bigmailerNullableInteger(record["num_contacts"]),
		"created":     bigmailerNullableInteger(record["created"]),
		"engagement":  bigmailerNullableObject(record["engagement"]),
		"raw":         record,
	}
}

func bigmailerContact(record map[string]any) map[string]any {
	fieldValues, ok := record["field_values"].([]any)
	if !ok {
		fieldValues = []any{}
	}

	return map[string]any{
		"id":             bigmailerNullableString(record["id"]),
		"brandId":        bigmailerNullableString(record["brand_id"]),
		"email":          bigmailerNullableString(record["email"]),
		"fieldValues":    fieldValues,
		"listIds":        bigmailerStringArrayOrEmpty(record["list_ids"]),
		"unsubscribeAll": bigmailerNullableBool(record["unsubscribe_all"]),
		"unsubscribeIds": bigmailerStringArrayOrEmpty(record["unsubscribe_ids"]),
		"numSoftBounces": bigmailerNullableInteger(record["num_soft_bounces"]),
		"numHardBounces": bigmailerNullableInteger(record["num_hard_bounces"]),
		"numComplaints":  bigmailerNullableInteger(record["num_complaints"]),
		"created":        bigmailerNullableInteger(record["created"]),
		"raw":            record,
	}
}

func bigmailerIDResult(response map[string]any) map[string]any {
	return map[string]any{"id": bigmailerNullableString(response["id"]), "raw": response}
}

func bigmailerStringArrayOrEmpty(value any) []any {
	if values, ok := value.([]any); ok {
		return bigmailerStringArray(values)
	}

	return []any{}
}

func bigmailerNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func bigmailerNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == math.Trunc(number) {
		return number
	}

	return nil
}

func bigmailerNullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func bigmailerNullableObject(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func bigmailerErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	message, _ := record["message"].(string)
	code, _ := record["code"].(string)
	param, _ := record["param"].(string)
	switch {
	case message != "" && code != "" && param != "":
		return fmt.Sprintf("%s (%s: %s)", message, param, code)
	case message != "" && code != "":
		return fmt.Sprintf("%s (%s)", message, code)
	case message != "":
		return message
	default:
		return providers.ProviderStringValue(record["type"])
	}
}
