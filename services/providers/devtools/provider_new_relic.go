package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	newRelicAPIBaseURL   = "https://api.newrelic.com"
	newRelicGraphQLURL   = "https://api.newrelic.com/graphql"
	newRelicDashboardSel = "guid name description createdAt updatedAt permissions owner { email userId } pages { guid name description createdAt updatedAt widgets { id title rawConfiguration visualization { id } layout { row column width height } } }"
)

type newRelicExecutor struct {
	client  *http.Client
	baseURL string
	graphQL string
}

func NewNewRelicExecutor() *newRelicExecutor {
	return &newRelicExecutor{
		client:  http.DefaultClient,
		baseURL: newRelicAPIBaseURL,
		graphQL: newRelicGraphQLURL,
	}
}

// newRelicEnum marks a GraphQL enum value so it is emitted unquoted.
type newRelicEnum string

var newRelicEnumPattern = regexp.MustCompile(`^[A-Z0-9_]+$`)

func (e *newRelicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !newRelicActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "New Relic", providers.APIKeyHeader("Api-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "new_relic.get_current_user":
		data, err := e.graphql(ctx, auth.HeaderValue, secret, `query { actor { user { id email name } } }`)
		if err != nil {
			return nil, err
		}
		actor, _ := data["actor"].(map[string]any)
		user, _ := actor["user"].(map[string]any)
		return map[string]any{"user": newRelicCompact(map[string]any{
			"id": user["id"], "email": user["email"], "name": user["name"],
		})}, nil
	case "new_relic.search_entities":
		query := providers.ProviderOptionalString(req.Input, "query")
		cursor := providers.ProviderOptionalString(req.Input, "cursor")
		if query == "" {
			query = newRelicEntitySearchQueryBuilder(req.Input["queryBuilder"])
			if query == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "query or queryBuilder is required.")
			}
		}
		args := "query: " + newRelicLiteral(query)
		if cursor != "" {
			args += ", cursor: " + newRelicLiteral(cursor)
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`query { actor { entitySearch(%s) { query results { nextCursor entities { guid name accountId domain type alertSeverity tags { key values } } } } } }`, args))
		if err != nil {
			return nil, err
		}
		return newRelicSearchResult(data, "entities", query), nil
	case "new_relic.execute_nrql_query":
		accountID, err := newRelicPositiveInt(req.Input, "accountId")
		if err != nil {
			return nil, err
		}
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		args := "query: " + newRelicLiteral(query)
		if timeout, ok, err := providers.ProviderOptionalInt(req.Input, "timeout"); err != nil {
			return nil, err
		} else if ok {
			args += fmt.Sprintf(", timeout: %d", timeout)
		}
		if async, ok := req.Input["asyncExecution"].(bool); ok && async {
			args += ", async: true"
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`query { actor { account(id: %d) { nrql(%s) { results metadata otherResult totalResult queryProgress { queryId completed } } } } }`, accountID, args))
		if err != nil {
			return nil, err
		}
		actor, _ := data["actor"].(map[string]any)
		account, _ := actor["account"].(map[string]any)
		nrql, _ := account["nrql"].(map[string]any)
		if nrql == nil {
			nrql = map[string]any{}
		}
		return newRelicCompact(map[string]any{
			"results": nrql["results"], "metadata": nrql["metadata"], "otherResult": nrql["otherResult"],
			"totalResult": nrql["totalResult"], "queryProgress": nrql["queryProgress"],
		}), nil
	case "new_relic.get_alert_policies":
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
			query.Set("filter[name]", name)
		}
		if pref, err := newRelicOptionalEnum(req.Input, "incidentPreference"); err != nil {
			return nil, err
		} else if pref != "" {
			query.Set("filter[incident_preference]", pref)
		}
		payload, err := e.rest(ctx, http.MethodGet, "/v2/alerts_policies.json", query, nil, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"policies": newRelicNormalizeList(payload, "policies", newRelicNormalizeAlertPolicy)}, nil
	case "new_relic.create_alert_policy":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		pref, err := newRelicOptionalEnum(req.Input, "incidentPreference")
		if err != nil {
			return nil, err
		}
		policy := newRelicCompact(map[string]any{"name": name, "incident_preference": pref})
		payload, err := e.rest(ctx, http.MethodPost, "/v2/alerts_policies.json", nil, map[string]any{"policy": policy}, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"policy": newRelicNormalizeFirst(payload, "policy", "policies", newRelicNormalizeAlertPolicy)}, nil
	case "new_relic.update_alert_policy":
		policyID, err := newRelicPathID(req.Input, "policyId")
		if err != nil {
			return nil, err
		}
		policyInput, ok := req.Input["policy"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "policy must be an object.")
		}
		pref, err := newRelicOptionalEnum(policyInput, "incidentPreference")
		if err != nil {
			return nil, err
		}
		body := newRelicCompact(map[string]any{"name": providers.ProviderOptionalString(policyInput, "name"), "incident_preference": pref})
		payload, err := e.rest(ctx, http.MethodPut, "/v2/alerts_policies/"+providers.JSEncode(policyID)+".json", nil, map[string]any{"policy": body}, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"policy": newRelicNormalizeFirst(payload, "policy", "policies", newRelicNormalizeAlertPolicy)}, nil
	case "new_relic.delete_alert_policy":
		policyID, err := newRelicPathID(req.Input, "policyId")
		if err != nil {
			return nil, err
		}
		_, err = e.rest(ctx, http.MethodDelete, "/v2/alerts_policies/"+providers.JSEncode(policyID)+".json", nil, nil, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deletedPolicyId": policyID}, nil
	case "new_relic.list_nrql_conditions":
		policyID, err := newRelicPositiveInt(req.Input, "policyId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		payload, err := e.rest(ctx, http.MethodGet, fmt.Sprintf("/v2/alerts_nrql_conditions/policies/%d.json", policyID), query, nil, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"nrqlConditions": newRelicNormalizeList(payload, "nrql_conditions", newRelicNormalizeNrqlCondition)}, nil
	case "new_relic.create_nrql_condition":
		policyID, err := newRelicPositiveInt(req.Input, "policyId")
		if err != nil {
			return nil, err
		}
		condition, ok := req.Input["nrqlCondition"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "nrqlCondition must be an object.")
		}
		payload, err := e.rest(ctx, http.MethodPost, fmt.Sprintf("/v2/alerts_nrql_conditions/policies/%d.json", policyID), nil,
			map[string]any{"nrql_condition": newRelicNrqlConditionBody(condition, true)}, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"nrqlCondition": newRelicNormalizeFirst(payload, "nrql_condition", "nrql_conditions", newRelicNormalizeNrqlCondition)}, nil
	case "new_relic.update_nrql_condition":
		conditionID, err := newRelicPathID(req.Input, "conditionId")
		if err != nil {
			return nil, err
		}
		condition, ok := req.Input["nrqlCondition"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "nrqlCondition must be an object.")
		}
		conditionBody := newRelicNrqlConditionBody(condition, false)
		if len(conditionBody) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "nrqlCondition must include at least one field.")
		}
		payload, err := e.rest(ctx, http.MethodPut, "/v2/alerts_nrql_conditions/"+providers.JSEncode(conditionID)+".json", nil,
			map[string]any{"nrql_condition": conditionBody}, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"nrqlCondition": newRelicNormalizeFirst(payload, "nrql_condition", "nrql_conditions", newRelicNormalizeNrqlCondition)}, nil
	case "new_relic.delete_nrql_condition":
		conditionID, err := newRelicPathID(req.Input, "conditionId")
		if err != nil {
			return nil, err
		}
		_, err = e.rest(ctx, http.MethodDelete, "/v2/alerts_nrql_conditions/"+providers.JSEncode(conditionID)+".json", nil, nil, "Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deletedConditionId": conditionID, "deleted": true}, nil
	case "new_relic.get_dashboard_entity":
		guid, err := providers.ProviderInputString(req.Input, "guid")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`query { actor { entity(guid: %s) { ... on DashboardEntity { %s } } } }`, newRelicLiteral(guid), newRelicDashboardSel))
		if err != nil {
			return nil, err
		}
		actor, _ := data["actor"].(map[string]any)
		dashboard, ok := actor["entity"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "dashboard not found for guid %s", guid)
		}
		return map[string]any{"dashboard": dashboard}, nil
	case "new_relic.create_dashboard", "new_relic.update_dashboard":
		isUpdate := req.ActionID == "new_relic.update_dashboard"
		var args []string
		if isUpdate {
			guid, err := providers.ProviderInputString(req.Input, "guid")
			if err != nil {
				return nil, err
			}
			args = append(args, "guid: "+newRelicLiteral(guid))
		} else {
			accountID, err := newRelicPositiveInt(req.Input, "accountId")
			if err != nil {
				return nil, err
			}
			args = append(args, fmt.Sprintf("accountId: %d", accountID))
		}
		dashboard, err := newRelicDashboardInput(req.Input, isUpdate)
		if err != nil {
			return nil, err
		}
		args = append(args, "dashboard: "+newRelicLiteral(dashboard))
		mutation := "dashboardCreate"
		if isUpdate {
			mutation = "dashboardUpdate"
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { %s(%s) { entityResult { %s } errors { type description } } }`, mutation, strings.Join(args, ", "), newRelicDashboardSel))
		if err != nil {
			return nil, err
		}
		result, _ := data[mutation].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		return map[string]any{"dashboard": result["entityResult"], "errors": result["errors"]}, nil
	case "new_relic.delete_dashboard":
		guid, err := providers.ProviderInputString(req.Input, "guid")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { dashboardDelete(guid: %s) { status errors { type description } } }`, newRelicLiteral(guid)))
		if err != nil {
			return nil, err
		}
		result, _ := data["dashboardDelete"].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		status, _ := result["status"].(string)
		if status == "" {
			status = "UNKNOWN"
		}
		return map[string]any{"status": status, "errors": result["errors"]}, nil
	case "new_relic.create_dashboard_snapshot_url":
		guid, err := providers.ProviderInputString(req.Input, "guid")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { dashboardCreateSnapshotURL(guid: %s) }`, newRelicLiteral(guid)))
		if err != nil {
			return nil, err
		}
		snapshotURL, _ := data["dashboardCreateSnapshotURL"].(string)
		if snapshotURL == "" {
			snapshotURL, _ = data["dashboardCreateSnapshotUrl"].(string)
		}
		if snapshotURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "new_relic did not return a dashboard snapshot URL.")
		}
		return map[string]any{"url": snapshotURL}, nil
	case "new_relic.list_monitors":
		query, err := newRelicEntitySearch(req.Input, "domain = 'SYNTH' AND type = 'MONITOR'", "cursor")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`query { actor { entitySearch(%s) { results { nextCursor entities { ... on SyntheticMonitorEntityOutline { guid name accountId monitorId monitorType tags { key values } } } } } } }`, query))
		if err != nil {
			return nil, err
		}
		return newRelicSearchResult(data, "monitors", newRelicFilterQuery(req.Input, "domain = 'SYNTH' AND type = 'MONITOR'")), nil
	case "new_relic.get_synth_monitor":
		guid := providers.ProviderOptionalString(req.Input, "guid")
		var gql string
		if guid != "" {
			gql = fmt.Sprintf(`query { actor { entity(guid: %s) { ... on SyntheticMonitorEntityOutline { guid name accountId monitorId monitorType tags { key values } } } } }`, newRelicLiteral(guid))
		} else {
			monitorID, err := providers.ProviderInputString(req.Input, "monitorId")
			if err != nil {
				return nil, err
			}
			escaped := strings.ReplaceAll(strings.ReplaceAll(monitorID, `\`, `\\`), `'`, `\'`)
			gql = fmt.Sprintf(`query { actor { entitySearch(query: %s) { results { entities { ... on SyntheticMonitorEntityOutline { guid name accountId monitorId monitorType tags { key values } } } } } } }`, newRelicLiteral("(domainId = '"+escaped+"')"))
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, gql)
		if err != nil {
			return nil, err
		}
		actor, _ := data["actor"].(map[string]any)
		monitor := actor["entity"]
		if monitor == nil {
			search, _ := actor["entitySearch"].(map[string]any)
			results, _ := search["results"].(map[string]any)
			entities, _ := results["entities"].([]any)
			if len(entities) > 0 {
				monitor = entities[0]
			}
		}
		return map[string]any{"monitor": monitor}, nil
	case "new_relic.create_synthetics_simple_monitor":
		accountID, err := newRelicPositiveInt(req.Input, "accountId")
		if err != nil {
			return nil, err
		}
		monitor, err := newRelicSimpleMonitorInput(req.Input, false)
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { syntheticsCreateSimpleMonitor(accountId: %d, monitor: %s) { errors { description type } } }`, accountID, newRelicLiteral(monitor)))
		if err != nil {
			return nil, err
		}
		result, _ := data["syntheticsCreateSimpleMonitor"].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		return map[string]any{"errors": result["errors"], "monitor": nil}, nil
	case "new_relic.update_synthetics_simple_monitor":
		guid, err := providers.ProviderInputString(req.Input, "guid")
		if err != nil {
			return nil, err
		}
		monitorInput, ok := req.Input["monitor"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "monitor must be an object.")
		}
		monitor, err := newRelicSimpleMonitorInput(monitorInput, true)
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { syntheticsUpdateSimpleMonitor(guid: %s, monitor: %s) { errors { description type } } }`, newRelicLiteral(guid), newRelicLiteral(monitor)))
		if err != nil {
			return nil, err
		}
		result, _ := data["syntheticsUpdateSimpleMonitor"].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		return map[string]any{"errors": result["errors"]}, nil
	case "new_relic.delete_synthetics_monitor":
		guid, err := providers.ProviderInputString(req.Input, "guid")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { syntheticsDeleteMonitor(guid: %s) { deletedGuid } }`, newRelicLiteral(guid)))
		if err != nil {
			return nil, err
		}
		result, _ := data["syntheticsDeleteMonitor"].(map[string]any)
		deleted, _ := result["deletedGuid"].(string)
		if deleted == "" {
			deleted = guid
		}
		return map[string]any{"deletedGuid": deleted}, nil
	case "new_relic.list_secure_credentials":
		args, err := newRelicEntitySearch(req.Input, "domain = 'SYNTH' AND type = 'SECURE_CRED'", "cursor")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`query { actor { entitySearch(%s) { results { nextCursor entities { ... on SecureCredentialEntityOutline { accountId guid name updatedAt tags { key values } } } } } } }`, args))
		if err != nil {
			return nil, err
		}
		return newRelicSearchResult(data, "credentials", newRelicFilterQuery(req.Input, "domain = 'SYNTH' AND type = 'SECURE_CRED'")), nil
	case "new_relic.get_secure_credential":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		escaped := strings.ReplaceAll(strings.ReplaceAll(key, `\`, `\\`), `'`, `\'`)
		query := "(domain = 'SYNTH' AND type = 'SECURE_CRED') AND (name = '" + escaped + "')"
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`query { actor { entitySearch(query: %s) { results { entities { ... on SecureCredentialEntityOutline { accountId guid name updatedAt tags { key values } } } } } } }`, newRelicLiteral(query)))
		if err != nil {
			return nil, err
		}
		actor, _ := data["actor"].(map[string]any)
		search, _ := actor["entitySearch"].(map[string]any)
		results, _ := search["results"].(map[string]any)
		entities, _ := results["entities"].([]any)
		var credential any
		if len(entities) > 0 {
			credential = entities[0]
		}
		return map[string]any{"credential": credential}, nil
	case "new_relic.create_secure_credential", "new_relic.update_secure_credential":
		accountID, err := newRelicPositiveInt(req.Input, "accountId")
		if err != nil {
			return nil, err
		}
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		value, err := providers.ProviderInputString(req.Input, "value")
		if err != nil {
			return nil, err
		}
		args := []string{fmt.Sprintf("accountId: %d", accountID)}
		if description := providers.ProviderOptionalString(req.Input, "description"); description != "" {
			args = append(args, "description: "+newRelicLiteral(description))
		}
		args = append(args, "key: "+newRelicLiteral(key), "value: "+newRelicLiteral(value))
		mutation := "syntheticsCreateSecureCredential"
		if req.ActionID == "new_relic.update_secure_credential" {
			mutation = "syntheticsUpdateSecureCredential"
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { %s(%s) { createdAt lastUpdate errors { description type } } }`, mutation, strings.Join(args, ", ")))
		if err != nil {
			return nil, err
		}
		result, _ := data[mutation].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		out := map[string]any{"key": key, "errors": result["errors"]}
		if req.ActionID == "new_relic.update_secure_credential" {
			out["createdAt"] = result["createdAt"]
			out["lastUpdated"] = result["lastUpdate"]
		}

		return out, nil
	case "new_relic.delete_secure_credential":
		accountID, err := newRelicPositiveInt(req.Input, "accountId")
		if err != nil {
			return nil, err
		}
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { syntheticsDeleteSecureCredential(accountId: %d, key: %s) { errors { description type } } }`, accountID, newRelicLiteral(key)))
		if err != nil {
			return nil, err
		}
		result, _ := data["syntheticsDeleteSecureCredential"].(map[string]any)
		var errorsList []any
		if result != nil {
			errorsList, _ = result["errors"].([]any)
		}
		return map[string]any{"key": key, "deleted": len(errorsList) == 0, "errors": result["errors"]}, nil
	case "new_relic.create_deployment_marker":
		version, err := providers.ProviderInputString(req.Input, "version")
		if err != nil {
			return nil, err
		}
		entityGUID, err := providers.ProviderInputString(req.Input, "entityGuid")
		if err != nil {
			return nil, err
		}
		deployment := newRelicCompact(map[string]any{
			"version": version, "entityGuid": entityGUID,
			"user": req.Input["user"], "commit": req.Input["commit"], "groupId": req.Input["groupId"],
			"deepLink": req.Input["deepLink"], "changelog": req.Input["changelog"], "description": req.Input["description"],
			"timestamp": req.Input["timestamp"],
		})
		if deploymentType := providers.ProviderOptionalString(req.Input, "deploymentType"); deploymentType != "" {
			if !newRelicEnumPattern.MatchString(deploymentType) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "deploymentType must use GraphQL enum naming like UPPER_SNAKE_CASE.")
			}
			deployment["deploymentType"] = newRelicEnum(deploymentType)
		}
		data, err := e.graphql(ctx, auth.HeaderValue, secret, fmt.Sprintf(`mutation { changeTrackingCreateDeployment(deployment: %s) { changelog commit deepLink deploymentId deploymentType description entityGuid groupId timestamp user version } }`, newRelicLiteral(deployment)))
		if err != nil {
			return nil, err
		}
		return map[string]any{"deployment": data["changeTrackingCreateDeployment"]}, nil
	case "new_relic.list_deployments":
		applicationID, err := newRelicPositiveInt(req.Input, "applicationId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		payload, err := e.rest(ctx, http.MethodGet, fmt.Sprintf("/v2/applications/%d/deployments.json", applicationID), query, nil, "X-Api-Key", secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deployments": payload["deployments"], "links": payload["links"]}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

