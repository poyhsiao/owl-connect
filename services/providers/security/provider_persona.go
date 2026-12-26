package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const personaBaseURL = "https://api.withpersona.com/api/v1"

type personaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPersonaExecutor() *personaExecutor {
	return &personaExecutor{client: http.DefaultClient, baseURL: personaBaseURL}
}

var personaFilterParams = map[string]string{
	"inquiryId": "inquiry-id", "accountId": "account-id", "note": "note",
	"referenceId": "reference-id", "inquiryTemplateId": "inquiry-template-id",
	"templateId": "template-id", "status": "status",
	"createdAtStart": "created-at-start", "createdAtEnd": "created-at-end",
}

var personaAttributeParams = map[string]string{
	"inquiryTemplateId": "inquiry-template-id", "referenceId": "reference-id",
	"accountId": "account-id", "note": "note", "tags": "tags", "fields": "fields",
}

func (e *personaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Persona", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	method := http.MethodGet
	path := "/inquiries"
	var body any
	headers := map[string]string{"Authorization": auth.HeaderValue}
	switch req.ActionID {
	case "persona.list_inquiries":
		if page, ok, err := providers.ProviderOptionalObject(input, "page"); err != nil {
			return nil, err
		} else if ok {
			for _, key := range []string{"after", "before", "size"} {
				if value := page[key]; value != nil {
					query.Set("page["+key+"]", providers.ProviderStringValue(value))
				}
			}
		}
		if filter, ok, err := providers.ProviderOptionalObject(input, "filter"); err != nil {
			return nil, err
		} else if ok {
			if _, hasNote := filter["note"]; hasNote {
				for key := range personaFilterParams {
					if key != "note" && filter[key] != nil {
						return nil, contract.Errorf(contract.ErrInvalidInput, "persona filter.note must be the only inquiry filter.")
					}
				}
			}
			for key, param := range personaFilterParams {
				if value := filter[key]; value != nil {
					query.Set("filter["+param+"]", providers.ProviderStringValue(value))
				}
			}
		}
		personaAppendSerialization(query, input, "fields")
	case "persona.get_inquiry", "persona.update_inquiry":
		id, err := providers.ProviderInputString(input, "inquiryId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
		personaAppendSerialization(query, input, "fieldsToSerialize")
		if req.ActionID == "persona.update_inquiry" {
			method, body = http.MethodPatch, map[string]any{"data": personaBuildInquiryPayload(input, false)}
		}
	case "persona.create_inquiry":
		if _, err := providers.ProviderInputString(input, "inquiryTemplateId"); err != nil {
			return nil, err
		}
		method, body = http.MethodPost, map[string]any{"data": personaBuildInquiryPayload(input, true)}
		personaAppendSerialization(query, input, "fieldsToSerialize")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" && method != http.MethodGet {
		headers["idempotency-key"] = key
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(personaErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, _ := payload.(map[string]any)
	if req.ActionID == "persona.list_inquiries" {
		links, _ := record["links"].(map[string]any)
		return map[string]any{
			"inquiries": providers.ProviderNullableArray(record["data"]),
			"links": map[string]any{
				"prev": providers.ProviderNullableString(links["prev"]),
				"next": providers.ProviderNullableString(links["next"]),
			},
			"included": providers.ProviderNullableArray(record["included"]),
			"raw":      providers.ProviderNullableObject(record),
		}, nil
	}
	return map[string]any{
		"inquiry":  providers.ProviderNullableObject(record["data"]),
		"included": providers.ProviderNullableArray(record["included"]),
		"raw":      providers.ProviderNullableObject(record),
	}, nil
}

func personaAppendSerialization(query url.Values, input map[string]any, fieldsKey string) {
	if include := providers.ProviderOptionalString(input, "include"); include != "" {
		query.Set("include", include)
	}
	if fields, ok := input[fieldsKey].(map[string]any); ok {
		for key, value := range fields {
			if value != nil {
				query.Set("fields["+key+"]", providers.ProviderStringValue(value))
			}
		}
	}
}

func personaBuildInquiryPayload(input map[string]any, requireTemplate bool) map[string]any {
	attributes := map[string]any{}
	for inputKey, attributeKey := range personaAttributeParams {
		if value := input[inputKey]; value != nil {
			attributes[attributeKey] = value
		}
	}
	payload := map[string]any{"type": "inquiry", "attributes": attributes}
	if relationships, ok := input["relationships"].(map[string]any); ok {
		payload["relationships"] = relationships
	}

	return payload
}

func personaErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if list, ok := record["errors"].([]any); ok && len(list) > 0 {
			if message := providers.ProviderErrorMessage(list[0]); message != "" {
				return message
			}
		}
	}
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "persona request failed with HTTP " + strconv.Itoa(status) + "."
}
