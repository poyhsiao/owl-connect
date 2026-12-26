package productivity

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	oomolConsoleAPIBaseURL             = "https://api.oomol.com"
	oomolConsoleConnectorBaseURL       = "https://connector.oomol.com"
	oomolConsoleInsightBaseURL         = "https://insight.oomol.com"
	oomolConsoleRelationControlBaseURL = "https://relation-control.oomol.com"
	oomolConsoleExcludedMetering       = "SERVICE_OOMOL_CONNECTOR:service-fusion-api-free,SERVICE_OOMOL_CONNECTOR:service-fusion-api,SERVICE_OOMOL_CONNECTOR:fusion-api,SERVICE_AUTH_LINK:service-fusion-api-free,SERVICE_AUTH_LINK:service-fusion-api,SERVICE_AUTH_LINK:fusion-api"
	oomolConsoleMaxBalancePages        = 100
)

type oomolConsoleExecutor struct {
	client                 *http.Client
	apiBaseURL             string
	connectorBaseURL       string
	insightBaseURL         string
	relationControlBaseURL string
}

func NewOomolConsoleExecutor() *oomolConsoleExecutor {
	return &oomolConsoleExecutor{
		client:                 http.DefaultClient,
		apiBaseURL:             oomolConsoleAPIBaseURL,
		connectorBaseURL:       oomolConsoleConnectorBaseURL,
		insightBaseURL:         oomolConsoleInsightBaseURL,
		relationControlBaseURL: oomolConsoleRelationControlBaseURL,
	}
}

type oomolConsoleCredential struct {
	APIKey string `json:"apiKey"`
	TeamID string `json:"teamId"`
}

type oomolConsoleResponse struct {
	data   any
	header http.Header
}