var newRelicActionNames = map[string]bool{
	"new_relic.get_current_user":                 true,
	"new_relic.search_entities":                  true,
	"new_relic.execute_nrql_query":               true,
	"new_relic.get_alert_policies":               true,
	"new_relic.create_alert_policy":              true,
	"new_relic.update_alert_policy":              true,
	"new_relic.delete_alert_policy":              true,
	"new_relic.list_nrql_conditions":             true,
	"new_relic.create_nrql_condition":            true,
	"new_relic.update_nrql_condition":            true,
	"new_relic.delete_nrql_condition":            true,
	"new_relic.get_dashboard_entity":             true,
	"new_relic.create_dashboard":                 true,
	"new_relic.update_dashboard":                 true,
	"new_relic.delete_dashboard":                 true,
	"new_relic.create_dashboard_snapshot_url":    true,
	"new_relic.list_monitors":                    true,
	"new_relic.get_synth_monitor":                true,
	"new_relic.create_synthetics_simple_monitor": true,
	"new_relic.update_synthetics_simple_monitor": true,
	"new_relic.delete_synthetics_monitor":        true,
	"new_relic.list_secure_credentials":          true,
	"new_relic.get_secure_credential":            true,
	"new_relic.create_secure_credential":         true,
	"new_relic.update_secure_credential":         true,
	"new_relic.delete_secure_credential":         true,
	"new_relic.create_deployment_marker":         true,
	"new_relic.list_deployments":                 true,
}

