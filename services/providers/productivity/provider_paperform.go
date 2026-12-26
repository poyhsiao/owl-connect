package productivity

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const paperformAPIBaseURL = "https://api.paperform.co/v1"

type paperformExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPaperformExecutor() *paperformExecutor {
	return &paperformExecutor{client: http.DefaultClient, baseURL: paperformAPIBaseURL}
}

var paperformPaginationQuery = []string{"limit", "skip", "after_id", "before_id", "before_date", "after_date", "sort"}

type paperformRoute struct {
	path      string
	pathKeys  []string
	suffix    string
	tailKey   string
	query     []string
	listKey   string
	resultKey string
	sourceKey string
	page      bool
	raw       bool
	first     bool
}

var paperformRoutes = map[string]paperformRoute{
	"paperform.list_forms": {
		path: "/forms", query: append([]string{"search"}, paperformPaginationQuery...),
		listKey: "forms", page: true, raw: true,
	},
	"paperform.get_form": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, resultKey: "form",
	},
	"paperform.list_form_fields": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/fields", query: []string{"search"},
		listKey: "fields", raw: true,
	},
	"paperform.get_form_field": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/fields", tailKey: "field_key", resultKey: "field",
	},
	"paperform.list_form_submissions": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/submissions", query: paperformPaginationQuery,
		listKey: "submissions", page: true, raw: true,
	},
	"paperform.get_form_submission": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/submissions", tailKey: "id", resultKey: "submission",
	},
	"paperform.get_submission": {
		path: "/submissions", pathKeys: []string{"id"}, resultKey: "submission",
	},
	"paperform.list_form_partial_submissions": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/partial-submissions", query: paperformPaginationQuery,
		listKey: "partial-submissions", resultKey: "partial_submissions", page: true, raw: true,
	},
	"paperform.get_form_partial_submission": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/partial-submissions", tailKey: "id",
		resultKey: "partial_submission", sourceKey: "partial-submission",
	},
	"paperform.get_partial_submission": {
		path: "/partial-submissions", pathKeys: []string{"id"},
		resultKey: "partial_submission", sourceKey: "partial-submission",
	},
	"paperform.list_form_products": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/products", query: []string{"search"},
		listKey: "products", raw: true,
	},
	"paperform.get_form_product": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/products", tailKey: "product_sku",
		listKey: "products", resultKey: "product", first: true,
	},
	"paperform.list_form_coupons": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/coupons",
		listKey: "coupons", raw: true,
	},
	"paperform.get_form_coupon": {
		path: "/forms", pathKeys: []string{"slug_or_id"}, suffix: "/coupons", tailKey: "code", resultKey: "coupon",
	},
}

func (e *paperformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := paperformRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Paperform", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for _, key := range route.pathKeys {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(value)
	}
	path += route.suffix
	if route.tailKey != "" {
		value, err := providers.ProviderInputString(input, route.tailKey)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(value)
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, present := input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paperformStatusError(status, payload), secret)
	}
	record, _ := payload.(map[string]any)
	results, _ := record["results"].(map[string]any)
	if results == nil {
		results = map[string]any{}
	}
	out := map[string]any{}
	if route.listKey != "" {
		items, _ := results[route.listKey].([]any)
		if items == nil {
			items = []any{}
		}
		if route.first {
			if len(items) == 0 {
				return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperform response must include %s.", route.listKey), secret)
			}
			out[route.resultKey] = items[0]
		} else {
			key := route.resultKey
			if key == "" {
				key = route.listKey
			}
			out[key] = items
		}
	} else if route.resultKey != "" {
		source := route.resultKey
		if route.sourceKey != "" {
			source = route.sourceKey
		}
		object, ok := results[source].(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Paperform response must include %s.", source), secret)
		}
		out[route.resultKey] = object
	}
	if route.page {
		out["page"] = map[string]any{
			"total":    record["total"],
			"has_more": record["has_more"],
			"limit":    record["limit"],
			"skip":     record["skip"],
		}
	}
	if route.raw {
		out["raw"] = record
	}

	return out, nil
}

func paperformStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
