package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const printavoAPIBaseURL = "https://www.printavo.com/api/v2"

type printavoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPrintavoExecutor() *printavoExecutor {
	return &printavoExecutor{client: http.DefaultClient, baseURL: printavoAPIBaseURL}
}

var printavoActionNames = map[string]bool{
	"printavo.get_account":    true,
	"printavo.identify":       true,
	"printavo.list_contacts":  true,
	"printavo.list_customers": true,
	"printavo.list_orders":    true,
	"printavo.list_tasks":     true,
}

type printavoCredential struct {
	APIKey string `json:"apiKey"`
	Email  string `json:"email"`
}

const (
	printavoIdentifyQuery = `query PrintavoIdentify {
  user {
    id
    name
    email
    phone
    timeZone
    account {
      id
      companyName
      companyEmail
      phone
      website
      locale
      logoUrl
    }
  }
}`
	printavoAccountQuery = `query PrintavoAccount {
  account {
    id
    companyName
    companyEmail
    phone
    website
    locale
    logoUrl
  }
}`
	printavoPageInfoSelection = `
pageInfo {
  hasNextPage
  hasPreviousPage
  startCursor
  endCursor
}`
	printavoContactSelection = `
id
firstName
lastName
fullName
email
phone
fax
orderCount
customer {
  id
  companyName
  publicUrl
}`
	printavoContactsQuery = `query PrintavoContacts(
  $first: Int
  $last: Int
  $after: String
  $before: String
  $query: String
  $primaryOnly: Boolean
) {
  contacts(
    first: $first
    last: $last
    after: $after
    before: $before
    query: $query
    primaryOnly: $primaryOnly
  ) {
    ` + printavoPageInfoSelection + `
    totalNodes
    totalAmount
    nodes {
      ` + printavoContactSelection + `
    }
  }
}`
	printavoCustomersQuery = `query PrintavoCustomers($first: Int, $last: Int, $after: String, $before: String) {
  customers(first: $first, last: $last, after: $after, before: $before) {
    ` + printavoPageInfoSelection + `
    totalNodes
    totalAmount
    nodes {
      id
      companyName
      publicUrl
      orderCount
      taxExempt
      salesTax
      primaryContact {
        id
        fullName
        email
      }
    }
  }
}`
	printavoTasksQuery = `query PrintavoTasks(
  $first: Int
  $last: Int
  $after: String
  $before: String
  $assigneeId: ID
  $completed: Boolean
  $dueAfter: ISO8601DateTime
  $dueBefore: ISO8601DateTime
) {
  tasks(
    first: $first
    last: $last
    after: $after
    before: $before
    assigneeId: $assigneeId
    completed: $completed
    dueAfter: $dueAfter
    dueBefore: $dueBefore
  ) {
    ` + printavoPageInfoSelection + `
    totalNodes
    totalAmount
    nodes {
      id
      name
      completed
      dueAt
      completedAt
      sourcePresetTaskGroupTitle
      assignedTo {
        id
        name
        email
        phone
        timeZone
      }
    }
  }
}`
	printavoOrderSelection = `
id
visualId
nickname
total
subtotal
amountPaid
amountOutstanding
paidInFull
customerDueAt
dueAt
startAt
publicUrl
url
tags
contact {
  id
  fullName
  email
}
status {
  id
  name
  type
  color
}`
	printavoOrdersQuery = `query PrintavoOrders(
  $first: Int
  $last: Int
  $after: String
  $before: String
  $query: String
  $statusIds: [ID!]
  $excludeStatusIds: [ID!]
  $tags: [String!]
  $inProductionAfter: ISO8601DateTime
  $inProductionBefore: ISO8601DateTime
) {
  orders(
    first: $first
    last: $last
    after: $after
    before: $before
    query: $query
    statusIds: $statusIds
    excludeStatusIds: $excludeStatusIds
    tags: $tags
    inProductionAfter: $inProductionAfter
    inProductionBefore: $inProductionBefore
  ) {
    ` + printavoPageInfoSelection + `
    nodes {
      __typename
      ... on Invoice {
        ` + printavoOrderSelection + `
      }
      ... on Quote {
        ` + printavoOrderSelection + `
      }
    }
  }
}`
)

func (e *printavoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !printavoActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Printavo Connection has no api_key credential.")
	}
	var credential printavoCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Printavo Connection credential must be JSON with an apiKey and email.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	email := strings.TrimSpace(credential.Email)
	if secret == "" || email == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Printavo Connection credential needs an apiKey and email.")
	}

	query, variables, err := printavoQuerySpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	if query == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Action %s is not supported.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/"),
		Body:   map[string]any{"query": query, "variables": providers.ProviderCompactMap(variables)},
		Headers: map[string]string{
			"accept": "application/json", "content-type": "application/json", "token": secret, "email": email,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, email)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secret, email)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(parseErr, secret, email)
	}
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo returned an invalid GraphQL response.")
	}
	if errors, ok := body["errors"].([]any); ok && len(errors) > 0 {
		messages := []string{}
		for _, item := range errors {
			if entry, ok := item.(map[string]any); ok {
				if message, ok := entry["message"].(string); ok && message != "" {
					messages = append(messages, message)
				}
			}
		}
		message := strings.Join(messages, "; ")
		if message == "" {
			message = "Printavo GraphQL request failed"
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", providers.ProviderRedactKey(message, secret, email))
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo GraphQL response is missing data.")
	}
	return printavoNormalize(req.ActionID, data)
}