func (e *newRelicExecutor) graphql(ctx context.Context, apiKey, secret, query string) (map[string]any, error) {
	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.graphQL,
		Body:    map[string]any{"query": query},
		Headers: map[string]string{"Api-Key": apiKey, "content-type": "application/json", "accept": "application/json"},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		msg := providers.ProviderErrorDetail(raw, status)
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			status = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, msg), secret)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The provider returned invalid JSON.")
	}
	if errs, ok := envelope["errors"].([]any); ok && len(errs) > 0 {
		message := "new_relic graphql request failed"
		if first, ok := errs[0].(map[string]any); ok {
			if text, ok := first["message"].(string); ok && text != "" {
				message = text
			}
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "new_relic graphql response did not include data.")
	}

	return data, nil
}

func (e *newRelicExecutor) rest(ctx context.Context, method, path string, query url.Values, body any, header, secret string) (map[string]any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{header: secret, "accept": "application/json"},
	}
	value, err := providers.ProviderRequestJSON(ctx, e.client, call, secret)
	if err != nil {
		return nil, err
	}
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{}, nil
	}

	return object, nil
}

func newRelicLiteral(value any) string {
	switch typed := value.(type) {
	case newRelicEnum:
		return string(typed)
	case nil:
		return "null"
	case string:
		raw, _ := json.Marshal(typed)
		return string(raw)
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, newRelicLiteral(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []string:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, newRelicLiteral(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			if typed[key] != nil {
				parts = append(parts, key+": "+newRelicLiteral(typed[key]))
			}
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	default:
		raw, _ := json.Marshal(typed)
		return string(raw)
	}
}

func newRelicCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		if value == nil {
			continue
		}
		reflected := reflect.ValueOf(value)
		switch reflected.Kind() {
		case reflect.String:
			if reflected.String() == "" {
				continue
			}
		case reflect.Map, reflect.Slice, reflect.Array:
			if reflected.Len() == 0 {
				continue
			}
		case reflect.Pointer:
			if reflected.IsNil() {
				continue
			}
		}
		out[key] = value
	}

	return out
}

