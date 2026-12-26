package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const crunchbaseDefaultBaseURL = "https://api.crunchbase.com/v4"

type crunchbaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCrunchbaseExecutor() *crunchbaseExecutor {
	return &crunchbaseExecutor{client: http.DefaultClient, baseURL: crunchbaseDefaultBaseURL}
}

func (e *crunchbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method := http.MethodGet
	path := ""
	query := url.Values{}
	body := map[string]any{}
	switch req.ActionID {
	case "crunchbase.autocomplete_entities":
		q, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		query.Set("query", q)
		crunchbaseQueryList(query, "collection_ids", req.Input["collectionIds"])
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", fmt.Sprint(value))
		}
		path = "/data/autocompletes"
	case "crunchbase.get_organization", "crunchbase.get_acquisition":
		entityID, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		if err := crunchbaseSegment(entityID); err != nil {
			return nil, err
		}
		resource := "organizations"
		if req.ActionID == "crunchbase.get_acquisition" {
			resource = "acquisitions"
		}
		path = "/data/entities/" + resource + "/" + providers.JSEncode(entityID)
		crunchbaseQueryList(query, "field_ids", req.Input["fieldIds"])
		crunchbaseQueryList(query, "card_ids", req.Input["cardIds"])
	case "crunchbase.search_organizations":
		method = http.MethodPost
		path = "/data/searches/organizations"
		body = crunchbaseSearchBody(req.Input)
	case "crunchbase.search_acquisitions":
		method = http.MethodPost
		path = "/data/searches/acquisitions"
		if err := crunchbaseSingleCursor(req.Input); err != nil {
			return nil, err
		}
		body = crunchbaseSearchBody(req.Input)
	case "crunchbase.get_organization_acquisitions", "crunchbase.get_organization_ipos":
		organizationID, err := providers.ProviderInputString(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		if err := crunchbaseSingleCursor(req.Input); err != nil {
			return nil, err
		}
		if err := crunchbaseSegment(organizationID); err != nil {
			return nil, err
		}
		cardID := "ipos"
		if req.ActionID == "crunchbase.get_organization_acquisitions" {
			relationship, err := providers.ProviderInputString(req.Input, "relationship")
			if err != nil {
				return nil, err
			}
			if relationship != "acquiree" && relationship != "acquirer" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "relationship must be acquiree or acquirer.")
			}
			cardID = relationship + "_acquisitions"
		}
		path = "/data/entities/organizations/" + providers.JSEncode(organizationID) + "/cards/" + cardID
		crunchbaseQueryList(query, "card_field_ids", req.Input["cardFieldIds"])
		if after, ok := req.Input["afterId"].(string); ok && after != "" {
			query.Set("after_id", after)
		}
		if before, ok := req.Input["beforeId"].(string); ok && before != "" {
			query.Set("before_id", before)
		}
		if order, ok := req.Input["order"].(string); ok && order != "" {
			if order != "asc" && order != "desc" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "order must be asc or desc.")
			}
			query.Set("order", order)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", fmt.Sprint(limit))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Crunchbase", providers.APIKeyHeader("X-cb-user-key", ""))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path + crunchbaseQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if method == http.MethodPost {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(crunchbaseErrorMessage(payload, status), secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase response must be an object")
	}

	switch req.ActionID {
	case "crunchbase.autocomplete_entities":
		entities, ok := record["entities"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase returned invalid autocomplete entities")
		}
		return map[string]any{"entities": entities, "raw": record}, nil
	case "crunchbase.get_organization":
		return map[string]any{"organization": record, "raw": record}, nil
	case "crunchbase.get_acquisition":
		return map[string]any{"acquisition": record, "raw": record}, nil
	case "crunchbase.search_organizations", "crunchbase.search_acquisitions":
		count, ok := record["count"].(float64)
		if !ok || count != float64(int(count)) {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase returned invalid search count")
		}
		entities, ok := record["entities"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase returned invalid search entities")
		}
		return map[string]any{"count": count, "entities": entities, "raw": record}, nil
	default:
		cards, ok := record["cards"].(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase returned invalid organization cards")
		}
		cardID := "ipos"
		if req.ActionID == "crunchbase.get_organization_acquisitions" {
			if req.Input["relationship"] == "acquirer" {
				cardID = "acquirer_acquisitions"
			} else {
				cardID = "acquiree_acquisitions"
			}
		}
		items, ok := cards[cardID].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Crunchbase returned invalid "+cardID+" card")
		}
		field := "ipos"
		if cardID != "ipos" {
			field = "acquisitions"
		}
		return map[string]any{field: items, "raw": record}, nil
	}
}

func crunchbaseSegment(value string) error {
	if value == "." || value == ".." {
		return contract.Errorf(contract.ErrInvalidInput, "entity identifier cannot be a dot segment")
	}
	return nil
}

func crunchbaseQueryList(query url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, providers.ProviderStringValue(item))
	}
	query.Set(name, strings.Join(values, ","))
}

func crunchbaseQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func crunchbaseSearchBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, key := range []string{"field_ids", "query", "order"} {
		if items, ok := input[key].([]any); ok {
			body[key] = items
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		body["limit"] = value
	}
	if after, ok := input["afterId"].(string); ok && after != "" {
		body["after_id"] = after
	}
	if before, ok := input["beforeId"].(string); ok && before != "" {
		body["before_id"] = before
	}
	return body
}

func crunchbaseSingleCursor(input map[string]any) error {
	if input["afterId"] != nil && input["beforeId"] != nil {
		return contract.Errorf(contract.ErrInvalidInput, "afterId and beforeId cannot be used together")
	}
	return nil
}

func crunchbaseErrorMessage(payload any, status int) string {
	if items, ok := payload.([]any); ok && len(items) > 0 {
		if record, ok := items[0].(map[string]any); ok {
			if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "value"} {
			if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	return fmt.Sprintf("Crunchbase request failed with %d", status)
}