func (e *oomolConsoleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential oomolConsoleCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The OOMOL Console Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	teamID := strings.TrimSpace(credential.TeamID)
	if !oomolConsoleActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	requireTeam := func() error {
		if teamID == "" {
			return contract.Errorf(contract.ErrInvalidInput, "current OOMOL team scope is required.")
		}
		return nil
	}
	call := func(endpoint, method, path string, query url.Values, body any, withTeam bool, headers map[string]string) (*oomolConsoleResponse, error) {
		if withTeam {
			if err := requireTeam(); err != nil {
				return nil, err
			}
		}
		return e.request(ctx, endpoint, method, path, query, body, apiKey, teamID, withTeam, headers)
	}

	switch req.ActionID {
	case "oomol_console.get_current_scope":
		if err := requireTeam(); err != nil {
			return nil, err
		}
		response, err := call("relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID), nil, nil, false, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"scope": map[string]any{"kind": "team", "team": response.data}}, nil
	case "oomol_console.list_teams":
		response, err := call("relationControl", http.MethodGet, "/v1/me/teams", nil, nil, false, nil)
		if err != nil {
			return nil, err
		}
		record, ok := response.data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console team list is not an object.")
		}
		teams, _ := record["teams"].([]any)
		sort.SliceStable(teams, func(i, j int) bool {
			left, _ := teams[i].(map[string]any)
			right, _ := teams[j].(map[string]any)
			leftSystem, _ := left["system_created"].(bool)
			rightSystem, _ := right["system_created"].(bool)
			return !leftSystem && rightSystem
		})
		return map[string]any{"teams": teams}, nil
	case "oomol_console.get_team_summary":
		if err := requireTeam(); err != nil {
			return nil, err
		}
		teamResponse, err := call("relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID), nil, nil, false, nil)
		if err != nil {
			return nil, err
		}
		membersResponse, err := call("relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID)+"/members", nil, nil, false, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"team": teamResponse.data, "members": oomolConsoleSummarizeMembers(membersResponse.data)}, nil
	case "oomol_console.get_balance":
		balance, err := e.oomolConsoleBalance(ctx, apiKey)
		if err != nil {
			return nil, err
		}
		return map[string]any{"scope": "account", "items": balance["items"], "nextToken": balance["nextToken"], "total": balance["total"], "deficit": balance["deficit"]}, nil
	case "oomol_console.get_billing_summary":
		days, utcOffset := oomolConsolePeriod(req.Input)
		periodStart := time.Now().UnixMilli() - int64(days*24*60*60*1000)
		balance, err := e.oomolConsoleBalance(ctx, apiKey)
		if err != nil {
			return nil, err
		}
		billing, err := e.oomolConsoleStats(ctx, apiKey, "insight", "/v2/stats/billing", url.Values{
			"granularity": {"daily"}, "startTime": {strconv.FormatInt(periodStart, 10)},
			"endTime": {strconv.FormatInt(time.Now().UnixMilli(), 10)}, "utcOffset": {strconv.FormatFloat(utcOffset, 'f', -1, 64)},
		})
		if err != nil {
			return nil, err
		}
		metering, err := e.oomolConsoleMetering(ctx, apiKey, days, utcOffset)
		if err != nil {
			return nil, err
		}
		items, _ := balance["items"].([]any)
		general, scoped := make([]string, 0), make([]string, 0)
		for _, item := range items {
			lot, _ := item.(map[string]any)
			credit, _ := lot["currentCredit"].(string)
			scope, _ := lot["serviceScope"].(string)
			switch scope {
			case "GENERAL":
				general = append(general, credit)
			case "SERVICE_AUTH_LINK":
			default:
				scoped = append(scoped, credit)
			}
		}
		total, _ := billing["total"].(map[string]any)
		totalCredit, _ := total["totalCredit"].(string)
		meteringTotal, _ := metering["total"].(map[string]any)
		return map[string]any{
			"scope": "account", "period": map[string]any{"days": days, "utcOffset": utcOffset},
			"generalBalanceCredit":  oomolConsoleSumDecimals(general),
			"scopedAllowanceCredit": oomolConsoleSumDecimals(scoped),
			"deficit":               balance["deficit"], "spentCredit": totalCredit,
			"meteredEvents": meteringTotal["eventCount"],
		}, nil
	case "oomol_console.get_usage_breakdown":
		days, utcOffset := oomolConsolePeriod(req.Input)
		metering, err := e.oomolConsoleMetering(ctx, apiKey, days, utcOffset)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"scope": "account"}
		for key, value := range metering {
			out[key] = value
		}
		return out, nil
	case "oomol_console.list_members":
		if err := requireTeam(); err != nil {
			return nil, err
		}
		response, err := call("relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID)+"/members", nil, nil, false, nil)
		if err != nil {
			return nil, err
		}
		record, ok := response.data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console team members is not an object.")
		}
		members, _ := record["members"].([]any)
		return map[string]any{"members": e.oomolConsoleEnrichMembers(ctx, apiKey, members)}, nil
	case "oomol_console.list_team_connections":
		if err := requireTeam(); err != nil {
			return nil, err
		}
		response, err := call("connector", http.MethodGet, "/v1/apps", nil, nil, true, nil)
		if err != nil {
			return nil, err
		}
		items, ok := response.data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console connection list is not an array.")
		}
		connections := make([]any, 0, len(items))
		for _, item := range items {
			connections = append(connections, oomolConsoleParseConnection(item))
		}
		return map[string]any{"connections": connections}, nil
	case "oomol_console.add_member":
		if err := requireTeam(); err != nil {
			return nil, err
		}
		userID, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		_, err = call("relationControl", http.MethodPost, "/v1/teams/"+providers.JSEncode(teamID)+"/members", nil,
			map[string]any{"user_id": userID, "role": "member"}, false, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"added": true, "teamId": teamID, "userId": userID, "role": "member"}, nil
	case "oomol_console.list_connection_executions":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if action := providers.ProviderOptionalString(req.Input, "action"); action != "" {
			query.Set("action", action)
		}
		if cursor := providers.ProviderOptionalString(req.Input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if status := req.Input["status"]; status == "success" || status == "error" {
			query.Set("status", status.(string))
		}
		response, err := call("connector", http.MethodGet, "/v1/connections/by-id/"+providers.JSEncode(appID)+"/executions", query, nil, true, nil)
		if err != nil {
			return nil, err
		}
		return response.data, nil
	case "oomol_console.list_connection_permission_groups":
		appID, err := providers.ProviderInputString(req.Input, "appId")
		if err != nil {
			return nil, err
		}
		context, err := e.oomolConsolePermissionContext(ctx, apiKey, teamID, appID)
		if err != nil {
			return nil, err
		}
		return e.oomolConsolePermissionSnapshot(ctx, apiKey, context), nil
	default:
		return e.oomolConsoleMutatePermissions(ctx, apiKey, teamID, req.ActionID, req.Input)
	}
}

var oomolConsoleActionNames = map[string]bool{
	"oomol_console.get_current_scope":                          true,
	"oomol_console.list_teams":                                 true,
	"oomol_console.get_team_summary":                           true,
	"oomol_console.get_balance":                                true,
	"oomol_console.get_billing_summary":                        true,
	"oomol_console.get_usage_breakdown":                        true,
	"oomol_console.list_members":                               true,
	"oomol_console.list_team_connections":                      true,
	"oomol_console.add_member":                                 true,
	"oomol_console.list_connection_executions":                 true,
	"oomol_console.list_connection_permission_groups":          true,
	"oomol_console.update_connection_default_permission_group": true,
	"oomol_console.create_connection_permission_group":         true,
	"oomol_console.update_connection_permission_group":         true,
	"oomol_console.delete_connection_permission_group":         true,
}

func (e *oomolConsoleExecutor) request(
	ctx context.Context, endpoint, method, path string, query url.Values, body any,
	apiKey, teamID string, withTeam bool, extra map[string]string,
) (*oomolConsoleResponse, error) {
	base := e.apiBaseURL
	switch endpoint {
	case "connector":
		base = e.connectorBaseURL
	case "insight":
		base = e.insightBaseURL
	case "relationControl":
		base = e.relationControlBaseURL
	}
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + apiKey}
	if withTeam {
		headers["x-oo-team-id"] = teamID
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	for key, value := range extra {
		headers[key] = value
	}
	responseHeader := http.Header{}
	call := providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers, ResponseHeader: &responseHeader, Timeout: 15 * time.Second,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := oomolConsoleErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, apiKey)
	}
	if record, ok := payload.(map[string]any); ok && record["success"] == true {
		if data, exists := record["data"]; exists {
			payload = data
		}
	}

	return &oomolConsoleResponse{data: payload, header: responseHeader}, nil
}