func newRelicPositiveInt(input map[string]any, name string) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || id <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return id, nil
}

func newRelicPathID(input map[string]any, name string) (string, error) {
	switch value := input[name].(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return value, nil
		}
	case float64:
		if value > 0 {
			return strconv.FormatFloat(value, 'f', -1, 64), nil
		}
	case int:
		if value > 0 {
			return strconv.Itoa(value), nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
}

func newRelicOptionalEnum(input map[string]any, name string) (string, error) {
	value := providers.ProviderOptionalString(input, name)
	if value != "" && !newRelicEnumPattern.MatchString(value) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must use GraphQL enum naming like UPPER_SNAKE_CASE.", name)
	}

	return value, nil
}

func newRelicEntitySearch(input map[string]any, base, cursorKey string) (string, error) {
	query := newRelicFilterQuery(input, base)
	args := "query: " + newRelicLiteral(query)
	cursor := providers.ProviderOptionalString(input, cursorKey)
	if cursor != "" {
		args += ", cursor: " + newRelicLiteral(cursor)
	}

	return args, nil
}

func newRelicFilterQuery(input map[string]any, base string) string {
	filter := providers.ProviderOptionalString(input, "query")
	if filter == "" {
		return base
	}
	return base + " AND (" + filter + ")"
}

