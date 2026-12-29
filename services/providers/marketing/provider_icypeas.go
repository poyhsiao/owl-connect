package marketing

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const icypeasBaseURL = "https://app.icypeas.com/api"

// icypeasExecutor implements Icypeas search, verification and subscription actions.
type icypeasExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIcypeasExecutor() *icypeasExecutor {
	return &icypeasExecutor{client: http.DefaultClient, baseURL: icypeasBaseURL}
}

func (e *icypeasExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, body, err := icypeasRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Icypeas", providers.APIKeyHeader("authorization", ""))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := icypeasPayload(raw)
	if status < 200 || status >= 300 {
		mapped := status
		if status != http.StatusTooManyRequests && status != http.StatusUnauthorized && status != http.StatusForbidden && status >= 400 && status < 500 {
			mapped = http.StatusBadRequest
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, icypeasMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Icypeas response must be a JSON object.")
	}
	switch req.ActionID {
	case "icypeas.submit_email_search", "icypeas.submit_email_verification", "icypeas.submit_domain_scan":
		item, _ := record["item"].(map[string]any)
		searchID, statusText := "", ""
		if item != nil {
			searchID = providers.ProviderOptionalString(item, "_id")
			statusText = providers.ProviderOptionalString(item, "status")
		}
		return map[string]any{
			"success":          icypeasBool(record["success"]),
			"searchId":         icypeasNullable(searchID),
			"status":           icypeasNullable(statusText),
			"item":             icypeasNullable(item),
			"validationErrors": icypeasObjects(record["validationErrors"]),
			"raw":              record,
		}, nil
	case "icypeas.get_search_item":
		items := icypeasObjects(record["items"])
		var first any
		statusText := ""
		if len(items) > 0 {
			first = items[0]
			if object, ok := items[0].(map[string]any); ok {
				statusText = providers.ProviderOptionalString(object, "status")
			}
		}
		total, validTotal := record["total"].(float64)
		if !validTotal || total < 0 || total != float64(int(total)) {
			total, validTotal = 0, false
		}
		var totalOut any
		if validTotal {
			totalOut = total
		}
		sorts := record["sorts"]
		if _, ok := sorts.([]any); !ok {
			sorts = []any{}
		}
		return map[string]any{
			"success":          icypeasBool(record["success"]),
			"item":             first,
			"items":            items,
			"status":           icypeasNullable(statusText),
			"total":            totalOut,
			"sorts":            sorts,
			"validationErrors": icypeasObjects(record["validationErrors"]),
			"raw":              record,
		}, nil
	case "icypeas.reverse_email_lookup":
		result := ""
		for _, key := range []string{"result", "results", "url"} {
			if text, ok := record[key].(string); ok {
				result = text
				break
			}
		}
		return map[string]any{
			"success":          icypeasBool(record["success"]),
			"searchId":         icypeasNullable(providers.ProviderOptionalString(record, "searchId")),
			"status":           icypeasNullable(providers.ProviderOptionalString(record, "status")),
			"result":           icypeasNullable(result),
			"validationErrors": icypeasObjects(record["validationErrors"]),
			"raw":              record,
		}, nil
	default:
		return map[string]any{"subscription": record, "raw": record}, nil
	}
}

func icypeasRequest(action string, input map[string]any) (string, map[string]any, error) {
	switch action {
	case "icypeas.get_subscription_information":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return "", nil, err
		}
		return "/a/actions/subscription-information", map[string]any{"email": email}, nil
	case "icypeas.submit_email_search":
		domain, err := providers.ProviderInputString(input, "domainOrCompany")
		if err != nil {
			return "", nil, err
		}
		body := map[string]any{"domainOrCompany": domain}
		for _, name := range []string{"firstname", "lastname"} {
			if text := providers.ProviderOptionalString(input, name); text != "" {
				body[name] = text
			}
		}
		if custom, err := icypeasCustom(input); err != nil {
			return "", nil, err
		} else if custom != nil {
			body["custom"] = custom
		}
		return "/email-search", body, nil
	case "icypeas.submit_email_verification":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return "", nil, err
		}
		body := map[string]any{"email": email}
		if custom, err := icypeasCustom(input); err != nil {
			return "", nil, err
		} else if custom != nil {
			body["custom"] = custom
		}
		return "/email-verification", body, nil
	case "icypeas.submit_domain_scan":
		domain, err := providers.ProviderInputString(input, "domainOrCompany")
		if err != nil {
			return "", nil, err
		}
		body := map[string]any{"domainOrCompany": domain}
		if custom, err := icypeasCustom(input); err != nil {
			return "", nil, err
		} else if custom != nil {
			body["custom"] = custom
		}
		return "/domain-search", body, nil
	case "icypeas.get_search_item":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", nil, err
		}
		return "/bulk-single-searchs/read", map[string]any{"id": id}, nil
	case "icypeas.reverse_email_lookup":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return "", nil, err
		}
		return "/reverse-email-lookup", map[string]any{"email": email}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func icypeasCustom(input map[string]any) (map[string]any, error) {
	value, ok := input["custom"]
	if !ok || value == nil {
		return nil, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "custom must be an object.")
	}
	return object, nil
}

func icypeasBool(value any) bool {
	boolean, _ := value.(bool)
	return boolean
}

func icypeasNullable(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	if object, ok := value.(map[string]any); ok && object != nil {
		return object
	}
	return nil
}

func icypeasObjects(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func icypeasPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func icypeasMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return "Icypeas request failed with status " + strconv.Itoa(status)
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	for _, item := range icypeasObjects(record["validationErrors"]) {
		object := item.(map[string]any)
		for _, key := range []string{"humanReadableMessage", "message"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Icypeas request failed with status " + strconv.Itoa(status)
}
