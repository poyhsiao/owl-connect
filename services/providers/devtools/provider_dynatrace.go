package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// DynatraceExecutor implements Dynatrace problem and entity read actions.
type DynatraceExecutor struct {
	Client              *http.Client
	EnvironmentURL      string
	AllowPrivateNetwork bool
}

func NewDynatraceExecutor() *DynatraceExecutor { return &DynatraceExecutor{} }

func (e *DynatraceExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DynatraceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dynatrace.list_problems", "dynatrace.list_entities", "dynatrace.get_entity":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential struct {
		APIKey         string `json:"apiKey"`
		EnvironmentURL string `json:"environmentUrl"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Dynatrace Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Dynatrace Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Dynatrace Connection credential needs an apiKey.")
	}
	environmentURL, err := dynatraceNormalizeEnvironment(credential.EnvironmentURL, e.AllowPrivateNetwork || providers.AllowPrivateNetwork() || e.EnvironmentURL != "")
	if err != nil {
		return nil, err
	}
	if e.EnvironmentURL != "" {
		environmentURL = e.EnvironmentURL
	}
	headers := map[string]string{"Authorization": "Api-Token " + apiKey}

	switch req.ActionID {
	case "dynatrace.list_problems":
		query, err := dynatraceQuery(req.Input, []string{"problemSelector", "entitySelector", "nextPageKey", "pageSize", "from", "to", "fields"})
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, headers, apiKey, environmentURL+"/api/v2/problems", query)
		if err != nil {
			return nil, err
		}
		items, err := dynatraceArray(record["problems"])
		if err != nil {
			return nil, err
		}
		problems := make([]any, 0, len(items))
		for _, item := range items {
			entry, err := dynatraceObject(item)
			if err != nil {
				return nil, err
			}
			problems = append(problems, dynatraceProblem(entry))
		}

		return dynatraceCollection(map[string]any{"problems": problems}, record), nil
	case "dynatrace.list_entities":
		query, err := dynatraceQuery(req.Input, []string{"entitySelector", "nextPageKey", "pageSize", "fields"})
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, headers, apiKey, environmentURL+"/api/v2/entities", query)
		if err != nil {
			return nil, err
		}
		items, err := dynatraceArray(record["entities"])
		if err != nil {
			return nil, err
		}
		entities := make([]any, 0, len(items))
		for _, item := range items {
			entry, err := dynatraceObject(item)
			if err != nil {
				return nil, err
			}
			entities = append(entities, dynatraceEntity(entry))
		}

		return dynatraceCollection(map[string]any{"entities": entities}, record), nil
	default:
		entityID, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if fields := providers.ProviderOptionalString(req.Input, "fields"); fields != "" {
			query.Set("fields", fields)
		}
		record, err := e.request(ctx, headers, apiKey, environmentURL+"/api/v2/entities/"+providers.JSEncode(entityID), query)
		if err != nil {
			return nil, err
		}

		return map[string]any{"entity": dynatraceEntity(record), "raw": record}, nil
	}
}

func (e *DynatraceExecutor) request(ctx context.Context, headers map[string]string, secret, endpoint string, query url.Values) (map[string]any, error) {
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dynatraceErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Dynatrace request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dynatrace returned a non-object payload")
	}

	return record, nil
}

func dynatraceNormalizeEnvironment(raw string, allowPrivate bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Dynatrace Connection environmentUrl must be an HTTPS URL.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Dynatrace Connection environmentUrl must be a public address.")
		}
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	segments := []string{}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	if len(segments) >= 2 && segments[0] == "e" {
		parsed.Path = "/e/" + segments[1]
	} else {
		parsed.Path = ""
	}

	return strings.TrimRight(parsed.String(), "/"), nil
}

func dynatraceQuery(input map[string]any, fields []string) (url.Values, error) {
	query := url.Values{}
	for _, name := range fields {
		value, exists := input[name]
		if !exists || value == nil {
			continue
		}
		if name == "pageSize" {
			number, ok, err := providers.ProviderOptionalInt(input, name)
			if err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be an integer.")
			}
			query.Set(name, strconv.Itoa(number))
			continue
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
		}
		query.Set(name, text)
	}

	return query, nil
}

func dynatraceErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func dynatraceObject(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dynatrace response item must be an object")
	}

	return record, nil
}

func dynatraceArray(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dynatrace response field must be an array")
	}

	return items, nil
}

func dynatraceNullableString(record map[string]any, key string) any {
	if text, ok := record[key].(string); ok && text != "" {
		return text
	}

	return nil
}

func dynatraceNullableInt(value any) any {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": value}, "v")
	if err != nil || !ok {
		return nil
	}

	return number
}

func dynatraceProblem(record map[string]any) map[string]any {
	return map[string]any{
		"problemId": dynatraceNullableString(record, "problemId"), "displayId": dynatraceNullableString(record, "displayId"),
		"title": dynatraceNullableString(record, "title"), "status": dynatraceNullableString(record, "status"),
		"severityLevel": dynatraceNullableString(record, "severityLevel"), "raw": record,
	}
}

func dynatraceEntity(record map[string]any) map[string]any {
	return map[string]any{
		"entityId":    dynatraceNullableString(record, "entityId"),
		"displayName": dynatraceNullableString(record, "displayName"),
		"type":        dynatraceNullableString(record, "type"), "raw": record,
	}
}

func dynatraceCollection(out, record map[string]any) map[string]any {
	out["totalCount"] = dynatraceNullableInt(record["totalCount"])
	out["pageSize"] = dynatraceNullableInt(record["pageSize"])
	out["nextPageKey"] = dynatraceNullableString(record, "nextPageKey")
	out["raw"] = record

	return out
}
