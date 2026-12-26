package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const perdooGraphqlURL = "https://eu.perdoo.com/graphql/"

type perdooExecutor struct {
	client *http.Client
	url    string
}

func NewPerdooExecutor() *perdooExecutor {
	return &perdooExecutor{client: http.DefaultClient, url: perdooGraphqlURL}
}

const perdooListGoalsQuery = `query ListPerdooGoals($first: Int, $after: String, $type: PerdooApiGoalTypeChoices, $status: CommitStatus, $stage: ObjectiveStage, $archived: Boolean, $includeArchived: Boolean, $orderBy: String) {
  goals(first: $first, after: $after, type: $type, status: $status, stage: $stage, archived: $archived, includeArchived: $includeArchived, orderBy: $orderBy) {
    edges { cursor node { id type name description private currentValue status stage progress archived metricUnit startDate endDate createdDate lastEditedDate company { id name } parent { id name type } lead { id email firstName lastName } timeframe { id name startDate endDate } } }
    pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
    totalCount
    edgeCount
  }
}`

const perdooGetGoalQuery = `query GetPerdooGoal($id: UUID!) {
  goal(id: $id) { id type name description private currentValue status stage progress archived metricUnit startDate endDate createdDate lastEditedDate company { id name } parent { id name type } lead { id email firstName lastName } timeframe { id name startDate endDate } }
}`

const perdooUpsertCommitMutation = `mutation UpsertPerdooCommit($input: UpsertCommitMutationInput!) {
  upsertCommit(input: $input) {
    commit { id description commitType createdDate commitDate value delta valueBefore status statusBefore keyResult { id name currentValue } kpi { id name currentValue } goal { id name type currentValue } user { id email firstName lastName } }
    errors { field messages }
  }
}`

func (e *perdooExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Perdoo", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var request map[string]any
	switch req.ActionID {
	case "perdoo.execute_graphql":
		query, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		request = map[string]any{"query": query}
		if vars, ok, err := providers.ProviderOptionalObject(input, "variables"); err != nil {
			return nil, err
		} else if ok {
			request["variables"] = vars
		}
		if name := providers.ProviderOptionalString(input, "operationName"); name != "" {
			request["operationName"] = name
		}
	case "perdoo.get_goal":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		request = map[string]any{"operationName": "GetPerdooGoal", "query": perdooGetGoalQuery, "variables": map[string]any{"id": id}}
	case "perdoo.list_goals":
		vars := map[string]any{}
		for source, target := range map[string]string{
			"after": "after", "type": "type", "status": "status", "stage": "stage",
			"archived": "archived", "includeArchived": "includeArchived", "orderBy": "orderBy",
		} {
			if value := input[source]; value != nil {
				vars[target] = value
			}
		}
		if first, ok, err := providers.ProviderOptionalInt(input, "first"); err != nil {
			return nil, err
		} else if ok {
			if first < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "first must be a positive integer.")
			}
			vars["first"] = first
		}
		request = map[string]any{"operationName": "ListPerdooGoals", "query": perdooListGoalsQuery, "variables": vars}
	case "perdoo.upsert_commit":
		targets := 0
		for _, key := range []string{"goalId", "keyResultId", "kpiId"} {
			if providers.ProviderOptionalString(input, key) != "" {
				targets++
			}
		}
		if targets != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of goalId, keyResultId, or kpiId is required.")
		}
		commit := map[string]any{}
		for source, target := range map[string]string{
			"goalId": "goal", "keyResultId": "keyResult", "kpiId": "kpi", "commitId": "id",
			"commitDate": "commitDate", "commitType": "commitType", "value": "value",
			"status": "status", "description": "description", "userId": "user",
		} {
			if value := input[source]; value != nil {
				commit[target] = value
			}
		}
		request = map[string]any{
			"operationName": "UpsertPerdooCommit",
			"query":         perdooUpsertCommitMutation,
			"variables":     map[string]any{"input": commit},
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.url,
		Body:    request,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(perdooErrorMessage(payload, status), secret)
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		}
		if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden ||
			status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Perdoo response must be an object.")
	}
	if errors := perdooGraphqlErrors(record["errors"]); errors != "" {
		message := providers.ProviderRedactKey(errors, secret)
		if strings.Contains(strings.ToLower(message), "unauthorized") {
			return nil, providers.ProviderStatusError(http.StatusUnauthorized, message)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	data, _ := record["data"].(map[string]any)
	if req.ActionID == "perdoo.execute_graphql" {
		result := map[string]any{"data": providers.ProviderNullableObject(record["data"])}
		if extensions, ok := record["extensions"].(map[string]any); ok {
			result["extensions"] = extensions
		}
		return result, nil
	}
	if data == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Perdoo response did not include data.")
	}
	switch req.ActionID {
	case "perdoo.get_goal":
		return map[string]any{"goal": data["goal"]}, nil
	case "perdoo.list_goals":
		goals, _ := data["goals"].(map[string]any)
		edges, _ := goals["edges"].([]any)
		normalized := make([]any, 0, len(edges))
		for _, edge := range edges {
			item, ok := edge.(map[string]any)
			if !ok {
				continue
			}
			node, _ := item["node"].(map[string]any)
			if cursor, ok := item["cursor"].(string); ok && cursor != "" && node != nil {
				copied := make(map[string]any, len(node)+1)
				for key, value := range node {
					copied[key] = value
				}
				copied["cursor"] = cursor
				normalized = append(normalized, copied)
			} else if node != nil {
				normalized = append(normalized, node)
			}
		}
		return map[string]any{
			"goals":      normalized,
			"pageInfo":   providers.ProviderNullableObject(goals["pageInfo"]),
			"totalCount": goals["totalCount"],
			"edgeCount":  goals["edgeCount"],
		}, nil
	default:
		payload, _ := data["upsertCommit"].(map[string]any)
		return map[string]any{
			"commit": payload["commit"],
			"errors": providers.ProviderNullableArray(payload["errors"]),
		}, nil
	}
}

func perdooGraphqlErrors(value any) string {
	list, ok := value.([]any)
	if !ok {
		return ""
	}
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	return ""
}

func perdooErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	if message := perdooGraphqlErrors(record["errors"]); message != "" {
		return message
	}
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "perdoo request failed with HTTP " + strconv.Itoa(status) + "."
}