func (e *oomolConsoleExecutor) oomolConsoleBalance(ctx context.Context, apiKey string) (map[string]any, error) {
	pages := make([]any, 0)
	seen := map[string]bool{}
	var nextToken string
	var total, deficit any
	for range oomolConsoleMaxBalancePages {
		query := url.Values{}
		if nextToken != "" {
			query.Set("nextToken", nextToken)
		}
		response, err := e.request(ctx, "insight", http.MethodGet, "/v1/balance/available", query, nil, apiKey, "", false, nil)
		if err != nil {
			return nil, err
		}
		record, ok := response.data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console available balance is not an object.")
		}
		items, ok := record["items"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console available balance items are invalid.")
		}
		pages = append(pages, items...)
		token, _ := record["nextToken"].(string)
		if total == nil {
			total = record["total"]
			deficit = record["deficit"]
		}
		if token == "" {
			return map[string]any{"items": pages, "nextToken": nil, "total": total, "deficit": deficit}, nil
		}
		if seen[token] {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console available balance pagination repeated a nextToken.")
		}
		seen[token] = true
		nextToken = token
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console available balance exceeded the pagination limit.")
}

func oomolConsolePeriod(input map[string]any) (float64, float64) {
	days := 30.0
	if value, ok, err := providers.ProviderOptionalNumber(input, "days"); err == nil && ok {
		days = value
	}
	utcOffset := 0.0
	if value, ok, err := providers.ProviderOptionalNumber(input, "utcOffset"); err == nil && ok {
		utcOffset = value
	}

	return days, utcOffset
}

func (e *oomolConsoleExecutor) oomolConsoleStats(ctx context.Context, apiKey, endpoint, path string, query url.Values) (map[string]any, error) {
	response, err := e.request(ctx, endpoint, http.MethodGet, path, query, nil, apiKey, "", false, nil)
	if err != nil {
		return nil, err
	}
	record, ok := response.data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console stats response is not an object.")
	}

	return record, nil
}

func (e *oomolConsoleExecutor) oomolConsoleMetering(ctx context.Context, apiKey string, days, utcOffset float64) (map[string]any, error) {
	end := time.Now().UnixMilli()
	start := end - int64(days*24*60*60*1000)
	query := url.Values{
		"granularity": {"daily"}, "startTime": {strconv.FormatInt(start, 10)},
		"endTime": {strconv.FormatInt(end, 10)}, "utcOffset": {strconv.FormatFloat(utcOffset, 'f', -1, 64)},
		"excludeSubjects": {oomolConsoleExcludedMetering},
	}
	record, err := e.oomolConsoleStats(ctx, apiKey, "insight", "/v2/stats/metering", query)
	if err != nil {
		return nil, err
	}
	items, _ := record["items"].([]any)
	return map[string]any{
		"effectiveRange": record["effectiveRange"], "dataAsOf": record["dataAsOf"],
		"granularity": record["granularity"], "items": items,
		"total": record["total"], "sourceTotals": record["sourceTotals"], "subjectTotals": record["subjectTotals"],
	}, nil
}

func oomolConsoleSumDecimals(values []string) string {
	scale := 0
	parsed := make([]*big.Int, 0, len(values))
	for _, value := range values {
		integer, s, ok := oomolConsoleParseDecimal(value)
		if !ok {
			continue
		}
		parsed = append(parsed, integer)
		if s > scale {
			scale = s
		}
	}
	total := big.NewInt(0)
	for _, integer := range parsed {
		total.Add(total, new(big.Int).Mul(integer, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)))
	}
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	quotient, remainder := new(big.Int).QuoRem(total, divisor, new(big.Int))
	text := quotient.String()
	if scale == 0 {
		return text
	}
	fraction := strings.TrimRight(strings.TrimLeft(remainder.String(), "0")+"0000000000"[:scale], "0")
	if fraction == "" {
		return text
	}

	return text + "." + fraction
}

func oomolConsoleParseDecimal(value string) (*big.Int, int, bool) {
	trimmed := strings.TrimSpace(value)
	negative := strings.HasPrefix(trimmed, "-")
	trimmed = strings.TrimPrefix(strings.TrimPrefix(trimmed, "-"), "+")
	parts := strings.Split(trimmed, ".")
	if len(parts) > 2 || trimmed == "" || parts[0] == "" && len(parts) == 1 {
		return nil, 0, false
	}
	digits := parts[0]
	scale := 0
	if len(parts) == 2 {
		digits += parts[1]
		scale = len(parts[1])
	}
	for _, char := range digits {
		if char < '0' || char > '9' {
			return nil, 0, false
		}
	}
	integer, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return nil, 0, false
	}
	if negative {
		integer.Neg(integer)
	}

	return integer, scale, true
}

func oomolConsoleSummarizeMembers(data any) map[string]any {
	record, _ := data.(map[string]any)
	items, _ := record["members"].([]any)
	summary := map[string]any{"total": len(items), "active": 0, "disabled": 0, "users": 0, "serviceAccounts": 0}
	for _, item := range items {
		member, _ := item.(map[string]any)
		disabled, _ := member["disable"].(bool)
		if disabled {
			summary["disabled"] = summary["disabled"].(int) + 1
		} else {
			summary["active"] = summary["active"].(int) + 1
		}
		if member["user_type"] == "service_account" || member["user_type"] == "service-account" {
			summary["serviceAccounts"] = summary["serviceAccounts"].(int) + 1
		} else {
			summary["users"] = summary["users"].(int) + 1
		}
	}

	return summary
}

