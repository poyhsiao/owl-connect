package knowledge

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	enigmaGraphQLBaseURL = "https://api.enigma.com/graphql"
	enigmaKYBBaseURL     = "https://api.enigma.com/v2/kyb/"
)

const enigmaGetAccountQuery = `query GetAccount { account { customerId pricingPlan customerEmail autoRenewEnabled billingAccountId creditsAvailable autoRechargeLimitUsd autoRechargeCurrentState autoRechargeDesiredState autoRechargeThresholdAmount autoRechargeRechargeToAmount autoRechargeReenableAfterTimestamp } }`

const enigmaSearchQuery = `query Search($searchInput: SearchInput!) { search(searchInput: $searchInput) { __typename id enigmaId names(first: 5) { edges { node { name } } } websites(first: 5) { edges { node { website } } } } }`

const enigmaAggregateQuery = `query Aggregate($searchInput: SearchInput!, $countField: String!, $countConditions: Conditions) { aggregate(searchInput: $searchInput) { count(field: $countField, conditions: $countConditions) } }`

const enigmaSearchListsQuery = `query SearchLists($input: SearchListsInput) { lists(input: $input) { pageInfo { hasNextPage hasPreviousPage startCursor endCursor } edges { cursor node { id listType name description searchInput createdTimestamp updatedTimestamp fileFormat inputFileUri } } } }`

const enigmaCreateListMutation = `mutation CreateList($input: CreateListInput!) { createList(input: $input) { list { id listType name description searchInput createdTimestamp updatedTimestamp fileFormat inputFileUri } search { __typename id enigmaId } } }`

const enigmaDeleteListMutation = `mutation DeleteList($input: DeleteListInput!) { deleteList(input: $input) { id } }`

const enigmaBackgroundTaskQuery = `query BackgroundTask($id: String!) { backgroundTask(id: $id) { id backgroundTaskType status createdTimestamp updatedTimestamp lastError args result } }`

const enigmaListMaterializationQuery = `query ListMaterialization($input: GetListMaterializationInput!) { listMaterialization(input: $input) { id listId createdTimestamp status updatedTimestamp searchInput inputFileUri listType resourceUri progressPercentComplete progressMessage } }`

const enigmaSchemaExtendedQuery = `query SchemaExtended { _schemaExtended { types { name label description pricingTier fields { name label description pricingTier } } projections { entity name label description fields path filter aggregation } dataAssetMetadata { namespace name value description } } }`

const enigmaCreateSuggestionMutation = `mutation CreateSuggestion($suggestion: SuggestionInput!) { createSuggestion(suggestion: $suggestion) { suggestion { id revision requestId payload createdTimestamp suggestedByEmail lastModifiedByEmail status } } }`

type enigmaExecutor struct {
	client     *http.Client
	graphqlURL string
	kybURL     string
}

func NewEnigmaExecutor() *enigmaExecutor {
	return &enigmaExecutor{
		client:     http.DefaultClient,
		graphqlURL: enigmaGraphQLBaseURL,
		kybURL:     enigmaKYBBaseURL,
	}
}

func (e *enigmaExecutor) graphql(ctx context.Context, apiKey, query string, variables map[string]any) (map[string]any, int, http.Header, error) {
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodPost,
		URL:            e.graphqlURL,
		Body:           map[string]any{"query": query, "variables": variables},
		Headers:        map[string]string{"x-api-key": apiKey, "accept": "application/json"},
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, status, responseHeader, providers.ProviderRedactError(err, apiKey)
	}
	payload, jsonErr := providers.ProviderJSONObject(raw, "Enigma")
	if status < 200 || status >= 300 || jsonErr != nil || len(enigmaGraphQLErrors(payload)) > 0 {
		return nil, status, responseHeader, enigmaError(raw, payload, status, apiKey)
	}
	if payload["data"] == nil {
		payload["data"] = map[string]any{}
	}
	if payload["extensions"] == nil {
		payload["extensions"] = map[string]any{}
	}

	return payload, status, responseHeader, nil
}

func enigmaGraphQLErrors(payload map[string]any) []any {
	errors, _ := payload["errors"].([]any)

	return errors
}