func printavoQuerySpec(action string, input map[string]any) (string, map[string]any, error) {
	switch action {
	case "printavo.identify":
		return printavoIdentifyQuery, map[string]any{}, nil
	case "printavo.get_account":
		return printavoAccountQuery, map[string]any{}, nil
	case "printavo.list_contacts", "printavo.list_customers", "printavo.list_tasks", "printavo.list_orders":
		first, firstOK, err := providers.ProviderOptionalInt(input, "first")
		if err != nil {
			return "", nil, err
		}
		last, lastOK, err := providers.ProviderOptionalInt(input, "last")
		if err != nil {
			return "", nil, err
		}
		if firstOK && lastOK {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "first and last cannot be used together.")
		}
		variables := map[string]any{}
		if firstOK {
			variables["first"] = first
		}
		if lastOK {
			variables["last"] = last
		}
		variables["after"] = providers.ProviderOptionalString(input, "after")
		variables["before"] = providers.ProviderOptionalString(input, "before")
		switch action {
		case "printavo.list_contacts":
			variables["query"] = providers.ProviderOptionalString(input, "query")
			if primaryOnly, ok, err := providers.ProviderOptionalBool(input, "primaryOnly"); err != nil {
				return "", nil, err
			} else if ok {
				variables["primaryOnly"] = primaryOnly
			}
			return printavoContactsQuery, variables, nil
		case "printavo.list_customers":
			return printavoCustomersQuery, variables, nil
		case "printavo.list_tasks":
			variables["assigneeId"] = providers.ProviderOptionalString(input, "assigneeId")
			if completed, ok, err := providers.ProviderOptionalBool(input, "completed"); err != nil {
				return "", nil, err
			} else if ok {
				variables["completed"] = completed
			}
			variables["dueAfter"] = providers.ProviderOptionalString(input, "dueAfter")
			variables["dueBefore"] = providers.ProviderOptionalString(input, "dueBefore")
			return printavoTasksQuery, variables, nil
		default:
			variables["query"] = providers.ProviderOptionalString(input, "query")
			variables["statusIds"] = printavoStringSlice(input["statusIds"])
			variables["excludeStatusIds"] = printavoStringSlice(input["excludeStatusIds"])
			variables["tags"] = printavoStringSlice(input["tags"])
			variables["inProductionAfter"] = providers.ProviderOptionalString(input, "inProductionAfter")
			variables["inProductionBefore"] = providers.ProviderOptionalString(input, "inProductionBefore")
			return printavoOrdersQuery, variables, nil
		}
	}
	return "", nil, nil
}

func printavoStringSlice(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			result = append(result, text)
		}
	}
	return result
}

func printavoNormalize(action string, data map[string]any) (any, error) {
	normalizeConnection := func(field string) (map[string]any, error) {
		connection, ok := data[field].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo GraphQL response is missing %s.", field)
		}
		pageInfo, ok := connection["pageInfo"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo response is missing pageInfo.")
		}
		nodes := []map[string]any{}
		if items, ok := connection["nodes"].([]any); ok {
			for _, item := range items {
				if record, ok := item.(map[string]any); ok {
					raw := make(map[string]any, len(record))
					for key, value := range record {
						raw[key] = value
					}
					normalized := make(map[string]any, len(record)+1)
					for key, value := range record {
						normalized[key] = value
					}
					normalized["raw"] = raw
					nodes = append(nodes, normalized)
				}
			}
		}
		result := map[string]any{
			"pageInfo":    pageInfo,
			"totalNodes":  connection["totalNodes"],
			"totalAmount": connection["totalAmount"],
			field:         nodes,
		}
		return result, nil
	}
	switch action {
	case "printavo.identify":
		user, ok := data["user"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo GraphQL response is missing user.")
		}
		account, ok := user["account"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo GraphQL response is missing account.")
		}
		return map[string]any{"user": user, "account": account}, nil
	case "printavo.get_account":
		account, ok := data["account"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printavo GraphQL response is missing account.")
		}
		return map[string]any{"account": account}, nil
	case "printavo.list_contacts":
		return normalizeConnection("contacts")
	case "printavo.list_customers":
		return normalizeConnection("customers")
	case "printavo.list_tasks":
		return normalizeConnection("tasks")
	case "printavo.list_orders":
		result, err := normalizeConnection("orders")
		if err != nil {
			return nil, err
		}
		delete(result, "totalNodes")
		delete(result, "totalAmount")
		return result, nil
	}
	return data, nil
}