func (e *oomolConsoleExecutor) oomolConsoleEnrichMembers(ctx context.Context, apiKey string, members []any) []any {
	userIDs := make([]string, 0)
	serviceIDs := make([]string, 0)
	for _, item := range members {
		member, _ := item.(map[string]any)
		name, _ := member["name"].(string)
		if strings.TrimSpace(name) != "" {
			continue
		}
		id, _ := member["user_id"].(string)
		if member["user_type"] == "service_account" || member["user_type"] == "service-account" {
			serviceIDs = append(serviceIDs, id)
		} else {
			userIDs = append(userIDs, id)
		}
	}
	names := map[string]string{}
	if len(userIDs) > 0 {
		query := url.Values{}
		for _, id := range userIDs {
			query.Add("user_ids", id)
		}
		if response, err := e.request(ctx, "api", http.MethodGet, "/v1/users/summaries", query, nil, apiKey, "", false, nil); err == nil {
			if summaries, ok := response.data.(map[string]any); ok {
				for _, id := range userIDs {
					summary, _ := summaries[id].(map[string]any)
					nickname, _ := summary["nickname"].(string)
					username, _ := summary["username"].(string)
					if nickname != "" {
						names[id] = nickname
					} else if username != "" {
						names[id] = username
					}
				}
			}
		}
	}
	if len(serviceIDs) > 0 {
		if response, err := e.request(ctx, "api", http.MethodGet, "/v1/service-accounts", nil, nil, apiKey, "", false, nil); err == nil {
			if record, ok := response.data.(map[string]any); ok {
				if accounts, ok := record["service_accounts"].([]any); ok {
					for _, item := range accounts {
						account, _ := item.(map[string]any)
						id, _ := account["id"].(string)
						name, _ := account["name"].(string)
						if id != "" && name != "" {
							names[id] = name
						}
					}
				}
			}
		}
	}
	out := make([]any, 0, len(members))
	for _, item := range members {
		member, _ := item.(map[string]any)
		name, _ := member["name"].(string)
		if strings.TrimSpace(name) == "" {
			id, _ := member["user_id"].(string)
			if enriched, ok := names[id]; ok {
				copy := make(map[string]any, len(member)+1)
				for key, value := range member {
					copy[key] = value
				}
				copy["name"] = enriched
				out = append(out, copy)
				continue
			}
		}
		out = append(out, item)
	}

	return out
}

func oomolConsoleParseConnection(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	id, _ := record["id"].(string)
	service, _ := record["service"].(string)
	displayName, _ := record["displayName"].(string)
	alias := record["alias"]
	accountLabel := record["accountLabel"]
	status := record["status"]
	if status != nil && status != "active" && status != "reauth_required" && status != "error" && status != "disconnected" {
		status = nil
	}
	isDefault, _ := record["isDefault"].(bool)

	return map[string]any{
		"appId": id, "service": service, "displayName": displayName, "alias": alias,
		"accountLabel": accountLabel, "status": status, "isDefault": isDefault,
	}
}

type oomolPermissionGrant struct {
	triggerPermission any
	actionPermission  map[string]any
	appAccessConfig   map[string]any
}

type oomolPermissionGroup struct {
	groupID   string
	name      string
	memberIDs []string
	grant     oomolPermissionGrant
}

type oomolPermissionState struct {
	sourceFormat string
	defaultGrant oomolPermissionGrant
	groups       []oomolPermissionGroup
}

type oomolPermissionContext struct {
	teamID   string
	appID    string
	service  string
	members  []string
	actions  []map[string]any
	policy   map[string]any
	revision string
	state    oomolPermissionState
}

