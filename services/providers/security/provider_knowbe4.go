package security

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

const knowbe4DefaultBaseURL = "https://us.api.knowbe4.com"

var knowbe4RegionBaseURLs = map[string]string{
	"us": "https://us.api.knowbe4.com",
	"eu": "https://eu.api.knowbe4.com",
	"ca": "https://ca.api.knowbe4.com",
	"uk": "https://uk.api.knowbe4.com",
	"de": "https://de.api.knowbe4.com",
}

type knowbe4Credential struct {
	APIKey   string         `json:"apiKey"`
	Region   string         `json:"region"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

// knowbe4Executor implements the KnowBe4 Reporting API account, user and group actions.
type knowbe4Executor struct {
	client  *http.Client
	baseURL string
}

func NewKnowbe4Executor() *knowbe4Executor {
	return &knowbe4Executor{client: http.DefaultClient, baseURL: knowbe4DefaultBaseURL}
}

func (e *knowbe4Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "KnowBe4", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == knowbe4DefaultBaseURL {
		region, err := knowbe4Region(req.Credentials)
		if err != nil {
			return nil, err
		}
		baseURL = knowbe4RegionBaseURLs[region]
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "knowbe4.get_account":
		path = "/v1/account"
	case "knowbe4.list_users":
		path = "/v1/users"
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			if status != "active" && status != "archived" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "status must be active or archived.")
			}
			query.Set("status", status)
		}
		if groupID, ok, err := providers.ProviderOptionalInt(req.Input, "groupId"); err != nil {
			return nil, err
		} else if ok {
			if groupID < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "groupId must be positive.")
			}
			query.Set("group_id", strconv.Itoa(groupID))
		}
		if expand, ok, err := knowbe4OptionalBool(req.Input, "expandGroups"); err != nil {
			return nil, err
		} else if ok && expand {
			query.Set("expand", "group")
		}
		if perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil {
			return nil, err
		} else if ok {
			if perPage < 1 || perPage > 500 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 500.")
			}
			query.Set("per_page", strconv.Itoa(perPage))
		}
		if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
	case "knowbe4.get_user":
		id, err := knowbe4PathID(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path = "/v1/users/" + id
	case "knowbe4.list_groups":
		path = "/v1/groups"
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			if status != "active" && status != "archived" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "status must be active or archived.")
			}
			query.Set("status", status)
		}
		if perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil {
			return nil, err
		} else if ok {
			if perPage < 1 || perPage > 500 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 500.")
			}
			query.Set("per_page", strconv.Itoa(perPage))
		}
		if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
	case "knowbe4.get_group":
		id, err := knowbe4PathID(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		path = "/v1/groups/" + id
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	var header http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, knowbe4StatusError(raw, status, secret)
	}
	if status < 200 || status >= 300 {
		return nil, knowbe4StatusError(raw, status, secret)
	}

	switch req.ActionID {
	case "knowbe4.get_account":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KnowBe4 account response must be an object.")
		}
		return map[string]any{"account": knowbe4NormalizeAccount(object), "raw": object}, nil
	case "knowbe4.get_user":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KnowBe4 user response must be an object.")
		}
		return map[string]any{"user": knowbe4NormalizeUser(object), "raw": object}, nil
	case "knowbe4.get_group":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KnowBe4 group response must be an object.")
		}
		return map[string]any{"group": knowbe4NormalizeGroup(object), "raw": object}, nil
	}

	items, ok := payload.([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "KnowBe4 list response must be an array.")
	}
	pagination := map[string]any{
		"requestCursor":  providers.ProviderNullableString(req.Input["cursor"]),
		"requestPerPage": req.Input["perPage"],
		"nextCursor":     providers.ProviderNullableString(knowbe4Header(header, "x-next-cursor", "next-cursor", "x-cursor-next")),
		"requestId":      providers.ProviderNullableString(header.Get("x-request-id")),
	}
	if req.ActionID == "knowbe4.list_users" {
		users := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "KnowBe4 user item must be an object.")
			}
			users = append(users, knowbe4NormalizeUser(object))
		}
		return map[string]any{"users": users, "pagination": pagination, "raw": items}, nil
	}
	groups := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KnowBe4 group item must be an object.")
		}
		groups = append(groups, knowbe4NormalizeGroup(object))
	}

	return map[string]any{"groups": groups, "pagination": pagination, "raw": items}, nil
}

func knowbe4Region(credentials string) (string, error) {
	var credential knowbe4Credential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The KnowBe4 Connection credential must be JSON with an apiKey.")
	}
	region := credential.Region
	if region == "" {
		region, _ = credential.Values["region"].(string)
	}
	if region == "" {
		region, _ = credential.Metadata["region"].(string)
	}
	region = strings.ToLower(strings.TrimSpace(region))
	if region == "" {
		return "us", nil
	}
	if _, ok := knowbe4RegionBaseURLs[region]; !ok {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "KnowBe4 region must be one of us, eu, ca, uk, de.")
	}

	return region, nil
}

func knowbe4PathID(input map[string]any, name string) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return "", err
	}
	if !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return strconv.Itoa(id), nil
}

func knowbe4OptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch typed := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return typed, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func knowbe4Header(header http.Header, names ...string) string {
	for _, name := range names {
		if value := header.Get(name); value != "" {
			return value
		}
	}

	return ""
}

func knowbe4Copy(record map[string]any) map[string]any {
	out := make(map[string]any, len(record))
	for k, v := range record {
		out[k] = v
	}

	return out
}

func knowbe4NormalizeAccount(record map[string]any) map[string]any {
	out := knowbe4Copy(record)
	out["name"] = providers.ProviderNullableString(record["name"])
	out["domains"] = knowbe4StringArray(record["domains"])
	out["subscriptionLevel"] = providers.ProviderNullableString(record["subscription_level"])
	out["subscriptionEndDate"] = providers.ProviderNullableString(record["subscription_end_date"])
	out["numberOfSeats"] = providers.ProviderNullableNumber(record["number_of_seats"])
	out["currentRiskScore"] = providers.ProviderNullableNumber(record["current_risk_score"])
	out["raw"] = record

	return out
}

func knowbe4NormalizeUser(record map[string]any) map[string]any {
	out := knowbe4Copy(record)
	out["id"] = providers.ProviderNullableNumber(record["id"])
	out["email"] = providers.ProviderNullableString(record["email"])
	out["firstName"] = providers.ProviderNullableString(record["first_name"])
	out["lastName"] = providers.ProviderNullableString(record["last_name"])
	out["jobTitle"] = providers.ProviderNullableString(record["job_title"])
	out["status"] = providers.ProviderNullableString(record["status"])
	out["groups"] = knowbe4NumberArray(record["groups"])
	out["currentRiskScore"] = providers.ProviderNullableNumber(record["current_risk_score"])
	out["raw"] = record

	return out
}

func knowbe4NormalizeGroup(record map[string]any) map[string]any {
	out := knowbe4Copy(record)
	out["id"] = providers.ProviderNullableNumber(record["id"])
	out["name"] = providers.ProviderNullableString(record["name"])
	out["groupType"] = providers.ProviderNullableString(record["group_type"])
	out["memberCount"] = providers.ProviderNullableNumber(record["member_count"])
	out["status"] = providers.ProviderNullableString(record["status"])
	out["currentRiskScore"] = providers.ProviderNullableNumber(record["current_risk_score"])
	out["raw"] = record

	return out
}

func knowbe4StringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			result = append(result, text)
		}
	}

	return result
}

func knowbe4NumberArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(float64); ok {
			result = append(result, item)
		}
	}

	return result
}

func knowbe4StatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		switch typed := value.(type) {
		case string:
			message = strings.TrimSpace(typed)
		case map[string]any:
			for _, field := range []string{"message", "error", "error_description"} {
				if text, _ := typed[field].(string); text != "" {
					message = text
					break
				}
			}
			if message == "" {
				if errors, ok := typed["errors"].([]any); ok && len(errors) > 0 {
					switch first := errors[0].(type) {
					case string:
						message = first
					case map[string]any:
						message, _ = first["message"].(string)
						if message == "" {
							message, _ = first["error"].(string)
						}
					}
				}
			}
		}
	}
	if message == "" {
		message = "KnowBe4 request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