func newRelicEntitySearchQueryBuilder(builder any) string {
	object, ok := builder.(map[string]any)
	if !ok {
		return ""
	}
	parts := []string{}
	for _, key := range []string{"name", "type", "domain", "accountId"} {
		if value := providers.ProviderOptionalString(object, key); value != "" {
			escaped := strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `'`, `\'`)
			parts = append(parts, fmt.Sprintf("%s = '%s'", key, escaped))
		}
	}

	return strings.Join(parts, " AND ")
}

func newRelicSearchResult(data map[string]any, entityKey, query string) map[string]any {
	actor, _ := data["actor"].(map[string]any)
	search, _ := actor["entitySearch"].(map[string]any)
	results, _ := search["results"].(map[string]any)
	if results == nil {
		results = map[string]any{}
	}
	entities, ok := results["entities"].([]any)
	if !ok {
		entities = []any{}
	}
	if query == "" {
		query, _ = search["query"].(string)
	}

	out := map[string]any{"query": query, "nextCursor": results["nextCursor"]}
	out[entityKey] = entities

	return out
}

func newRelicNormalizeList(payload map[string]any, key string, normalize func(map[string]any) map[string]any) []any {
	items, _ := payload[key].([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if ok {
			out = append(out, normalize(object))
		}
	}

	return out
}

func newRelicNormalizeFirst(payload map[string]any, single, plural string, normalize func(map[string]any) map[string]any) map[string]any {
	if object, ok := payload[single].(map[string]any); ok {
		return normalize(object)
	}
	if items, ok := payload[plural].([]any); ok && len(items) > 0 {
		if object, ok := items[0].(map[string]any); ok {
			return normalize(object)
		}
	}

	return map[string]any{}
}

func newRelicNormalizeAlertPolicy(policy map[string]any) map[string]any {
	return newRelicCompact(map[string]any{
		"id": policy["id"], "name": providers.ProviderOptionalString(policy, "name"),
		"incidentPreference": newRelicPickString(policy, "incidentPreference", "incident_preference"),
		"createdAt":          newRelicPickAny(policy, "createdAt", "created_at"),
		"updatedAt":          newRelicPickAny(policy, "updatedAt", "updated_at"),
	})
}

func newRelicNormalizeNrqlCondition(condition map[string]any) map[string]any {
	nrql, _ := condition["nrql"].(map[string]any)
	var terms []any
	if items, ok := condition["terms"].([]any); ok {
		terms = make([]any, 0, len(items))
		for _, item := range items {
			if term, ok := item.(map[string]any); ok {
				terms = append(terms, newRelicCompact(map[string]any{
					"duration":     newRelicPickAny(term, "duration"),
					"operator":     providers.ProviderOptionalString(term, "operator"),
					"priority":     providers.ProviderOptionalString(term, "priority"),
					"threshold":    newRelicPickAny(term, "threshold"),
					"timeFunction": newRelicPickAny(term, "timeFunction", "time_function"),
				}))
			}
		}
	}
	var normalizedNRQL any
	if nrql != nil {
		normalizedNRQL = newRelicCompact(map[string]any{
			"query":      providers.ProviderOptionalString(nrql, "query"),
			"sinceValue": newRelicPickAny(nrql, "sinceValue", "since_value"),
		})
	}
	return newRelicCompact(map[string]any{
		"id": condition["id"], "name": providers.ProviderOptionalString(condition, "name"),
		"enabled": condition["enabled"], "type": providers.ProviderOptionalString(condition, "type"),
		"nrql": normalizedNRQL, "terms": terms,
		"runbookUrl":    newRelicPickString(condition, "runbookUrl", "runbook_url"),
		"valueFunction": newRelicPickString(condition, "valueFunction", "value_function"),
		"signal":        condition["signal"], "expiration": condition["expiration"],
	})
}

func newRelicNrqlConditionBody(source map[string]any, creating bool) map[string]any {
	nrql, _ := source["nrql"].(map[string]any)
	var normalizedNRQL any
	if nrql != nil {
		normalizedNRQL = newRelicCompact(map[string]any{
			"query":       providers.ProviderOptionalString(nrql, "query"),
			"since_value": newRelicPickAny(nrql, "since_value", "sinceValue"),
		})
	}
	var terms []any
	if items, ok := source["terms"].([]any); ok {
		terms = make([]any, 0, len(items))
		for _, item := range items {
			if term, ok := item.(map[string]any); ok {
				terms = append(terms, newRelicCompact(map[string]any{
					"duration":      newRelicPickAny(term, "duration"),
					"operator":      providers.ProviderOptionalString(term, "operator"),
					"priority":      providers.ProviderOptionalString(term, "priority"),
					"threshold":     newRelicPickAny(term, "threshold"),
					"time_function": newRelicPickAny(term, "time_function", "timeFunction"),
				}))
			}
		}
	}
	body := newRelicCompact(map[string]any{
		"type":           providers.ProviderOptionalString(source, "type"),
		"name":           providers.ProviderOptionalString(source, "name"),
		"enabled":        source["enabled"],
		"runbook_url":    newRelicPickString(source, "runbook_url", "runbookUrl"),
		"value_function": newRelicPickString(source, "value_function", "valueFunction"),
		"nrql":           normalizedNRQL, "terms": terms,
		"signal": source["signal"], "expiration": source["expiration"],
	})
	if !creating && len(body) == 0 {
		return nil
	}

	return body
}

func newRelicDashboardInput(source map[string]any, includeIDs bool) (map[string]any, error) {
	name, err := providers.ProviderInputString(source, "name")
	if err != nil {
		return nil, err
	}
	permissions, err := newRelicOptionalEnum(source, "permissions")
	if err != nil || permissions == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "permissions must use GraphQL enum naming like UPPER_SNAKE_CASE.")
	}
	rawPages, _ := source["pages"].([]any)
	pages := make([]any, 0, len(rawPages))
	for _, item := range rawPages {
		page, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pages must contain objects.")
		}
		pageName, err := providers.ProviderInputString(page, "name")
		if err != nil {
			return nil, err
		}
		rawWidgets, _ := page["widgets"].([]any)
		widgets := make([]any, 0, len(rawWidgets))
		for _, widgetItem := range rawWidgets {
			widget, ok := widgetItem.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "widgets must contain objects.")
			}
			title, err := providers.ProviderInputString(widget, "title")
			if err != nil {
				return nil, err
			}
			visualization, err := providers.ProviderInputString(widget, "visualization")
			if err != nil {
				return nil, err
			}
			rawConfig, _ := widget["rawConfiguration"].(map[string]any)
			if rawConfig == nil {
				rawConfig, _ = widget["raw_configuration"].(map[string]any)
			}
			if rawConfig == nil {
				rawConfig = map[string]any{}
			}
			w := newRelicCompact(map[string]any{
				"title": title, "visualization": visualization,
				"layout": widget["layout"], "rawConfiguration": rawConfig,
			})
			if includeIDs {
				w["id"] = widget["id"]
			}
			if guids := newRelicStringArray(widget, "linkedEntityGuids", "linked_entity_guids"); len(guids) > 0 {
				w["linkedEntityGuids"] = guids
			}
			widgets = append(widgets, w)
		}
		p := newRelicCompact(map[string]any{
			"name": pageName, "description": providers.ProviderOptionalString(page, "description"), "widgets": widgets,
		})
		if includeIDs {
			p["guid"] = page["guid"]
		}
		pages = append(pages, p)
	}

	return newRelicCompact(map[string]any{
		"name": name, "description": providers.ProviderOptionalString(source, "description"),
		"permissions": newRelicEnum(permissions), "pages": pages,
	}), nil
}