func (e *oomolConsoleExecutor) oomolConsolePermissionContext(ctx context.Context, apiKey, teamID, appID string) (*oomolPermissionContext, error) {
	if teamID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "current OOMOL team scope is required.")
	}
	teamResponse, err := e.request(ctx, "relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID), nil, nil, apiKey, "", false, nil)
	if err != nil {
		return nil, err
	}
	team, _ := teamResponse.data.(map[string]any)
	if team["role"] != "creator" && team["role"] != "admin" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Connection permission groups require a team creator or administrator.")
	}
	connectionResponse, err := e.request(ctx, "connector", http.MethodGet, "/v1/connections/by-id/"+providers.JSEncode(appID), nil, nil, apiKey, teamID, true, nil)
	if err != nil {
		return nil, err
	}
	connection := oomolConsoleParseConnection(connectionResponse.data)
	if connection["appId"] != appID {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console Connection.id does not match the requested appId.")
	}
	membersResponse, err := e.request(ctx, "relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID)+"/members", nil, nil, apiKey, "", false, nil)
	if err != nil {
		return nil, err
	}
	membersRecord, _ := membersResponse.data.(map[string]any)
	memberItems, _ := membersRecord["members"].([]any)
	members := make([]string, 0, len(memberItems))
	for _, item := range memberItems {
		member, _ := item.(map[string]any)
		id, _ := member["user_id"].(string)
		members = append(members, id)
	}
	policyResponse, err := e.request(ctx, "relationControl", http.MethodGet, "/v1/teams/"+providers.JSEncode(teamID)+"/app-access", nil, nil, apiKey, "", false, nil)
	if err != nil {
		return nil, err
	}
	revision := strings.TrimSpace(policyResponse.header.Get("ETag"))
	if revision == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console team app-access did not return an ETag revision.")
	}
	policy, ok := policyResponse.data.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console team app-access is not an object.")
	}
	state, ok := oomolConsoleParsePermissionGroups(policy, appID, connection["service"].(string), members)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console connection permission groups are malformed and need repair.")
	}
	actionsResponse, err := e.request(ctx, "connector", http.MethodGet, "/v1/actions", url.Values{"service": {connection["service"].(string)}}, nil, apiKey, teamID, true, nil)
	if err != nil {
		return nil, err
	}
	actionItems, ok := actionsResponse.data.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console connection action list is not an array.")
	}
	actions := make([]map[string]any, 0, len(actionItems))
	for _, item := range actionItems {
		action, _ := item.(map[string]any)
		actions = append(actions, action)
	}

	return &oomolPermissionContext{
		teamID: teamID, appID: appID, service: connection["service"].(string),
		members: members, actions: actions, policy: policy, revision: revision, state: state,
	}, nil
}

func (e *oomolConsoleExecutor) oomolConsolePermissionSnapshot(ctx context.Context, apiKey string, pc *oomolPermissionContext) map[string]any {
	groups := make([]any, 0, len(pc.state.groups))
	for _, group := range pc.state.groups {
		groups = append(groups, map[string]any{
			"kind": "custom", "groupId": group.groupID, "name": group.name, "memberIds": group.memberIDs,
			"actionPermission":  group.grant.actionPermission,
			"triggerPermission": oomolConsoleEffectiveTriggerPermission(group.grant),
		})
	}
	out := map[string]any{
		"connection": map[string]any{"appId": pc.appID, "service": pc.service},
		"revision":   pc.revision,
		"defaultGroup": map[string]any{
			"kind": "default", "name": "Default permission group", "memberScope": "all", "deletable": false,
			"actionPermission":  pc.state.defaultGrant.actionPermission,
			"triggerPermission": oomolConsoleEffectiveTriggerPermission(pc.state.defaultGrant),
		},
		"groups":           groups,
		"availableActions": pc.actions,
	}
	return out
}