func enigmaError(raw []byte, payload map[string]any, status int, apiKey string) error {
	message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
	if message == "" {
		if errors := enigmaGraphQLErrors(payload); len(errors) > 0 {
			messages := make([]string, 0, len(errors))
			for _, item := range errors {
				if record, ok := item.(map[string]any); ok {
					if text, ok := record["message"].(string); ok && text != "" {
						messages = append(messages, text)
					}
					if extensions, ok := record["extensions"].(map[string]any); ok {
						if code, ok := extensions["status"].(float64); ok {
							status = int(code)
						} else if code, ok := extensions["httpStatus"].(float64); ok {
							status = int(code)
						}
					}
				}
			}
			message = strings.Join(messages, "; ")
		}
	}
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "Enigma request failed."
	}
	if status == 200 || status == 202 {
		status = 400
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderRedactError(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}, apiKey)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}, apiKey)
	}

	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
}

func enigmaRequiredString(input map[string]any, keys ...string) (string, error) {
	for _, key := range keys {
		if value, ok := input[key].(string); ok && strings.TrimSpace(value) != "" {
			return value, nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "one of %s is required.", strings.Join(keys, ", "))
}

func enigmaOptionalString(input map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := input[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

func enigmaEntityType(input map[string]any) (string, error) {
	value := enigmaOptionalString(input, "entityType", "entity_type")
	switch value {
	case "BRAND", "OPERATING_LOCATION", "LEGAL_ENTITY":
		return value, nil
	case "":
		return "", nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "entityType must be BRAND, OPERATING_LOCATION, or LEGAL_ENTITY.")
	}
}

func enigmaBuildSearchInput(input map[string]any, allowOutput bool) (map[string]any, error) {
	result := map[string]any{}
	for _, key := range []string{"prompt", "id", "name", "website", "phoneNumber", "engine", "enrichmentIdsS3Path"} {
		if value := enigmaOptionalString(input, key); value != "" {
			result[key] = value
		}
	}
	for _, key := range []string{"address", "person", "tin", "conditions"} {
		if value, ok, err := providers.ProviderObject(input, key); err != nil {
			return nil, err
		} else if ok {
			result[key] = value
		}
	}
	if value, ok := input["addresses"]; ok {
		result["addresses"] = value
	}
	if value, ok, err := providers.ProviderOptionalNumber(input, "matchThreshold"); err != nil {
		return nil, err
	} else if ok {
		result["matchThreshold"] = value
	}
	if entityType, err := enigmaEntityType(input); err != nil {
		return nil, err
	} else if entityType != "" {
		result["entityType"] = entityType
	}
	if allowOutput {
		if value, ok, err := providers.ProviderObject(input, "output"); err != nil {
			return nil, err
		} else if ok {
			result["output"] = value
		}
	}
	hasLookup := false
	for _, key := range []string{"prompt", "id", "name", "website", "phoneNumber"} {
		if _, ok := result[key]; ok {
			hasLookup = true
		}
	}
	if !hasLookup {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of prompt, id, name, website, or phoneNumber.")
	}
	if result["id"] != nil && result["entityType"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "entityType is required when id is provided.")
	}

	return result, nil
}

func enigmaCountField(input map[string]any) (string, error) {
	field, err := enigmaRequiredString(input, "countField", "count_field")
	if err != nil {
		return "", err
	}
	entityType, err := enigmaEntityType(input)
	if err != nil {
		return "", err
	}
	if entityType == "" {
		entityType = "OPERATING_LOCATION"
	}
	switch field {
	case "brand":
		if entityType == "BRAND" {
			return "id", nil
		}
		return "brands.id", nil
	case "operatingLocation":
		if entityType == "OPERATING_LOCATION" {
			return "id", nil
		}
		return "operatingLocations.id", nil
	case "legalEntity":
		if entityType == "LEGAL_ENTITY" {
			return "id", nil
		}
		return "legalEntities.id", nil
	default:
		return field, nil
	}
}

func enigmaConnectionNodes(value any) []any {
	record, ok := value.(map[string]any)
	if !ok {
		return []any{}
	}
	edges, ok := record["edges"].([]any)
	if !ok {
		return []any{}
	}
	nodes := make([]any, 0, len(edges))
	for _, edge := range edges {
		if item, ok := edge.(map[string]any); ok {
			if node, ok := item["node"]; ok {
				nodes = append(nodes, node)
			}
		}
	}

	return nodes
}

func enigmaKybBody(input map[string]any) (map[string]any, error) {
	for _, pair := range [][2]string{{"name", "names"}, {"address", "addresses"}, {"website", "websites"}} {
		if input[pair[0]] != nil && input[pair[1]] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide either %s or %s, not both.", pair[0], pair[1])
		}
	}
	body := map[string]any{}
	for name, field := range map[string]string{
		"package": "package", "attrs": "attrs", "name": "name", "names": "names",
		"tin": "tin", "tins": "tins", "address": "address", "addresses": "addresses",
		"person": "person", "personsToScreen": "persons_to_screen",
		"website": "website", "websites": "websites",
	} {
		if value, ok := input[name]; ok && value != nil {
			body[field] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "topN"); err != nil {
		return nil, err
	} else if ok {
		body["top_n"] = value
	}
	if value, ok, err := providers.ProviderOptionalNumber(input, "matchConfidence"); err != nil {
		return nil, err
	} else if ok {
		body["match_confidence"] = value
	}

	return body, nil
}

func (e *enigmaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Enigma", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	input := req.Input

	switch req.ActionID {
	case "enigma.get_account":
		payload, _, _, err := e.graphql(ctx, apiKey, enigmaGetAccountQuery, map[string]any{})
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		account, _ := data["account"].(map[string]any)
		if account == nil {
			account = map[string]any{}
		}

		return account, nil
	case "enigma.search_graphql":
		searchInput, err := enigmaBuildSearchInput(input, true)
		if err != nil {
			return nil, err
		}
		payload, status, _, err := e.graphql(ctx, apiKey, enigmaSearchQuery, map[string]any{"searchInput": searchInput})
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		extensions, _ := payload["extensions"].(map[string]any)
		results, _ := data["search"].([]any)
		tasks, _ := extensions["backgroundTasks"].([]any)

		return map[string]any{"accepted": status == 202, "results": results, "backgroundTasks": tasks}, nil
	case "enigma.get_business":
		id, err := enigmaRequiredString(input, "id")
		if err != nil {
			return nil, err
		}
		entityType, err := enigmaEntityType(input)
		if err != nil || entityType == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "entityType must be BRAND, OPERATING_LOCATION, or LEGAL_ENTITY.")
		}
		payload, _, _, err := e.graphql(ctx, apiKey, enigmaSearchQuery, map[string]any{
			"searchInput": map[string]any{"id": id, "entityType": entityType, "conditions": map[string]any{"limit": 1}},
		})
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		results, _ := data["search"].([]any)
		var business any
		if len(results) > 0 {
			business = results[0]
		}

		return map[string]any{"business": business}, nil
	case "enigma.get_aggregate_counts":
		field, err := enigmaCountField(input)
		if err != nil {
			return nil, err
		}
		searchInput, err := enigmaBuildSearchInput(input, false)
		if err != nil {
			return nil, err
		}
		variables := map[string]any{"searchInput": searchInput, "countField": field}
		if conditions, ok, err := providers.ProviderObject(input, "countConditions"); err != nil {
			return nil, err
		} else if ok {
			variables["countConditions"] = conditions
		} else if conditions, ok, err := providers.ProviderObject(input, "count_conditions"); err != nil {
			return nil, err
		} else if ok {
			variables["countConditions"] = conditions
		}
		payload, _, _, err := e.graphql(ctx, apiKey, enigmaAggregateQuery, variables)
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		aggregate, _ := data["aggregate"].(map[string]any)
		var count any
		if aggregate != nil {
			count = aggregate["count"]
		}

		return map[string]any{"countField": field, "count": count}, nil
	case "enigma.search_lists":
		source := input
		if nested, ok, err := providers.ProviderObject(input, "input"); err != nil {
			return nil, err
		} else if ok {
			source = nested
		}
		variables := map[string]any{}
		for name, field := range map[string]string{"id": "id", "name": "name", "after": "after", "before": "before"} {
			if value := enigmaOptionalString(source, name); value != "" {
				variables[field] = value
			}
		}
		for _, name := range []string{"first", "last"} {
			if value, ok, err := providers.ProviderOptionalInt(source, name); err != nil {
				return nil, err
			} else if ok {
				variables[name] = value
			}
		}
		if conditions, ok, err := providers.ProviderObject(source, "conditions"); err != nil {
			return nil, err
		} else if ok {
			variables["conditions"] = conditions
		}
		payload, _, _, err := e.graphql(ctx, apiKey, enigmaSearchListsQuery, map[string]any{"input": variables})
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		lists, _ := data["lists"].(map[string]any)
		var pageInfo any
		if lists != nil {
			pageInfo = lists["pageInfo"]
		}

		return map[string]any{"lists": enigmaConnectionNodes(lists), "pageInfo": pageInfo}, nil
	case "enigma.create_list":
		variables := map[string]any{}
		for _, key := range []string{"name", "description", "fileFormat", "inputFileUri"} {
			if value := enigmaOptionalString(input, key); value != "" {
				variables[key] = value
			}
		}
		for _, key := range []string{"searchInput", "aliases", "columnMapping", "columnOrdering"} {
			if value, ok := input[key]; ok && value != nil {
				variables[key] = value
			}
		}
		if variables["searchInput"] == nil && variables["inputFileUri"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide either searchInput or inputFileUri when creating a list.")
		}
		payload, _, _, err := e.graphql(ctx, apiKey, enigmaCreateListMutation, map[string]any{"input": variables})
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		created, _ := data["createList"].(map[string]any)
		var list, preview any
		if created != nil {
			list = created["list"]
			if items, ok := created["search"].([]any); ok && len(items) > 0 {
				preview = items[0]
			}
		}

		return map[string]any{"list": list, "searchPreview": preview}, nil
	case "enigma.delete_list", "enigma.get_background_task", "enigma.get_list_materialization":
		id, err := enigmaRequiredString(input, "id")
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "enigma.delete_list":
			payload, _, _, err := e.graphql(ctx, apiKey, enigmaDeleteListMutation, map[string]any{"input": map[string]any{"id": id}})
			if err != nil {
				return nil, err
			}
			data, _ := payload["data"].(map[string]any)
			deleted, _ := data["deleteList"].(map[string]any)
			deletedID := ""
			if deleted != nil {
				deletedID, _ = deleted["id"].(string)
			}
			if deletedID == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "malformed Enigma delete_list response.")
			}

			return map[string]any{"id": deletedID}, nil
		case "enigma.get_background_task":
			payload, _, _, err := e.graphql(ctx, apiKey, enigmaBackgroundTaskQuery, map[string]any{"id": id})
			if err != nil {
				return nil, err
			}
			data, _ := payload["data"].(map[string]any)

			return map[string]any{"backgroundTask": data["backgroundTask"]}, nil
		default:
			payload, _, _, err := e.graphql(ctx, apiKey, enigmaListMaterializationQuery, map[string]any{"input": map[string]any{"id": id}})
			if err != nil {
				return nil, err
			}
			data, _ := payload["data"].(map[string]any)

			return map[string]any{"listMaterialization": data["listMaterialization"]}, nil
		}
	case "enigma.get_graphql_schema_extended":
		payload, _, _, err := e.graphql(ctx, apiKey, enigmaSchemaExtendedQuery, map[string]any{})
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		schema, _ := data["_schemaExtended"].(map[string]any)
		if schema == nil {
			schema = map[string]any{}
		}
		types, _ := schema["types"].([]any)
		projections, _ := schema["projections"].([]any)
		metadata, _ := schema["dataAssetMetadata"].([]any)

		return map[string]any{"types": types, "projections": projections, "dataAssetMetadata": metadata}, nil
	case "enigma.create_suggestion":
		payloadObject, ok, err := providers.ProviderObject(input, "payload")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "payload must be an object.")
		}
		suggestion := map[string]any{"payload": payloadObject}
		for _, key := range []string{"suggestedByEmail", "status", "suggestedValue", "ancestorIdentifier", "suggestedEntityIdentifier", "field"} {
			if value, exists := input[key]; exists && value != nil {
				suggestion[key] = value
			}
		}
		response, _, _, err := e.graphql(ctx, apiKey, enigmaCreateSuggestionMutation, map[string]any{"suggestion": suggestion})
		if err != nil {
			return nil, err
		}
		data, _ := response["data"].(map[string]any)
		created, _ := data["createSuggestion"].(map[string]any)
		var record any
		if created != nil {
			record = created["suggestion"]
		}

		return map[string]any{"suggestion": record}, nil
	case "enigma.verify_business_v2":
		body, err := enigmaKybBody(input)
		if err != nil {
			return nil, err
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost, URL: e.kybURL, Body: body,
			Headers: map[string]string{"x-api-key": apiKey, "accept": "application/json"},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, apiKey)
		}
		payload, jsonErr := providers.ProviderJSONObject(raw, "Enigma")
		if status < 200 || status >= 300 || jsonErr != nil {
			return nil, enigmaError(raw, payload, status, apiKey)
		}

		return payload, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Enigma action %q.", req.ActionID)
	}
}