func newRelicSimpleMonitorInput(source map[string]any, updating bool) (map[string]any, error) {
	fields := map[string]any{
		"advancedOptions": newRelicAdvancedMonitorOptions(newRelicPickAny(source, "advancedOptions", "advanced_options")),
		"apdexTarget":     source["apdexTarget"],
	}
	if updating {
		fields["name"] = providers.ProviderOptionalString(source, "name")
		fields["uri"] = providers.ProviderOptionalString(source, "uri")
	} else {
		name, err := providers.ProviderInputString(source, "name")
		if err != nil {
			return nil, err
		}
		uri, err := providers.ProviderInputString(source, "uri")
		if err != nil {
			return nil, err
		}
		fields["name"], fields["uri"] = name, uri
	}
	for _, key := range []string{"period", "status"} {
		value := providers.ProviderOptionalString(source, key)
		if value == "" && !updating {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		if value != "" {
			if !newRelicEnumPattern.MatchString(value) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must use GraphQL enum naming like UPPER_SNAKE_CASE.", key)
			}
			fields[key] = newRelicEnum(value)
		}
	}
	if locations, ok := source["locations"].(map[string]any); ok && len(locations) > 0 {
		fields["locations"] = locations
	} else if !updating {
		return nil, contract.Errorf(contract.ErrInvalidInput, "locations must be an object.")
	}

	return newRelicCompact(fields), nil
}