func (e *oomolConsoleExecutor) oomolConsoleMutatePermissions(ctx context.Context, apiKey, teamID, action string, input map[string]any) (any, error) {
	switch action {
	case "oomol_console.update_connection_default_permission_group",
		"oomol_console.create_connection_permission_group",
		"oomol_console.update_connection_permission_group",
		"oomol_console.delete_connection_permission_group":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	appID, err := providers.ProviderInputString(input, "appId")
	if err != nil {
		return nil, err
	}
	expectedRevision, err := providers.ProviderInputString(input, "revision")
	if err != nil {
		return nil, err
	}
	if action == "oomol_console.create_connection_permission_group" || action == "oomol_console.update_connection_permission_group" {
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return nil, err
		}
	}
	if action == "oomol_console.delete_connection_permission_group" || action == "oomol_console.update_connection_permission_group" {
		if _, err := providers.ProviderInputString(input, "groupId"); err != nil {
			return nil, err
		}
	}
	pc, err := e.oomolConsolePermissionContext(ctx, apiKey, teamID, appID)
	if err != nil {
		return nil, err
	}
	if pc.revision != expectedRevision {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Connection permission-group revision is stale; list the permission groups again.")
	}
	if pc.state.defaultGrant.triggerPermission == nil {
		pc.state.defaultGrant.triggerPermission = oomolConsoleEffectiveTriggerPermission(pc.state.defaultGrant)
	}
	var createdGroupID, updatedGroupID, deletedGroupID string
	var affectedMemberIDs []string
	switch action {
	case "oomol_console.update_connection_default_permission_group":
		grant, err := oomolConsoleParseActionPermission(input["actionPermission"], pc.actions)
		if err != nil {
			return nil, err
		}
		pc.state.defaultGrant.actionPermission = grant
		if input["triggerPermission"] != nil {
			trigger, err := oomolConsoleParseTriggerPermission(ctx, e, apiKey, pc.teamID, pc.service, input["triggerPermission"])
			if err != nil {
				return nil, err
			}
			pc.state.defaultGrant.triggerPermission = trigger
		}
	case "oomol_console.create_connection_permission_group":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		memberIDs, err := oomolConsoleParseMemberIDs(input["memberIds"], pc.members)
		if err != nil {
			return nil, err
		}
		actionPermission, err := oomolConsoleParseActionPermission(input["actionPermission"], pc.actions)
		if err != nil {
			return nil, err
		}
		trigger := any(map[string]any{"mode": "none"})
		if input["triggerPermission"] != nil {
			trigger, err = oomolConsoleParseTriggerPermission(ctx, e, apiKey, pc.teamID, pc.service, input["triggerPermission"])
			if err != nil {
				return nil, err
			}
		}
		createdGroupID = oomolConsoleNewGroupID()
		pc.state.groups = append(pc.state.groups, oomolPermissionGroup{
			groupID: createdGroupID, name: name, memberIDs: memberIDs,
			grant: oomolPermissionGrant{triggerPermission: trigger, actionPermission: actionPermission},
		})
		pc.state = oomolConsoleReplaceGroupMembers(pc.state, createdGroupID, memberIDs)
	case "oomol_console.update_connection_permission_group", "oomol_console.delete_connection_permission_group":
		groupID, err := providers.ProviderInputString(input, "groupId")
		if err != nil {
			return nil, err
		}
		index := -1
		for i, group := range pc.state.groups {
			if group.groupID == groupID {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unknown permission group: %s.", groupID)
		}
		if action == "oomol_console.delete_connection_permission_group" {
			deletedGroupID = groupID
			affectedMemberIDs = append([]string(nil), pc.state.groups[index].memberIDs...)
			pc.state.groups = append(pc.state.groups[:index], pc.state.groups[index+1:]...)
		} else {
			name, err := providers.ProviderInputString(input, "name")
			if err != nil {
				return nil, err
			}
			memberIDs, err := oomolConsoleParseMemberIDs(input["memberIds"], pc.members)
			if err != nil {
				return nil, err
			}
			actionPermission, err := oomolConsoleParseActionPermission(input["actionPermission"], pc.actions)
			if err != nil {
				return nil, err
			}
			group := &pc.state.groups[index]
			group.name = name
			if input["triggerPermission"] != nil {
				trigger, err := oomolConsoleParseTriggerPermission(ctx, e, apiKey, pc.teamID, pc.service, input["triggerPermission"])
				if err != nil {
					return nil, err
				}
				group.grant.triggerPermission = trigger
			}
			if group.grant.triggerPermission == nil {
				group.grant.triggerPermission = oomolConsoleEffectiveTriggerPermission(group.grant)
			}
			group.grant.actionPermission = actionPermission
			updatedGroupID = groupID
			pc.state = oomolConsoleReplaceGroupMembers(pc.state, groupID, memberIDs)
		}
	}

	policy, canonicalIDs := oomolConsoleSerializePermissionGroups(pc.policy, pc.appID, pc.service, pc.state)
	write, err := e.request(ctx, "relationControl", http.MethodPut,
		"/v1/teams/"+providers.JSEncode(pc.teamID)+"/app-access", nil, policy, apiKey, "", false,
		map[string]string{"If-Match": pc.revision})
	if err != nil {
		return nil, err
	}
	revision := strings.TrimSpace(write.header.Get("ETag"))
	if revision == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console updated team app-access did not return an ETag revision.")
	}
	writtenPolicy := pc.policy
	if write.data != nil {
		if record, ok := write.data.(map[string]any); ok {
			writtenPolicy = record
		}
	}
	state, ok := oomolConsoleParsePermissionGroups(writtenPolicy, pc.appID, pc.service, pc.members)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OOMOL Console updated Connection permission groups are malformed.")
	}
	pc.policy, pc.revision, pc.state = writtenPolicy, revision, state
	snapshot := e.oomolConsolePermissionSnapshot(ctx, apiKey, pc)
	if createdGroupID != "" {
		snapshot["createdGroupId"] = createdGroupID
	}
	if updatedGroupID != "" {
		if canonical, ok := canonicalIDs[updatedGroupID]; ok {
			snapshot["updatedGroupId"] = canonical
		} else {
			snapshot["updatedGroupId"] = updatedGroupID
		}
	}
	if deletedGroupID != "" {
		snapshot["deletedGroupId"] = deletedGroupID
		snapshot["affectedMemberIds"] = affectedMemberIDs
	}

	return snapshot, nil
}

func oomolConsoleEffectiveTriggerPermission(grant oomolPermissionGrant) any {
	if grant.triggerPermission != nil {
		return grant.triggerPermission
	}
	mode := "none"
	if grant.actionPermission["mode"] == "all" && grant.appAccessConfig == nil {
		mode = "all"
	}

	return map[string]any{"mode": mode}
}

func oomolConsoleParseActionPermission(value any, actions []map[string]any) (map[string]any, error) {
	record, _ := value.(map[string]any)
	mode, _ := record["mode"].(string)
	switch mode {
	case "all", "none":
		return map[string]any{"mode": mode}, nil
	case "selected":
		items, ok := record["actionNames"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "actionPermission is invalid.")
		}
		allowed := map[string]bool{}
		for _, action := range actions {
			if action["name"] != "call_tool" {
				name, _ := action["name"].(string)
				allowed[name] = true
			}
		}
		names := make([]string, 0, len(items))
		for _, item := range items {
			name, ok := item.(string)
			if !ok || strings.TrimSpace(name) == "" || !allowed[name] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Action cannot be selected for this Connection: %v.", item)
			}
			names = append(names, name)
		}
		names = oomolConsoleUniqueSorted(names)
		return map[string]any{"mode": "selected", "actionNames": names}, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "actionPermission is invalid.")
	}
}

func oomolConsoleParseMemberIDs(value any, members []string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "memberIds must be an array.")
	}
	current := map[string]bool{}
	for _, id := range members {
		current[id] = true
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id, ok := item.(string)
		if !ok || strings.TrimSpace(id) == "" || !current[id] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Member does not belong to the current team: %v.", item)
		}
		ids = append(ids, id)
	}

	return oomolConsoleUniqueSorted(ids), nil
}

