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

const (
	makeDefaultZoneURL = "https://eu1.make.com"
	makeAPIVersionPath = "/api/v2"
)

type makeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMakeExecutor() *makeExecutor {
	return &makeExecutor{client: http.DefaultClient}
}

type makeCredential struct {
	apiKey  string
	zoneURL string
}

func (e *makeExecutor) resolveCredential(credentials string) (makeCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Make")
	if err != nil {
		return makeCredential{}, err
	}
	var parsed struct {
		ZoneURL string `json:"zoneUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return makeCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Make Connection credential must be JSON with an apiKey.")
	}
	zoneURL, err := makeNormalizeZoneURL(parsed.ZoneURL)
	if err != nil {
		return makeCredential{}, err
	}
	if e.baseURL != "" {
		zoneURL = e.baseURL
	}

	return makeCredential{apiKey: apiKey, zoneURL: zoneURL}, nil
}

func makeNormalizeZoneURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		raw = makeDefaultZoneURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Make Connection zoneUrl must be an https URL.")
	}
	if parsed.User != nil || parsed.Port() != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Make Connection zoneUrl must not include credentials, port, query, or fragment.")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "make.com" && !strings.HasSuffix(host, ".make.com") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Make Connection zoneUrl must use an official make.com host.")
	}

	return "https://" + parsed.Host, nil
}

func (e *makeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": "Token " + credential.apiKey},
		Method:  http.MethodGet,
	}
	var query url.Values
	base := credential.zoneURL + makeAPIVersionPath
	switch req.ActionID {
	case "make.get_current_user":
		call.URL = base + "/users/me"
		query = makeQuery(req.Input, []string{"includeInvitedOrg"}, nil, map[string]string{"cols": "cols[]"}, false)
	case "make.get_current_authorization":
		call.URL = base + "/users/me/current-authorization"
	case "make.list_teams":
		call.URL = base + "/teams"
		query = makeQuery(req.Input, nil, []string{"organizationId"}, nil, true)
	case "make.list_scenarios":
		hasTeam := req.Input["teamId"] != nil
		hasOrg := req.Input["organizationId"] != nil
		if hasTeam == hasOrg {
			return nil, contract.Errorf(contract.ErrInvalidInput, "provide exactly one of teamId or organizationId")
		}
		call.URL = base + "/scenarios"
		query = makeQuery(req.Input, []string{"isActive", "concept"}, []string{"teamId", "organizationId", "folderId"},
			map[string]string{"ids": "id[]", "cols": "cols[]"}, true)
		if value := req.Input["type"]; value != nil {
			query.Set("type", providers.ProviderQueryString(value))
		}
	case "make.get_scenario":
		id, err := makePositiveID(req.Input, "scenarioId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/scenarios/" + id
		query = makeQuery(req.Input, nil, nil, map[string]string{"cols": "cols[]"}, false)
	case "make.activate_scenario", "make.deactivate_scenario":
		id, err := makePositiveID(req.Input, "scenarioId")
		if err != nil {
			return nil, err
		}
		suffix := "stop"
		if req.ActionID == "make.activate_scenario" {
			suffix = "start"
		}
		call.Method, call.URL = http.MethodPost, base+"/scenarios/"+id+"/"+suffix
	case "make.run_scenario_once":
		id, err := makePositiveID(req.Input, "scenarioId")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPost, base+"/scenarios/"+id+"/run"
		call.Body = providers.ProviderCompactMap(providers.ProviderPickMap(req.Input, "data", "responsive", "callbackUrl"))
	case "make.get_scenario_usage":
		id, err := makePositiveID(req.Input, "scenarioId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/scenarios/" + id + "/usage"
		query = makeQuery(req.Input, []string{"organizationTimezone"}, nil, nil, false)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Make", credential.apiKey, false)
	if err != nil {
		return nil, err
	}
	record, err := providers.ProviderJSONObject(raw, "Make response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.apiKey)
	}
	switch req.ActionID {
	case "make.get_current_user":
		user, _ := record["authUser"].(map[string]any)
		if user == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid make current user response")
		}
		return map[string]any{"user": user, "raw": record}, nil
	case "make.get_current_authorization":
		authorization, _ := record["authorization"].(map[string]any)
		if authorization == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid make authorization response")
		}
		return map[string]any{"authorization": authorization, "raw": record}, nil
	case "make.list_teams":
		return map[string]any{"teams": makeRequiredArray(record, "teams"), "pg": record["pg"], "raw": record}, nil
	case "make.list_scenarios":
		return map[string]any{"scenarios": makeRequiredArray(record, "scenarios"), "pg": record["pg"], "raw": record}, nil
	case "make.get_scenario":
		scenario, _ := record["scenario"].(map[string]any)
		if scenario == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid make scenario response")
		}
		return map[string]any{"scenario": scenario, "raw": record}, nil
	case "make.activate_scenario", "make.deactivate_scenario":
		return map[string]any{"success": true, "raw": record}, nil
	case "make.run_scenario_once":
		return map[string]any{"executionId": record["executionId"], "status": record["status"], "raw": record}, nil
	default:
		return map[string]any{"usage": makeRequiredArray(record, "data"), "raw": record}, nil
	}
}

func makePositiveID(input map[string]any, field string) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil || !ok || value <= 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return strconv.Itoa(value), nil
}

func makeRequiredArray(record map[string]any, key string) []any {
	items, ok := record[key].([]any)
	if !ok {
		return []any{}
	}

	return items
}

func makeQuery(input map[string]any, boolKeys, intKeys []string, arrayKeys map[string]string, pagination bool) url.Values {
	query := url.Values{}
	for _, key := range append(append([]string{}, boolKeys...), intKeys...) {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	for inputKey, queryKey := range arrayKeys {
		items, ok := input[inputKey].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			query.Add(queryKey, providers.ProviderQueryString(item))
		}
	}
	if pagination {
		for inputKey, queryKey := range map[string]string{
			"offset": "pg[offset]", "limit": "pg[limit]", "sortBy": "pg[sortBy]", "sortDir": "pg[sortDir]",
		} {
			if value := input[inputKey]; value != nil {
				query.Set(queryKey, providers.ProviderQueryString(value))
			}
		}
	}

	return query
}
