package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shopifyPartnerBaseURL = "https://partners.shopify.com"
const shopifyPartnerAPIVersion = "2026-07"

type shopifyPartnerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShopifyPartnerExecutor() *shopifyPartnerExecutor {
	return &shopifyPartnerExecutor{client: http.DefaultClient, baseURL: shopifyPartnerBaseURL}
}

const shopifyPartnerGetAppQuery = `query ShopifyPartnerGetApp($id: ID!) {
  app(id: $id) {
    id
    name
    apiKey
  }
}`

const shopifyPartnerListAppEventsQuery = `query ShopifyPartnerListAppEvents(
  $appId: ID!
  $first: Int
  $after: String
  $chargeId: ID
  $occurredAtMin: DateTime
  $occurredAtMax: DateTime
  $shopId: ID
  $types: [AppEventTypes!]
) {
  app(id: $appId) {
    id
    name
    apiKey
    events(
      first: $first
      after: $after
      chargeId: $chargeId
      occurredAtMin: $occurredAtMin
      occurredAtMax: $occurredAtMax
      shopId: $shopId
      types: $types
    ) {
      edges {
        cursor
        node {
          __typename
          type
          occurredAt
          app {
            id
            name
            apiKey
          }
          shop {
            id
            name
            myshopifyDomain
          }
        }
      }
      pageInfo {
        hasNextPage
        hasPreviousPage
      }
    }
  }
}`

const shopifyPartnerListEventsQuery = `query ShopifyPartnerListEvents(
  $first: Int
  $after: String
  $filter: EventFilterInput
  $orderBy: EventOrder
) {
  events(first: $first, after: $after, filter: $filter, orderBy: $orderBy) {
    edges {
      cursor
      node {
        __typename
        id
        eventType
        occurredAt
        shop {
          id
          name
          myshopifyDomain
        }
        subject {
          __typename
          ... on AppReference {
            id
            name
          }
          ... on ThemeReference {
            id
            name
          }
        }
      }
    }
    pageInfo {
      hasNextPage
      hasPreviousPage
      startCursor
      endCursor
    }
  }
}`

const shopifyPartnerListTransactionsQuery = `query ShopifyPartnerListTransactions(
  $first: Int
  $after: String
  $appId: ID
  $createdAtMin: DateTime
  $createdAtMax: DateTime
  $myshopifyDomain: String
  $shopId: ID
  $types: [TransactionType!]
) {
  transactions(
    first: $first
    after: $after
    appId: $appId
    createdAtMin: $createdAtMin
    createdAtMax: $createdAtMax
    myshopifyDomain: $myshopifyDomain
    shopId: $shopId
    types: $types
  ) {
    edges {
      cursor
      node {
        __typename
        id
        createdAt
      }
    }
    pageInfo {
      hasNextPage
      hasPreviousPage
    }
  }
}`

type shopifyPartnerCredential struct {
	APIKey         string `json:"apiKey"`
	OrganizationID string `json:"organizationId"`
}