func oomolConsoleParseTriggerPermission(ctx context.Context, e *oomolConsoleExecutor, apiKey, teamID, service string, value any) (any, error) {
	record, _ := value.(map[string]any)
	mode, _ := record["mode"].(string)
	if mode == "all" || mode == "none" {
		return map[string]any{"mode": mode}, nil
	}
	items, ok := record["triggerIds"].([]any)
	if mode != "selected" || !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "triggerPermission is invalid.")
	}
	response, err := e.request(ctx, "connector", http.MethodGet, "/v1/providers/"+providers.JSEncode(service)+"/trigger-permissions", nil, nil, apiKey, teamID, true, nil)
	if err != nil {
		return nil, err
	}
	available, _ := response.data.([]any)
	allowed := map[string]bool{}
	for _, item := range available {
		record, _ := item.(map[string]any)
		id, _ := record["id"].(string)
		allowed[id] = true
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id, _ := item.(string)
		if !allowed[id] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Trigger cannot be selected for this Connection.")
		}
		ids = append(ids, id)
	}

	return map[string]any{"mode": "selected", "triggerIds": oomolConsoleUniqueSorted(ids)}, nil
}

func oomolConsoleParsePermissionGroups(policy map[string]any, appID, service string, members []string) (oomolPermissionState, bool) {
	roleKey := "role::connector-app:" + appID
	role, exists := policy[roleKey]
	if !exists {
		return oomolPermissionState{
			sourceFormat: "unconfigured",
			defaultGrant: oomolPermissionGrant{actionPermission: map[string]any{"mode": "all"}},
		}, true
	}
	roleRecord, ok := role.(map[string]any)
	if !ok {
		return oomolPermissionState{}, false
	}
	connector, ok := roleRecord["connector"].([]any)
	if !ok || len(connector) == 0 {
		return oomolPermissionState{}, false
	}
	rule, ok := connector[0].(map[string]any)
	if !ok {
		return oomolPermissionState{}, false
	}
	if _, hasEffect := rule["effect"]; hasEffect {
		return oomolPermissionState{}, false
	}
	if rules, ok := rule["permissionRules"]; ok {
		return oomolConsoleParseMultiPermissionGroups(rule, rules, service, members)
	}

	return oomolPermissionState{}, false
}

func oomolConsoleParseMultiPermissionGroups(rule, rawRules any, service string, members []string) (oomolPermissionState, bool) {
	if rule.(map[string]any)["method"] != "POST" || rule.(map[string]any)["provider"] != service {
		return oomolPermissionState{}, false
	}
	permissionRules, ok := rawRules.(map[string]any)
	if !ok {
		return oomolPermissionState{}, false
	}
	defaultGrant, ok := oomolConsoleParseGrant(permissionRules["teamDefault"], service)
	if !ok {
		return oomolPermissionState{}, false
	}
	rawGroupList, ok := permissionRules["rules"].([]any)
	if !ok {
		return oomolPermissionState{}, false
	}
	groups := make([]oomolPermissionGroup, 0, len(rawGroupList))
	byID := map[string]int{}
	for _, item := range rawGroupList {
		record, ok := item.(map[string]any)
		if !ok {
			return oomolPermissionState{}, false
		}
		id, _ := record["id"].(string)
		name, _ := record["name"].(string)
		if strings.TrimSpace(id) == "" || strings.TrimSpace(name) == "" {
			return oomolPermissionState{}, false
		}
		grant, ok := oomolConsoleParseGrant(record, service)
		if !ok {
			return oomolPermissionState{}, false
		}
		if _, exists := byID[id]; exists {
			return oomolPermissionState{}, false
		}
		byID[id] = len(groups)
		groups = append(groups, oomolPermissionGroup{groupID: id, name: name, grant: grant})
	}
	memberSet := map[string]bool{}
	for _, id := range members {
		memberSet[id] = true
	}
	if assignments, ok := permissionRules["assignments"].(map[string]any); ok {
		for memberID, groupID := range assignments {
			id, _ := groupID.(string)
			if memberSet[memberID] {
				if index, exists := byID[id]; exists {
					groups[index].memberIDs = append(groups[index].memberIDs, memberID)
				}
			}
		}
	}
	for i := range groups {
		groups[i].memberIDs = oomolConsoleUniqueSorted(groups[i].memberIDs)
	}

	return oomolPermissionState{sourceFormat: "multi", defaultGrant: defaultGrant, groups: groups}, true
}

