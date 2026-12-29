package marketing

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fullContactDefaultBaseURL = "https://api.fullcontact.com/v3"

type fullContactExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFullContactExecutor() *fullContactExecutor {
	return &fullContactExecutor{client: http.DefaultClient, baseURL: fullContactDefaultBaseURL}
}

func (e *fullContactExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "FullContact",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Routes: map[string]providers.RESTRoute{
			"full_contact.enrich_person":   {Method: http.MethodPost, Path: "/person.enrich", ForwardInput: true},
			"full_contact.enrich_company":  {Method: http.MethodPost, Path: "/company.enrich", Required: []string{"domain"}, Body: []string{"domain"}},
			"full_contact.verify_match":    {Method: http.MethodPost, Path: "/verify.match", ForwardInput: true},
			"full_contact.verify_signals":  {Method: http.MethodPost, Path: "/verify.signals", ForwardInput: true},
			"full_contact.verify_activity": {Method: http.MethodPost, Path: "/verify.activity", ForwardInput: true},
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action == "full_contact.enrich_company" {
				return input, nil
			}
			copied := make(map[string]any, len(input)+1)
			for key, value := range input {
				copied[key] = value
			}
			for key, upstream := range map[string]string{
				"liNonId": "li_nonid", "placekey": "placekey", "recordId": "recordId",
				"personId": "personId", "partnerId": "partnerId", "panoramaId": "panoramaId",
				"confidence": "confidence", "dataFilter": "dataFilter", "phone": "phone",
				"phones": "phones", "maids": "maids",
			} {
				if value, ok := copied[key]; ok {
					copied[upstream] = value
					if upstream != key {
						delete(copied, key)
					}
				}
			}
			return copied, nil
		},
		Validate: func(action string, input map[string]any) error {
			if action == "full_contact.enrich_company" {
				return nil
			}
			return fullContactValidateInput(input)
		},
		Message:     fullContactErrorMessage,
		StatusError: fullContactStatusError,
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "FullContact returned an invalid payload.")
			}
			switch action {
			case "full_contact.enrich_person":
				out := fullContactQueueFields(record)
				for _, key := range []string{"fullName", "ageRange", "gender", "location", "title", "organization",
					"twitter", "linkedin", "facebook", "bio", "avatar", "website"} {
					out[key] = providers.ProviderNullableString(record[key])
				}
				out["details"] = providers.ProviderNullableObject(record["details"])
				out["raw"] = record
				return out, nil
			case "full_contact.enrich_company":
				out := fullContactQueueFields(record)
				for _, key := range []string{"name", "location", "twitter", "linkedin", "facebook", "bio", "logo", "website", "locale", "category"} {
					out[key] = providers.ProviderNullableString(record[key])
				}
				out["founded"] = providers.ProviderNullableNumber(record["founded"])
				out["employees"] = providers.ProviderNullableNumber(record["employees"])
				out["details"] = providers.ProviderNullableObject(record["details"])
				out["raw"] = record
				return out, nil
			case "full_contact.verify_match":
				out := map[string]any{"raw": record}
				for _, key := range []string{"city", "region", "country", "continent", "postalCode",
					"familyName", "givenName", "phone", "email", "social", "maid", "nonId"} {
					out[key] = providers.ProviderNullableBool(record[key])
				}
				return out, nil
			case "full_contact.verify_signals":
				return map[string]any{
					"emails":         fullContactNullArray(record["emails"]),
					"personIds":      fullContactNullArray(record["personIds"]),
					"name":           providers.ProviderNullableObject(record["name"]),
					"socialProfiles": providers.ProviderNullableObject(record["socialProfiles"]),
					"demographics":   providers.ProviderNullableObject(record["demographics"]),
					"employment":     providers.ProviderNullableObject(record["employment"]),
					"locations":      fullContactNullArray(record["locations"]),
					"raw":            record,
				}, nil
			case "full_contact.verify_activity":
				return map[string]any{"emails": providers.ProviderNullableNumber(record["emails"]), "raw": record}, nil
			default:
				return record, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func fullContactQueueFields(record map[string]any) map[string]any {
	return map[string]any{
		"queued":    record["status"] == float64(202) || providers.ProviderOptionalString(record, "requestId") != "",
		"requestId": providers.ProviderNullableString(record["requestId"]),
		"message":   providers.ProviderNullableString(record["message"]),
	}
}

func fullContactNullArray(value any) any {
	if _, ok := value.([]any); ok {
		return value
	}
	return nil
}

func fullContactText(value any) bool {
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) != ""
}

func fullContactNonEmptyArray(value any) bool {
	items, ok := value.([]any)
	return ok && len(items) > 0
}

func fullContactValidateInput(input map[string]any) error {
	if location, ok := input["location"].(map[string]any); ok {
		hasAddress := fullContactText(location["addressLine1"])
		hasCity := fullContactText(location["city"])
		hasRegion := fullContactText(location["region"]) || fullContactText(location["regionCode"])
		hasPostal := fullContactText(location["postalCode"])
		if !hasAddress || !((hasCity && hasRegion) || hasPostal) {
			return contract.Errorf(contract.ErrInvalidInput, "location requires addressLine1 plus postalCode, or addressLine1 plus city and region/regionCode.")
		}
	}
	name, hasName := input["name"].(map[string]any)
	if hasName && !fullContactText(name["full"]) && !(fullContactText(name["given"]) && fullContactText(name["family"])) {
		return contract.Errorf(contract.ErrInvalidInput, "name requires full, or both given and family.")
	}
	if profiles, ok := input["profiles"].([]any); ok {
		for _, item := range profiles {
			profile, ok := item.(map[string]any)
			if !ok {
				continue
			}
			hasService := fullContactText(profile["service"])
			if !fullContactText(profile["url"]) && !(hasService && (fullContactText(profile["username"]) || fullContactText(profile["userid"]))) {
				return contract.Errorf(contract.ErrInvalidInput, "profile requires url, or service plus username/userid.")
			}
		}
	}
	identifier := fullContactText(input["email"]) || fullContactNonEmptyArray(input["emails"]) ||
		fullContactText(input["phone"]) || fullContactNonEmptyArray(input["phones"]) ||
		fullContactNonEmptyArray(input["profiles"]) || fullContactNonEmptyArray(input["maids"]) ||
		fullContactText(input["placekey"]) || fullContactText(input["recordId"]) ||
		fullContactText(input["personId"]) || fullContactText(input["partnerId"]) ||
		fullContactText(input["li_nonid"]) || fullContactText(input["panoramaId"])
	if !identifier && !(hasName && input["location"] != nil) {
		return contract.Errorf(contract.ErrInvalidInput, "at least one identifier is required; name-only or location-only queries must include both name and location.")
	}
	return nil
}

func fullContactErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail", "statusText"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		for _, key := range []string{"message", "detail"} {
			if value, ok := nested[key].(string); ok && value != "" {
				return value
			}
		}
	}
	return fmt.Sprintf("FullContact request failed with HTTP %d", status)
}

func fullContactStatusError(status int, message string) error {
	if status == http.StatusPaymentRequired || status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
