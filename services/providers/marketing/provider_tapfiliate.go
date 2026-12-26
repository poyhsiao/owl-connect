package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tapfiliateBaseURL = "https://api.tapfiliate.com/1.6"

type tapfiliateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTapfiliateExecutor() *tapfiliateExecutor {
	return &tapfiliateExecutor{client: http.DefaultClient, baseURL: tapfiliateBaseURL}
}

type tapfiliateRoute struct {
	method  string
	path    string
	query   []string
	body    []string
	listKey string
	itemKey string
}

var tapfiliateRoutes = map[string]tapfiliateRoute{
	"tapfiliate.list_affiliates": {
		path: "/affiliates/", query: []string{"page", "click_id", "source_id", "email", "referral_code", "parent_id", "affiliate_group_id"},
		listKey: "affiliates",
	},
	"tapfiliate.get_affiliate":    {path: "/affiliates/{affiliate_id}/", itemKey: "affiliate"},
	"tapfiliate.create_affiliate": {method: http.MethodPost, path: "/affiliates/", body: []string{"firstname", "lastname", "email", "password", "company", "address", "custom_fields"}, itemKey: "affiliate"},
	"tapfiliate.list_conversions": {
		path: "/conversions/", query: []string{"page", "program_id", "external_id", "affiliate_id", "pending", "date_from", "date_to", "use_profile_timezone"},
		listKey: "conversions",
	},
	"tapfiliate.create_conversion": {
		method: http.MethodPost, path: "/conversions/", query: []string{"override_max_cookie_time"},
		body:    []string{"referral_code", "tracking_id", "click_id", "coupon", "currency", "asset_id", "source_id", "external_id", "amount", "customer_id", "commission_type", "commissions", "meta_data", "program_group", "user_agent", "ip"},
		itemKey: "conversion",
	},
	"tapfiliate.list_commissions": {
		path: "/commissions/", query: []string{"page", "affiliate_id", "status", "paid"}, listKey: "commissions",
	},
	"tapfiliate.list_programs":          {path: "/programs/", query: []string{"page", "asset_id"}, listKey: "programs"},
	"tapfiliate.list_affiliate_groups":  {path: "/affiliate-groups/", query: []string{"page"}, listKey: "affiliate_groups"},
	"tapfiliate.create_affiliate_group": {method: http.MethodPost, path: "/affiliate-groups/", body: []string{"title"}, itemKey: "affiliate_group"},
	"tapfiliate.list_clicks":            {path: "/clicks/", query: []string{"page", "program_id", "affiliate_id", "date_from", "date_to"}, listKey: "clicks"},
	"tapfiliate.create_click": {
		method: http.MethodPost, path: "/clicks/",
		body:    []string{"referral_code", "source_id", "meta_data", "referrer", "landing_page", "user_agent", "ip"},
		itemKey: "click",
	},
}

func (e *tapfiliateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := tapfiliateRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "Tapfiliate",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("X-Api-Key", ""),
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Tapfiliate request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(_ string, input map[string]any) error {
			if strings.Contains(route.path, "{") {
				if _, err := providers.ProviderInputString(input, "affiliate_id"); err != nil {
					return err
				}
			}
			switch req.ActionID {
			case "tapfiliate.create_affiliate":
				for _, key := range []string{"firstname", "lastname", "email"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			case "tapfiliate.create_affiliate_group":
				_, err := providers.ProviderInputString(input, "title")
				return err
			case "tapfiliate.create_click":
				_, err := providers.ProviderInputString(input, "referral_code")
				return err
			case "tapfiliate.create_conversion":
				if input["amount"] == nil && input["commissions"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "create_conversion requires amount or commissions.")
				}
			}
			return nil
		},
		Transform: func(_ string, payload any, headers http.Header, input map[string]any) (any, error) {
			pagination := tapfiliatePagination(headers, input)
			if route.listKey != "" {
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Tapfiliate %s response must be an array.", route.listKey)
				}
				return map[string]any{route.listKey: items, "pagination": pagination}, nil
			}
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tapfiliate %s response must be an object.", route.itemKey)
			}
			if route.itemKey == "click" {
				return map[string]any{"click": map[string]any{"id": providers.ProviderStringValue(record["id"]), "raw": record}}, nil
			}
			return map[string]any{route.itemKey: record}, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range tapfiliateRoutes {
		route := providers.RESTRoute{Method: r.method, Path: r.path, Query: r.query, Body: r.body}
		if strings.Contains(r.path, "{") {
			route.PathParams = map[string]string{"affiliate_id": "affiliate_id"}
		}
		spec.Routes[id] = route
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tapfiliatePagination(headers http.Header, input map[string]any) map[string]any {
	link := ""
	if headers != nil {
		link = headers.Get("Link")
	}
	page := 1
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		page = value
	}
	out := map[string]any{
		"current_page":  page,
		"next_page":     nil,
		"previous_page": nil,
		"first_page":    nil,
		"last_page":     nil,
		"link_header":   link,
	}
	for _, part := range strings.Split(link, ",") {
		segments := strings.Split(part, ";")
		if len(segments) < 2 {
			continue
		}
		start, end := strings.Index(segments[0], "<"), strings.LastIndex(segments[0], ">")
		if start < 0 || end <= start {
			continue
		}
		href := segments[0][start+1 : end]
		for _, parameter := range segments[1:] {
			key, value, found := strings.Cut(strings.TrimSpace(parameter), "=")
			if !found || key != "rel" {
				continue
			}
			rel := strings.Trim(value, `"`)
			parsed, err := url.Parse(href)
			if err != nil {
				continue
			}
			number, err := strconv.Atoi(parsed.Query().Get("page"))
			if err != nil {
				continue
			}
			switch rel {
			case "next":
				out["next_page"] = number
			case "prev":
				out["previous_page"] = number
			case "first":
				out["first_page"] = number
			case "last":
				out["last_page"] = number
			}
		}
	}
	return out
}