func oomolConsoleParseGrant(value any, service string) (oomolPermissionGrant, bool) {
	record, ok := value.(map[string]any)
	if !ok {
		return oomolPermissionGrant{}, false
	}
	grant := oomolPermissionGrant{actionPermission: map[string]any{"mode": "all"}}
	if rawActions, exists := record["actions"]; exists {
		items, ok := rawActions.([]any)
		if !ok {
			return oomolPermissionGrant{}, false
		}
		names := make([]string, 0, len(items))
		seen := map[string]bool{}
		for _, item := range items {
			name, ok := item.(string)
			if !ok || strings.TrimSpace(name) == "" || name == "*" {
				return oomolPermissionGrant{}, false
			}
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			grant.actionPermission = map[string]any{"mode": "none"}
		} else {
			grant.actionPermission = map[string]any{"mode": "selected", "actionNames": oomolConsoleUniqueSorted(names)}
		}
	}
	if rawTriggers, exists := record["triggers"]; exists {
		switch typed := rawTriggers.(type) {
		case string:
			if typed != "*" {
				return oomolPermissionGrant{}, false
			}
			grant.triggerPermission = map[string]any{"mode": "all"}
		case []any:
			ids := make([]string, 0, len(typed))
			seen := map[string]bool{}
			for _, item := range typed {
				id, ok := item.(string)
				if !ok || !strings.HasPrefix(id, service+".") || id == service+".*" || seen[id] {
					return oomolPermissionGrant{}, false
				}
				seen[id] = true
				ids = append(ids, id)
			}
			if len(ids) == 0 {
				grant.triggerPermission = map[string]any{"mode": "none"}
			} else {
				grant.triggerPermission = map[string]any{"mode": "selected", "triggerIds": oomolConsoleUniqueSorted(ids)}
			}
		default:
			return oomolPermissionGrant{}, false
		}
	}
	if config, exists := record["appAccessConfig"]; exists {
		object, ok := config.(map[string]any)
		if !ok {
			return oomolPermissionGrant{}, false
		}
		grant.appAccessConfig = object
	}

	return grant, true
}

func oomolConsoleSerializePermissionGroups(policy map[string]any, appID, service string, state oomolPermissionState) (map[string]any, map[string]string) {
	next := make(map[string]any, len(policy)+1)
	for key, value := range policy {
		next[key] = value
	}
	canonicalIDs := map[string]string{}
	groups := make([]any, 0, len(state.groups))
	assignments := map[string]any{}
	for _, group := range state.groups {
		groupID := strings.TrimSpace(group.groupID)
		canonicalIDs[group.groupID] = groupID
		memberIDs := oomolConsoleUniqueSorted(group.memberIDs)
		rule := map[string]any{"id": groupID, "name": strings.TrimSpace(group.name)}
		for key, value := range oomolConsoleBuildGrant(group.grant) {
			rule[key] = value
		}
		groups = append(groups, rule)
		for _, memberID := range memberIDs {
			assignments[memberID] = groupID
		}
	}
	roleKey := "role::connector-app:" + appID
	previousRole, _ := next[roleKey].(map[string]any)
	if previousRole == nil {
		previousRole = map[string]any{}
	}
	role := make(map[string]any, len(previousRole)+1)
	for key, value := range previousRole {
		role[key] = value
	}
	role["connector"] = []any{map[string]any{
		"app": []any{appID}, "method": "POST", "provider": service,
		"permissionRules": map[string]any{
			"teamDefault": oomolConsoleBuildGrant(state.defaultGrant),
			"rules":       groups,
			"assignments": assignments,
		},
	}}
	next[roleKey] = role
	delete(next, "user::")

	return next, canonicalIDs
}

func oomolConsoleBuildGrant(grant oomolPermissionGrant) map[string]any {
	out := map[string]any{}
	if grant.triggerPermission != nil {
		permission, _ := grant.triggerPermission.(map[string]any)
		switch permission["mode"] {
		case "all":
			out["triggers"] = "*"
		case "none":
			out["triggers"] = []any{}
		default:
			ids, _ := permission["triggerIds"].([]string)
			sorted := oomolConsoleUniqueSorted(ids)
			items := make([]any, 0, len(sorted))
			for _, id := range sorted {
				items = append(items, id)
			}
			out["triggers"] = items
		}
	}
	if grant.actionPermission["mode"] == "none" {
		out["actions"] = []any{}
	} else if grant.actionPermission["mode"] == "selected" {
		names, _ := grant.actionPermission["actionNames"].([]string)
		sorted := oomolConsoleUniqueSorted(names)
		items := make([]any, 0, len(sorted))
		for _, name := range sorted {
			items = append(items, name)
		}
		out["actions"] = items
	}
	if grant.appAccessConfig != nil {
		out["appAccessConfig"] = grant.appAccessConfig
	}

	return out
}

func oomolConsoleReplaceGroupMembers(state oomolPermissionState, groupID string, memberIDs []string) oomolPermissionState {
	selected := map[string]bool{}
	for _, id := range memberIDs {
		selected[id] = true
	}
	groups := make([]oomolPermissionGroup, 0, len(state.groups))
	for _, group := range state.groups {
		if group.groupID == groupID {
			group.memberIDs = oomolConsoleUniqueSorted(memberIDs)
		} else {
			remaining := make([]string, 0, len(group.memberIDs))
			for _, id := range group.memberIDs {
				if !selected[id] {
					remaining = append(remaining, id)
				}
			}
			group.memberIDs = remaining
		}
		groups = append(groups, group)
	}
	state.groups = groups

	return state
}

func oomolConsoleUniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	sort.Strings(out)

	return out
}

func oomolConsoleNewGroupID() string {
	now := time.Now().UnixMilli()
	return "grp-" + strconv.FormatInt(now, 36) + "-" + providers.RandomUUID()
}

func oomolConsoleErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"errorMessage", "message", "detail", "error", "code"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
