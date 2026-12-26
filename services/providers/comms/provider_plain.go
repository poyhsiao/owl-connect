package comms

import (
	"context"
	"encoding/json"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const plainDefaultBaseURL = "https://core-api.uk.plain.com/graphql/v1"

const (
	plainCustomerSelection = `
  id
  externalId
  fullName
  shortName
  email {
    email
    isVerified
  }
  avatarUrl
  createdAt {
    iso8601
  }
  updatedAt {
    iso8601
  }
`
	plainGetCustomerByEmailOperation = `query GetCustomerByEmail($email: String!) {
    customerByEmail(email: $email) {` + plainCustomerSelection + `}
  }`
	plainGetCustomerByExternalIDOperation = `query GetCustomerByExternalId($externalId: ID!) {
    customerByExternalId(externalId: $externalId) {` + plainCustomerSelection + `}
  }`
	plainSearchCustomersOperation = `query SearchCustomers($searchQuery: CustomersSearchQuery!, $first: Int, $after: String) {
    searchCustomers(searchQuery: $searchQuery, first: $first, after: $after) {
      edges { node {` + plainCustomerSelection + `} }
      pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
    }
  }`
	plainUpsertCustomerOperation = `mutation UpsertCustomer($input: UpsertCustomerInput!) {
    upsertCustomer(input: $input) {
      result
      customer {` + plainCustomerSelection + `}
      error { message type code }
    }
  }`
)

type plainExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlainExecutor() *plainExecutor {
	return &plainExecutor{client: http.DefaultClient, baseURL: plainDefaultBaseURL}
}

func (e *plainExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Plain", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Plain Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var operationName, query string
	var variables map[string]any
	switch req.ActionID {
	case "plain.get_customer_by_email":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		operationName, query = "GetCustomerByEmail", plainGetCustomerByEmailOperation
		variables = map[string]any{"email": email}
	case "plain.get_customer_by_external_id":
		externalID, err := providers.ProviderInputString(input, "externalId")
		if err != nil {
			return nil, err
		}
		operationName, query = "GetCustomerByExternalId", plainGetCustomerByExternalIDOperation
		variables = map[string]any{"externalId": externalID}
	case "plain.search_customers":
		term, err := providers.ProviderInputString(input, "term")
		if err != nil {
			return nil, err
		}
		operationName, query = "SearchCustomers", plainSearchCustomersOperation
		variables = map[string]any{
			"searchQuery": map[string]any{"or": []any{
				map[string]any{"fullName": map[string]any{"caseInsensitiveContains": term}},
				map[string]any{"shortName": map[string]any{"caseInsensitiveContains": term}},
				map[string]any{"email": map[string]any{"caseInsensitiveContains": term}},
				map[string]any{"externalId": map[string]any{"caseInsensitiveContains": term}},
			}},
		}
		if first, ok, err := providers.ProviderOptionalNumber(input, "first"); err != nil {
			return nil, err
		} else if ok {
			variables["first"] = first
		}
		if after := providers.ProviderOptionalString(input, "after"); after != "" {
			variables["after"] = after
		}
	case "plain.upsert_customer":
		upsertInput, err := plainUpsertInput(input)
		if err != nil {
			return nil, err
		}
		operationName, query = "UpsertCustomer", plainUpsertCustomerOperation
		variables = map[string]any{"input": upsertInput}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	body, err := json.Marshal(map[string]any{"operationName": operationName, "query": query, "variables": variables})
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Plain request body is invalid.")
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL,
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + secret, "content-type": "application/json"},
		RawBody: string(body),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Plain")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Plain returned malformed JSON.")
	}
	document, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Plain response must be a JSON object.")
	}
	if graphQLErrors, ok := document["errors"].([]any); ok && len(graphQLErrors) > 0 {
		entry := plainObject(graphQLErrors[0])
		message, _ := entry["message"].(string)
		if message == "" {
			message = "Plain GraphQL request failed."
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", providers.ProviderRedactKey(message, secret))
	}
	data := plainObject(document["data"])
	switch req.ActionID {
	case "plain.get_customer_by_email":
		return map[string]any{"customer": plainNormalizeCustomer(data["customerByEmail"], "customerByEmail")}, nil
	case "plain.get_customer_by_external_id":
		return map[string]any{"customer": plainNormalizeCustomer(data["customerByExternalId"], "customerByExternalId")}, nil
	case "plain.search_customers":
		connection := plainObject(data["searchCustomers"])
		edges, ok := connection["edges"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "searchCustomers edges is missing.")
		}
		customers := make([]any, 0, len(edges))
		for _, edge := range edges {
			customers = append(customers, plainNormalizeCustomer(plainObject(edge)["node"], "searchCustomers.node"))
		}
		pageInfo := plainObject(connection["pageInfo"])
		return map[string]any{
			"customers": customers,
			"pageInfo": map[string]any{
				"hasNextPage":     pageInfo["hasNextPage"],
				"hasPreviousPage": pageInfo["hasPreviousPage"],
				"startCursor":     providers.ProviderNullableString(pageInfo["startCursor"]),
				"endCursor":       providers.ProviderNullableString(pageInfo["endCursor"]),
			},
		}, nil
	default:
		result := plainObject(data["upsertCustomer"])
		if mutationError := plainObject(result["error"]); len(mutationError) > 0 {
			message, _ := mutationError["message"].(string)
			if message == "" {
				message = "Plain upsertCustomer failed."
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		resultText, _ := result["result"].(string)
		return map[string]any{"result": resultText, "customer": plainNormalizeCustomer(result["customer"], "upsertCustomer.customer")}, nil
	}
}

func plainUpsertInput(input map[string]any) (map[string]any, error) {
	identifier, ok, err := providers.ProviderObject(input, "identifier")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "identifier must be an object.")
	}
	onCreate, ok, err := providers.ProviderObject(input, "onCreate")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "onCreate must be an object.")
	}
	onUpdate, ok, err := providers.ProviderObject(input, "onUpdate")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "onUpdate must be an object.")
	}
	fullName, err := providers.ProviderInputString(onCreate, "fullName")
	if err != nil {
		return nil, err
	}
	email, err := providers.ProviderInputString(onCreate, "email")
	if err != nil {
		return nil, err
	}
	createEmail := map[string]any{"email": email, "isVerified": false}
	if verified, ok, err := providers.ProviderOptionalBool(onCreate, "emailVerified"); err != nil {
		return nil, err
	} else if ok {
		createEmail["isVerified"] = verified
	}
	create := map[string]any{"fullName": fullName, "email": createEmail}
	for _, field := range []string{"externalId", "shortName"} {
		if value := providers.ProviderOptionalString(onCreate, field); value != "" {
			create[field] = value
		}
	}
	id := providers.ProviderCompactMap(map[string]any{
		"emailAddress": providers.ProviderOptionalString(identifier, "emailAddress"),
		"externalId":   providers.ProviderOptionalString(identifier, "externalId"),
		"customerId":   providers.ProviderOptionalString(identifier, "customerId"),
	})
	update := map[string]any{}
	for _, field := range []string{"fullName", "shortName", "externalId"} {
		if value, ok := onUpdate[field].(string); ok && value != "" {
			update[field] = map[string]any{"value": value}
		}
	}
	if updateEmail, ok := onUpdate["email"].(string); ok && updateEmail != "" {
		entry := map[string]any{"email": updateEmail, "isVerified": false}
		if verified, ok, err := providers.ProviderOptionalBool(onUpdate, "emailVerified"); err != nil {
			return nil, err
		} else if ok {
			entry["isVerified"] = verified
		}
		update["email"] = entry
	}
	return map[string]any{"identifier": id, "onCreate": create, "onUpdate": update}, nil
}

func plainObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	if object == nil {
		return map[string]any{}
	}
	return object
}

func plainNormalizeCustomer(value any, label string) map[string]any {
	customer := plainObject(value)
	email := plainObject(customer["email"])
	return map[string]any{
		"id":            providers.ProviderStringValue(customer["id"]),
		"externalId":    providers.ProviderNullableString(customer["externalId"]),
		"fullName":      providers.ProviderStringValue(customer["fullName"]),
		"shortName":     providers.ProviderNullableString(customer["shortName"]),
		"email":         providers.ProviderStringValue(email["email"]),
		"emailVerified": email["isVerified"],
		"avatarUrl":     providers.ProviderNullableString(customer["avatarUrl"]),
		"createdAt":     plainObject(customer["createdAt"])["iso8601"],
		"updatedAt":     plainObject(customer["updatedAt"])["iso8601"],
	}
}
