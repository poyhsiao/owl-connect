package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const recruiteeAPIBaseURL = "https://api.recruitee.com"

type recruiteeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRecruiteeExecutor() *recruiteeExecutor {
	return &recruiteeExecutor{client: http.DefaultClient, baseURL: recruiteeAPIBaseURL}
}

type recruiteeCredential struct {
	APIKey    string `json:"apiKey"`
	CompanyID string `json:"companyId"`
}

func (e *recruiteeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential recruiteeCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.CompanyID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Recruitee Connection credential needs an apiKey and companyId.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	companyPrefix := "/c/" + providers.JSEncode(strings.TrimSpace(credential.CompanyID))
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method, path := http.MethodGet, companyPrefix
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "recruitee.list_offers":
		path += "/offers"
	case "recruitee.get_offer":
		id, err := providers.ProviderInputString(input, "offerId")
		if err != nil {
			return nil, err
		}
		path += "/offers/" + providers.JSEncode(strings.TrimSpace(id))
	case "recruitee.search_candidates":
		path += "/search/new/candidates"
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(value))
		}
		if value := providers.ProviderOptionalString(input, "sortBy"); value != "" {
			query.Set("sort_by", value)
		}
		if filters, ok := input["filters"]; ok && filters != nil {
			encoded, err := json.Marshal(filters)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters is not JSON serializable.")
			}
			query.Set("filters_json", string(encoded))
		}
	case "recruitee.create_candidate":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		candidate := map[string]any{"name": strings.TrimSpace(name)}
		for inputKey, bodyKey := range map[string]string{"emails": "emails", "phones": "phones", "socialLinks": "social_links", "links": "links", "sources": "sources"} {
			if value, ok := input[inputKey]; ok && value != nil {
				candidate[bodyKey] = value
			}
		}
		for inputKey, bodyKey := range map[string]string{"coverLetter": "cover_letter", "remoteCvUrl": "remote_cv_url"} {
			if value := providers.ProviderOptionalString(input, inputKey); value != "" {
				candidate[bodyKey] = value
			}
		}
		body = map[string]any{"candidate": candidate}
		for inputKey, bodyKey := range map[string]string{"offers": "offers", "offerId": "offer_id"} {
			if value, ok := input[inputKey]; ok && value != nil {
				body.(map[string]any)[bodyKey] = value
			}
		}
		method, path = http.MethodPost, companyPrefix+"/candidates"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": "Bearer " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Recruitee"), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recruitee returned an invalid payload.")
	}
	switch req.ActionID {
	case "recruitee.list_offers":
		items, _ := record["offers"].([]any)
		return map[string]any{"offers": items, "raw": record}, nil
	case "recruitee.get_offer":
		object, ok := record["offer"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recruitee offer response is missing data.")
		}
		return map[string]any{"offer": object, "raw": record}, nil
	case "recruitee.search_candidates":
		hits, _ := record["hits"].([]any)
		total, _, _ := providers.ProviderOptionalNumber(record, "total")
		return map[string]any{"candidates": hits, "total": total, "aggregations": record["aggregations"], "raw": record}, nil
	default:
		object, ok := record["candidate"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recruitee candidate response is missing data.")
		}
		references, _ := record["references"].([]any)
		if references == nil {
			references = []any{}
		}
		return map[string]any{"candidate": object, "references": references, "raw": record}, nil
	}
}
