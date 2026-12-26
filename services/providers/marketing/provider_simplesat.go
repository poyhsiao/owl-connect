package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const simplesatAPIBaseURL = "https://api.simplesat.io"

type simplesatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSimplesatExecutor() *simplesatExecutor {
	return &simplesatExecutor{client: http.DefaultClient, baseURL: simplesatAPIBaseURL}
}

type simplesatFieldMap struct {
	input, target string
}

var (
	simplesatPageQuery    = []simplesatFieldMap{{"page", "page"}, {"pageSize", "page_size"}}
	simplesatCustomerBody = []simplesatFieldMap{
		{"externalId", "external_id"}, {"email", "email"}, {"name", "name"}, {"company", "company"},
		{"language", "language"}, {"tags", "tags"}, {"customAttributes", "custom_attributes"},
	}
)

func (e *simplesatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Simplesat")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	var query url.Values
	var body map[string]any
	var transform func(map[string]any) (any, error)

	switch req.ActionID {
	case "simplesat.list_surveys":
		path = "/api/v1/surveys"
		query = simplesatQuery(input, simplesatPageQuery)
		transform = simplesatPaginated("surveys")
	case "simplesat.list_questions":
		path = "/api/v1/questions"
		query = simplesatQuery(input, append(append([]simplesatFieldMap{}, simplesatPageQuery...),
			simplesatFieldMap{"surveyId", "survey_id"}, simplesatFieldMap{"metric", "metric"}))
		transform = simplesatPaginated("questions")
	case "simplesat.search_responses":
		method, path = http.MethodPost, "/api/v1/responses/search"
		query = simplesatQuery(input, simplesatPageQuery)
		body = simplesatPick(input, []simplesatFieldMap{
			{"startDate", "start_date"}, {"endDate", "end_date"},
			{"createdStartDate", "created_start_date"}, {"createdEndDate", "created_end_date"},
			{"modifiedStartDate", "modified_start_date"}, {"modifiedEndDate", "modified_end_date"},
			{"operator", "operator"}, {"filters", "filters"},
		})
		transform = simplesatPaginated("responses")
	case "simplesat.get_response":
		id, err := providers.ProviderInputString(input, "responseId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/responses/" + providers.JSEncode(id)
	case "simplesat.list_customers":
		path = "/api/v1/customers"
		query = simplesatQuery(input, append(append([]simplesatFieldMap{}, simplesatPageQuery...),
			simplesatFieldMap{"createdAfter", "created_after"}, simplesatFieldMap{"createdBefore", "created_before"},
			simplesatFieldMap{"modifiedAfter", "modified_after"}, simplesatFieldMap{"modifiedBefore", "modified_before"},
			simplesatFieldMap{"subscribed", "subscribed"}))
		transform = simplesatPaginated("customers")
	case "simplesat.get_customer":
		id, err := providers.ProviderInputString(input, "customerId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/customers/" + providers.JSEncode(id)
	case "simplesat.create_or_update_customer":
		method, path = http.MethodPost, "/api/v1/customers"
		body = simplesatPick(input, simplesatCustomerBody)
	case "simplesat.send_survey_email":
		token, err := providers.ProviderInputString(input, "surveyToken")
		if err != nil {
			return nil, err
		}
		customer, ok, err := providers.ProviderObject(input, "customer")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "customer must be an object.")
		}
		method, path = http.MethodPost, "/api/v1/surveys/"+providers.JSEncode(token)+"/email"
		body = map[string]any{"customer": simplesatPick(customer, []simplesatFieldMap{
			{"id", "id"}, {"email", "email"}, {"name", "name"}, {"company", "company"},
			{"language", "language"}, {"customAttributes", "custom_attributes"},
		})}
		if teamMember, ok, err := providers.ProviderOptionalObject(input, "teamMember"); err != nil {
			return nil, err
		} else if ok {
			body["team_member"] = simplesatPick(teamMember, []simplesatFieldMap{
				{"id", "id"}, {"email", "email"}, {"name", "name"}, {"customAttributes", "custom_attributes"},
			})
		}
		if ticket, ok, err := providers.ProviderOptionalObject(input, "ticket"); err != nil {
			return nil, err
		} else if ok {
			body["ticket"] = simplesatPick(ticket, []simplesatFieldMap{
				{"id", "id"}, {"subject", "subject"}, {"customAttributes", "custom_attributes"},
			})
		}
		transform = simplesatDetail
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":            "application/json",
		"x-simplesat-token": secret,
		"user-agent":        providers.ProviderUserAgent,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Simplesat")
	}
	payload, err := providers.ProviderJSONObject(raw, "Simplesat")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if transform == nil {
		return payload, nil
	}
	out, err := transform(payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func simplesatQuery(input map[string]any, fields []simplesatFieldMap) url.Values {
	query := url.Values{}
	for _, field := range fields {
		value := input[field.input]
		if value == nil || value == "" {
			continue
		}
		query.Set(field.target, providers.ProviderStringValue(value))
	}
	return query
}

func simplesatPick(input map[string]any, fields []simplesatFieldMap) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		if value, ok := input[field.input]; ok && value != nil {
			out[field.target] = value
		}
	}
	return out
}

func simplesatPaginated(key string) func(map[string]any) (any, error) {
	return func(payload map[string]any) (any, error) {
		items, ok := payload[key].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Simplesat %s response is invalid.", key)
		}
		count, ok := payload["count"].(float64)
		if !ok || count != float64(int(count)) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Simplesat count is invalid.")
		}
		return map[string]any{
			"next":     payload["next"],
			"previous": payload["previous"],
			"count":    count,
			key:        items,
		}, nil
	}
}

func simplesatDetail(payload map[string]any) (any, error) {
	detail, _ := payload["detail"].(string)
	if detail == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Simplesat detail is invalid.")
	}
	return map[string]any{"detail": detail}, nil
}
