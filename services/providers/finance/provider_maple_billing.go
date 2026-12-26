package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mapleBillingBaseURL = "https://api.getmeasure.com/api/v1"

type mapleBillingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMapleBillingExecutor() *mapleBillingExecutor {
	return &mapleBillingExecutor{client: http.DefaultClient, baseURL: mapleBillingBaseURL}
}

type mapleBillingCredential struct {
	apiKey    string
	companyID string
}

func (e *mapleBillingExecutor) resolveCredential(credentials string) (mapleBillingCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Measure")
	if err != nil {
		return mapleBillingCredential{}, err
	}
	var parsed struct {
		CompanyID string `json:"companyId"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return mapleBillingCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Measure Connection credential must be JSON with an apiKey and companyId.")
	}
	companyID := strings.TrimSpace(parsed.CompanyID)
	if !strings.HasPrefix(companyID, "cmp_") || len(companyID) <= len("cmp_") {
		return mapleBillingCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Measure Connection companyId must start with cmp_.")
	}

	return mapleBillingCredential{apiKey: apiKey, companyID: companyID}, nil
}

func (e *mapleBillingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{
			"Authorization": "Bearer " + credential.apiKey,
			"Content-Type":  "application/json",
		},
		Method: http.MethodGet,
	}
	base := e.baseURL + "/companies/" + providers.JSEncode(credential.companyID)
	var outputKey string
	var normalize func(map[string]any) (any, error)
	switch req.ActionID {
	case "maple_billing.create_customer":
		call.Method, call.URL = http.MethodPost, base+"/customers"
		call.Body = mapleBillingCustomerBody(req.Input)
		outputKey, normalize = "customer", mapleBillingNormalizer("customer")
	case "maple_billing.update_customer":
		id, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		body := mapleBillingCustomerBody(req.Input)
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one customer field must be provided for update.")
		}
		call.Method, call.URL, call.Body = http.MethodPatch, base+"/customers/"+providers.JSEncode(id), body
		outputKey, normalize = "customer", mapleBillingNormalizer("customer")
	case "maple_billing.find_customers":
		call.Method, call.URL, call.Body = http.MethodPost, base+"/customers/find", mapleBillingFindBody(req.Input)
		return e.find(ctx, credential, call, "customers", "customer")
	case "maple_billing.get_customer":
		id, err := providers.ProviderInputString(req.Input, "customerId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/customers/" + providers.JSEncode(id)
		outputKey, normalize = "customer", mapleBillingNormalizer("customer")
	case "maple_billing.find_products":
		call.Method, call.URL, call.Body = http.MethodPost, base+"/products/find", mapleBillingFindBody(req.Input)
		return e.find(ctx, credential, call, "products", "product")
	case "maple_billing.get_product":
		id, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/products/" + providers.JSEncode(id)
		outputKey, normalize = "product", mapleBillingNormalizer("product")
	case "maple_billing.find_product_pricing":
		call.Method, call.URL, call.Body = http.MethodPost, base+"/pricing/find", mapleBillingFindBody(req.Input)
		return e.find(ctx, credential, call, "productPricing", "product_pricing")
	case "maple_billing.get_product_pricing":
		id, err := providers.ProviderInputString(req.Input, "productPricingId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/pricing/" + providers.JSEncode(id)
		outputKey, normalize = "productPricing", mapleBillingNormalizer("product_pricing")
	case "maple_billing.find_subscriptions":
		call.Method, call.URL, call.Body = http.MethodPost, base+"/subscriptions/find", mapleBillingFindBody(req.Input)
		return e.find(ctx, credential, call, "subscriptions", "subscription")
	case "maple_billing.get_subscription":
		id, err := providers.ProviderInputString(req.Input, "subscriptionId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/subscriptions/" + providers.JSEncode(id)
		outputKey, normalize = "subscription", mapleBillingNormalizer("subscription")
	case "maple_billing.create_checkout_session":
		body, err := mapleBillingCheckoutBody(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPost, base+"/checkout", body
		outputKey, normalize = "checkoutSession", mapleBillingNormalizer("checkout_session")
	case "maple_billing.get_checkout_session":
		id, err := providers.ProviderInputString(req.Input, "checkoutSessionId")
		if err != nil {
			return nil, err
		}
		call.URL = base + "/checkout/" + providers.JSEncode(id)
		outputKey, normalize = "checkoutSession", mapleBillingNormalizer("checkout_session")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if idempotencyKey := providers.ProviderOptionalString(req.Input, "idempotencyKey"); idempotencyKey != "" {
		call.Headers["Idempotency-Key"] = idempotencyKey
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Measure", credential.apiKey, true)
	if err != nil {
		return nil, err
	}
	record, err := providers.ProviderJSONObject(raw, "Measure response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.apiKey)
	}
	value, err := normalize(record)
	if err != nil {
		return nil, err
	}

	return map[string]any{outputKey: value}, nil
}

func (e *mapleBillingExecutor) find(
	ctx context.Context,
	credential mapleBillingCredential,
	call providers.ProviderCall,
	collection string,
	itemLabel string,
) (any, error) {
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Measure", credential.apiKey, false)
	if err != nil {
		return nil, err
	}
	object, err := providers.ProviderJSONObject(raw, "Measure list response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.apiKey)
	}
	items, _ := object["results"].([]any)
	normalize := mapleBillingNormalizer(itemLabel)
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Measure %s item is not an object.", itemLabel)
		}
		normalized, err := normalize(record)
		if err != nil {
			return nil, err
		}
		records = append(records, normalized)
	}
	pagination, _ := object["pagination"].(map[string]any)
	if pagination == nil {
		pagination = map[string]any{}
	}

	return map[string]any{
		collection: records,
		"pagination": map[string]any{
			"fromKey": pagination["from_key"], "limit": pagination["limit"], "raw": pagination,
		},
	}, nil
}

func mapleBillingNormalizer(kind string) func(map[string]any) (any, error) {
	return func(record map[string]any) (any, error) {
		if record["id"] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Measure response is missing %s.id.", kind)
		}
		output := map[string]any{"id": record["id"]}
		switch kind {
		case "customer":
			output["identifier"] = record["identifier"]
			output["displayName"] = record["display_name"]
			output["email"] = record["email"]
			output["orgName"] = record["org_name"]
			output["status"] = record["status"]
		case "product":
			output["name"] = record["name"]
			output["externalName"] = record["external_name"]
			output["state"] = record["state"]
		case "product_pricing":
			output["productId"] = record["product_id"]
			output["name"] = record["name"]
			output["currency"] = record["currency"]
			output["state"] = record["state"]
		case "subscription":
			output["customerId"] = record["customer_id"]
			output["status"] = record["status"]
			output["currency"] = record["currency"]
		case "checkout_session":
			output["url"] = record["url"]
			output["customerId"] = record["customer_id"]
			output["status"] = record["status"]
		}
		output["raw"] = record

		return output, nil
	}
}

func mapleBillingCustomerBody(input map[string]any) map[string]any {
	return providers.ProviderPickMap(input,
		"address", "billingEmails", "childRollupBilling", "email", "excludeFromMetrics", "identifier",
		"locale", "metadata", "name", "orgName", "ownerId", "parentCustomerId", "phone", "tags", "title")
}

func mapleBillingFindBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if value := input["includeMeta"]; value != nil {
		body["include_meta"] = value
	}
	if value := input["query"]; value != nil {
		body["query"] = value
	}
	if value := input["sortKey"]; value != nil {
		body["sort_key"] = value
	}
	if pagination, ok := input["pagination"].(map[string]any); ok {
		body["pagination"] = providers.ProviderCompactMap(map[string]any{
			"from_key": pagination["fromKey"], "limit": pagination["limit"],
		})
	}

	return body
}

func mapleBillingCheckoutBody(input map[string]any) (map[string]any, error) {
	customerID, err := providers.ProviderInputString(input, "customerId")
	if err != nil {
		return nil, err
	}
	items, ok := input["configItems"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "configItems must be a non-empty array.")
	}
	body := providers.ProviderPickMap(input,
		"autoCharges", "autoRenews", "bundlePricingId", "changeProrationType", "changeResetBillingAnchor",
		"changeTiming", "discounts", "metadata", "onetimeItems", "options", "previousSubscriptionId",
		"productPricingIds", "term", "trial", "trialTerm", "type")
	body["config_items"] = items
	body["customer_id"] = customerID
	if body["type"] == nil {
		body["type"] = "CHECKOUT_SESSION"
	}

	return body, nil
}