func (e *shopifyPartnerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential shopifyPartnerCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Partner Connection credential needs an apiKey.")
	}
	orgID := strings.TrimSpace(credential.OrganizationID)
	if orgID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Partner Connection credential needs an organizationId.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var query string
	var variables map[string]any
	switch req.ActionID {
	case "shopify_partner.get_app":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		query = shopifyPartnerGetAppQuery
		variables = map[string]any{"id": id}
	case "shopify_partner.list_app_events":
		if _, err := providers.ProviderInputString(input, "appId"); err != nil {
			return nil, err
		}
		query = shopifyPartnerListAppEventsQuery
		variables = providers.ProviderCompactMap(providers.ProviderPickMap(input,
			"appId", "first", "after", "chargeId", "occurredAtMin", "occurredAtMax", "shopId", "types"))
	case "shopify_partner.list_partner_events":
		query = shopifyPartnerListEventsQuery
		variables = providers.ProviderCompactMap(providers.ProviderPickMap(input, "first", "after", "filter", "orderBy"))
	case "shopify_partner.list_transactions":
		query = shopifyPartnerListTransactionsQuery
		variables = providers.ProviderCompactMap(providers.ProviderPickMap(input,
			"first", "after", "appId", "createdAtMin", "createdAtMax", "myshopifyDomain", "shopId", "types"))
	case "shopify_partner.execute_graphql":
		text, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		query = text
		if vars, _, err := providers.ProviderOptionalObject(input, "variables"); err != nil {
			return nil, err
		} else {
			variables = vars
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	body := map[string]any{"query": query}
	if len(variables) > 0 {
		body["variables"] = variables
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + providers.JSEncode(orgID) + "/api/" + shopifyPartnerAPIVersion + "/graphql.json"
	secret := strings.TrimSpace(credential.APIKey)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    target,
		Headers: map[string]string{
			"x-shopify-access-token": secret,
			"accept":                 "application/json",
			"content-type":           "application/json",
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shopifyPartnerStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shopify Partner returned an invalid JSON payload."), secret)
	}
	if messages := shopifyPartnerGraphQLErrors(record["errors"]); len(messages) > 0 {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shopify Partner GraphQL error: %s", strings.Join(messages, "; ")), secret)
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shopify Partner returned an invalid data payload."), secret)
	}
	out, err := shopifyPartnerResult(req.ActionID, data)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shopifyPartnerGraphQLErrors(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, item := range list {
		if entry, ok := item.(map[string]any); ok {
			if message, ok := entry["message"].(string); ok && message != "" {
				out = append(out, message)
			} else {
				out = append(out, "unknown GraphQL error")
			}
		}
	}
	return out
}

func shopifyPartnerStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func shopifyPartnerNormalizeApp(value any) (any, error) {
	app, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	for _, key := range []string{"id", "name", "apiKey"} {
		if _, ok := app[key].(string); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Partner returned an invalid app payload.")
		}
	}
	return map[string]any{"id": app["id"], "name": app["name"], "apiKey": app["apiKey"], "raw": app}, nil
}

func shopifyPartnerPageInfo(value any, includeCursors bool) map[string]any {
	info, _ := value.(map[string]any)
	out := map[string]any{
		"hasNextPage":     info["hasNextPage"] == true,
		"hasPreviousPage": info["hasPreviousPage"] == true,
	}
	if includeCursors {
		out["startCursor"], _ = info["startCursor"].(string)
		out["endCursor"], _ = info["endCursor"].(string)
	}
	return out
}

func shopifyPartnerConnection(value any, includeCursors bool) ([]any, map[string]any, error) {
	connection, ok := value.(map[string]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Partner returned an invalid connection payload.")
	}
	edges, _ := connection["edges"].([]any)
	items := []any{}
	for _, item := range edges {
		edge, ok := item.(map[string]any)
		if !ok {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Partner returned an invalid edge payload.")
		}
		node, ok := edge["node"].(map[string]any)
		if !ok {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Partner returned an invalid node payload.")
		}
		cursor, _ := edge["cursor"].(string)
		items = append(items, map[string]any{"node": node, "cursor": cursor})
	}
	return items, shopifyPartnerPageInfo(connection["pageInfo"], includeCursors), nil
}

func shopifyPartnerResult(action string, data map[string]any) (any, error) {
	switch action {
	case "shopify_partner.get_app":
		app, err := shopifyPartnerNormalizeApp(data["app"])
		return map[string]any{"app": app}, err
	case "shopify_partner.execute_graphql":
		out := map[string]any{"data": data}
		return out, nil
	case "shopify_partner.list_app_events":
		app, err := shopifyPartnerNormalizeApp(data["app"])
		if err != nil {
			return nil, err
		}
		if app == nil {
			return map[string]any{"app": nil, "events": []any{}, "pageInfo": shopifyPartnerPageInfo(nil, false)}, nil
		}
		rawApp := data["app"].(map[string]any)
		edges, pageInfo, err := shopifyPartnerConnection(rawApp["events"], false)
		if err != nil {
			return nil, err
		}
		events := []any{}
		for _, entry := range edges {
			item := entry.(map[string]any)
			node := item["node"].(map[string]any)
			events = append(events, map[string]any{
				"type": node["type"], "occurredAt": node["occurredAt"],
				"app": node["app"], "shop": node["shop"], "cursor": item["cursor"], "raw": node,
			})
		}
		return map[string]any{"app": app, "events": events, "pageInfo": pageInfo}, nil
	case "shopify_partner.list_partner_events":
		edges, pageInfo, err := shopifyPartnerConnection(data["events"], true)
		if err != nil {
			return nil, err
		}
		events := []any{}
		for _, entry := range edges {
			item := entry.(map[string]any)
			node := item["node"].(map[string]any)
			subject, _ := node["subject"].(map[string]any)
			out := map[string]any{
				"id": node["id"], "eventType": node["eventType"], "occurredAt": node["occurredAt"],
				"shop": node["shop"], "cursor": item["cursor"], "raw": node,
			}
			if subject != nil {
				out["subjectType"] = subject["__typename"]
				out["subjectId"] = subject["id"]
				out["subjectName"] = subject["name"]
			}
			events = append(events, out)
		}
		return map[string]any{"events": events, "pageInfo": pageInfo}, nil
	}
	edges, pageInfo, err := shopifyPartnerConnection(data["transactions"], false)
	if err != nil {
		return nil, err
	}
	transactions := []any{}
	for _, entry := range edges {
		item := entry.(map[string]any)
		node := item["node"].(map[string]any)
		transactions = append(transactions, map[string]any{
			"id": node["id"], "createdAt": node["createdAt"], "type": node["__typename"],
			"cursor": item["cursor"], "raw": node,
		})
	}
	return map[string]any{"transactions": transactions, "pageInfo": pageInfo}, nil
}
