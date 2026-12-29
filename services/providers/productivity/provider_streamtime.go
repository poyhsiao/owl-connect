package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const streamtimeAPIBaseURL = "https://api.streamtime.net/v2"

type streamtimeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStreamtimeExecutor() *streamtimeExecutor {
	return &streamtimeExecutor{client: http.DefaultClient, baseURL: streamtimeAPIBaseURL}
}

type streamtimeRoute struct {
	method    string
	path      string
	outputKey string
	isArray   bool
	bodyKeys  []string
	intFields []string
}

var streamtimeRoutes = map[string]streamtimeRoute{
	"streamtime.get_organisation":       {method: http.MethodGet, path: "/organisation", outputKey: "organisation"},
	"streamtime.list_branches":          {method: http.MethodGet, path: "/branches", outputKey: "branches", isArray: true},
	"streamtime.list_rate_cards":        {method: http.MethodGet, path: "/rate_cards", outputKey: "rateCards", isArray: true},
	"streamtime.list_users":             {method: http.MethodGet, path: "/users", outputKey: "users", isArray: true},
	"streamtime.create_company":         {method: http.MethodPost, path: "/companies", outputKey: "company", bodyKeys: []string{"name", "taxNumber", "phone1", "phone2", "websiteAddress"}},
	"streamtime.get_company":            {method: http.MethodGet, path: "/companies/%d", outputKey: "company", intFields: []string{"companyId"}},
	"streamtime.update_company":         {method: http.MethodPut, path: "/companies/%d", outputKey: "company", intFields: []string{"companyId"}, bodyKeys: []string{"name", "taxNumber", "phone1", "phone2", "websiteAddress"}},
	"streamtime.list_company_contacts":  {method: http.MethodGet, path: "/companies/%d/contacts", outputKey: "contacts", isArray: true, intFields: []string{"companyId"}},
	"streamtime.create_company_contact": {method: http.MethodPost, path: "/companies/%d/contacts", outputKey: "contact", intFields: []string{"companyId"}, bodyKeys: []string{"firstName", "lastName", "email", "phoneNumber", "position"}},
	"streamtime.get_contact":            {method: http.MethodGet, path: "/contacts/%d", outputKey: "contact", intFields: []string{"contactId"}},
	"streamtime.update_contact":         {method: http.MethodPut, path: "/contacts/%d", outputKey: "contact", intFields: []string{"contactId"}, bodyKeys: []string{"firstName", "lastName", "email", "phoneNumber", "position"}},
	"streamtime.create_job":             {method: http.MethodPost, path: "/jobs", outputKey: "job", bodyKeys: []string{"companyId", "jobLeadUserId", "rateCardId", "branchId", "name", "number", "contactId", "purchaseOrderNumber"}},
	"streamtime.get_job":                {method: http.MethodGet, path: "/jobs/%d", outputKey: "job", intFields: []string{"jobId"}},
	"streamtime.update_job":             {method: http.MethodPut, path: "/jobs/%d", outputKey: "job", intFields: []string{"jobId"}, bodyKeys: []string{"companyId", "jobLeadUserId", "rateCardId", "branchId", "name", "number", "contactId", "purchaseOrderNumber"}},
}

func (e *streamtimeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Streamtime", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := streamtimeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for _, field := range route.intFields {
		id, err := providers.ProviderPositiveInt(input, field)
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "%d", strconv.Itoa(id), 1)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	var body any
	if len(route.bodyKeys) > 0 {
		payload := providers.ProviderPickMap(input, route.bodyKeys...)
		if len(payload) > 0 {
			body = payload
			headers["content-type"] = "application/json"
		}
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: e.baseURL + path, Headers: headers, Body: body,
	}, "Streamtime", secret, false)
	if err != nil {
		return nil, err
	}
	if route.isArray {
		items, err := providers.ProviderJSONArray(raw, "Streamtime response")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{route.outputKey: items}, nil
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Streamtime response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return map[string]any{route.outputKey: payload}, nil
}