func newRelicAdvancedMonitorOptions(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	headers := newRelicPickAny(object, "customHeaders", "custom_headers")
	var customHeaders []any
	switch typed := headers.(type) {
	case []any:
		customHeaders = typed
	case map[string]any:
		customHeaders = []any{typed}
	}
	return newRelicCompact(map[string]any{
		"customHeaders":           customHeaders,
		"redirectIsFailure":       newRelicPickAny(object, "redirectIsFailure", "redirect_is_failure"),
		"responseValidationText":  newRelicPickString(object, "responseValidationText", "response_validation_text"),
		"shouldBypassHeadRequest": newRelicPickAny(object, "shouldBypassHeadRequest", "should_bypass_head_request"),
		"useTlsValidation":        newRelicPickAny(object, "useTlsValidation", "use_tls_validation"),
	})
}

func newRelicPickString(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}

func newRelicPickAny(object map[string]any, keys ...string) any {
	for _, key := range keys {
		if value := object[key]; value != nil {
			return value
		}
	}

	return nil
}

func newRelicStringArray(object map[string]any, keys ...string) []string {
	for _, key := range keys {
		if items, ok := object[key].([]any); ok {
			out := make([]string, 0, len(items))
			for _, item := range items {
				if text, ok := item.(string); ok && text != "" {
					out = append(out, text)
				}
			}
			return out
		}
	}

	return nil
}
