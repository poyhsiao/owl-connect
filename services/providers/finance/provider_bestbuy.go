package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bestbuyAPIOrigin = "https://api.bestbuy.com"

// bestbuyExecutor implements the Best Buy Products API reads.
type bestbuyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBestbuyExecutor() *bestbuyExecutor {
	return &bestbuyExecutor{client: http.DefaultClient, baseURL: bestbuyAPIOrigin}
}

func (e *bestbuyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bestbuy.get_categories", "bestbuy.get_category_details", "bestbuy.get_products",
		"bestbuy.get_product_details", "bestbuy.get_reviews", "bestbuy.get_review_details",
		"bestbuy.get_stores", "bestbuy.get_store_details":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Best Buy", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bestbuy.get_categories":
		clauses, err := bestbuyCategoryClauses(req.Input)
		if err != nil {
			return nil, err
		}

		return e.get(ctx, auth, secret, bestbuyCollectionPath("categories", clauses), bestbuyListQuery(req.Input))
	case "bestbuy.get_category_details":
		id, err := bestbuyRequiredValue(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, secret, bestbuyCollectionPath("categories", []string{"id=" + id}),
			bestbuyDetailsQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return bestbuyFirstItem(payload, "categories", "category "+id)
	case "bestbuy.get_products":
		clauses, err := bestbuyProductClauses(req.Input)
		if err != nil {
			return nil, err
		}

		return e.get(ctx, auth, secret, bestbuyCollectionPath("products", clauses), bestbuyListQuery(req.Input))
	case "bestbuy.get_product_details":
		sku, err := bestbuyRequiredValue(req.Input, "sku")
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, secret, bestbuyCollectionPath("products", []string{"sku=" + sku}),
			bestbuyDetailsQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return bestbuyFirstItem(payload, "products", "product "+sku)
	case "bestbuy.get_reviews":
		if err := bestbuyValidateReviewRange(req.Input); err != nil {
			return nil, err
		}
		clauses, err := bestbuyReviewClauses(req.Input)
		if err != nil {
			return nil, err
		}

		return e.get(ctx, auth, secret, bestbuyCollectionPath("reviews", clauses), bestbuyListQuery(req.Input))
	case "bestbuy.get_review_details":
		id, err := bestbuyRequiredValue(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, secret, bestbuyCollectionPath("reviews", []string{"id=" + id}),
			bestbuyDetailsQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return bestbuyFirstItem(payload, "reviews", "review "+id)
	case "bestbuy.get_stores":
		clauses, err := bestbuyStoreClauses(req.Input)
		if err != nil {
			return nil, err
		}

		return e.get(ctx, auth, secret, bestbuyCollectionPath("stores", clauses), bestbuyListQuery(req.Input))
	default:
		storeID, err := bestbuyRequiredValue(req.Input, "storeId")
		if err != nil {
			return nil, err
		}
		payload, err := e.get(ctx, auth, secret, bestbuyCollectionPath("stores", []string{"storeId=" + storeID}),
			bestbuyDetailsQuery(req.Input))
		if err != nil {
			return nil, err
		}

		return bestbuyFirstItem(payload, "stores", "store "+storeID)
	}
}

func (e *bestbuyExecutor) get(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, path string,
	query url.Values,
) (map[string]any, error) {
	base, err := url.Parse(e.baseURL)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Best Buy base URL is invalid.")
	}
	base.Path = strings.TrimRight(base.Path, "/") + path
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("format", "json")
	base.RawQuery = query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    base.String(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, bestbuyErrorMessage(raw, status)), secret)
	}

	payload, err := providers.ProviderJSONObject(raw, "Best Buy")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return payload, nil
}

func bestbuyCollectionPath(resource string, clauses []string) string {
	filtered := make([]string, 0, len(clauses))
	for _, clause := range clauses {
		if clause != "" {
			filtered = append(filtered, clause)
		}
	}
	path := "/v1/" + resource
	if len(filtered) > 0 {
		path += "(" + strings.Join(filtered, "&") + ")"
	}

	return path
}

func bestbuyListQuery(input map[string]any) url.Values {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
		query.Set("pageSize", strconv.Itoa(pageSize))
	}
	if show := providers.ProviderOptionalString(input, "show"); show != "" {
		query.Set("show", show)
	}
	if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
		query.Set("sort", sort)
	}

	return query
}

func bestbuyDetailsQuery(input map[string]any) url.Values {
	query := url.Values{"pageSize": {"1"}}
	if show := providers.ProviderOptionalString(input, "show"); show != "" {
		query.Set("show", show)
	}

	return query
}

func bestbuyCategoryClauses(input map[string]any) ([]string, error) {
	clauses := []string{}
	if id := providers.ProviderOptionalString(input, "id"); id != "" {
		clauses = append(clauses, bestbuyPipeEqualsClause("id", id))
	}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		clause, err := bestbuyPipeTextClause("name", name)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}

	return clauses, nil
}

func bestbuyProductClauses(input map[string]any) ([]string, error) {
	clauses := []string{}
	if value, ok := input["sku"]; ok && value != nil {
		clauses = append(clauses, "sku="+bestbuyScalarString(value))
	}
	if upc := providers.ProviderOptionalString(input, "upc"); upc != "" {
		clauses = append(clauses, "upc="+upc)
	}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		clause, err := bestbuyTextOrRawClause("name", name)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}
	if salePrice := providers.ProviderOptionalString(input, "salePrice"); salePrice != "" {
		clauses = append(clauses, bestbuyComparatorOrRawClause("salePrice", salePrice))
	}
	categoryPathID := providers.ProviderOptionalString(input, "categoryPathId")
	if categoryPathID == "" {
		categoryPathID = providers.ProviderOptionalString(input, "categoryPath.id")
	}
	if categoryPathID != "" {
		clauses = append(clauses, "categoryPath.id="+categoryPathID)
	}

	return clauses, nil
}

func bestbuyReviewClauses(input map[string]any) ([]string, error) {
	clauses := []string{}
	if value, ok := input["sku"]; ok && value != nil {
		clauses = append(clauses, "sku="+bestbuyScalarString(value))
	}
	if reviewer := providers.ProviderOptionalString(input, "reviewer"); reviewer != "" {
		clause, err := bestbuyTextOrRawClause("reviewer", reviewer)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}
	if minScore, ok, err := providers.ProviderOptionalInt(input, "minScore"); err == nil && ok {
		clauses = append(clauses, fmt.Sprintf("rating>=%d", minScore))
	}
	if maxScore, ok, err := providers.ProviderOptionalInt(input, "maxScore"); err == nil && ok {
		clauses = append(clauses, fmt.Sprintf("rating<=%d", maxScore))
	}

	return clauses, nil
}

func bestbuyStoreClauses(input map[string]any) ([]string, error) {
	clauses := []string{}
	if geo, ok := input["geo"].(map[string]any); ok {
		lat, ok := bestbuyNumber(geo["lat"])
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "geo.lat must be a number")
		}
		long, ok := bestbuyNumber(geo["long"])
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "geo.long must be a number")
		}
		radius := 10
		if value, ok := bestbuyInt(geo["radius"]); ok {
			radius = value
		}
		clauses = append(clauses, fmt.Sprintf("area(%s,%s,%d)", bestbuyNumberString(lat), bestbuyNumberString(long), radius))
	}
	if city := providers.ProviderOptionalString(input, "city"); city != "" {
		clause, err := bestbuyTextOrRawClause("city", city)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}
	region := providers.ProviderOptionalString(input, "region")
	if region == "" {
		region = providers.ProviderOptionalString(input, "state")
	}
	if region != "" {
		clause, err := bestbuyTextOrRawClause("region", region)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}
	if value, ok := input["storeId"]; ok && value != nil {
		clauses = append(clauses, "storeId="+bestbuyScalarString(value))
	}
	if storeType := providers.ProviderOptionalString(input, "storeType"); storeType != "" {
		clause, err := bestbuyTextOrRawClause("storeType", storeType)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}
	if postalCode := providers.ProviderOptionalString(input, "postalCode"); postalCode != "" {
		clauses = append(clauses, "postalCode="+postalCode)
	}
	if services := providers.ProviderOptionalString(input, "services"); services != "" {
		clause, err := bestbuyTextOrRawClause("services", services)
		if err != nil {
			return nil, err
		}
		clauses = append(clauses, clause)
	}

	return clauses, nil
}

func bestbuyValidateReviewRange(input map[string]any) error {
	minScore, hasMin, err := providers.ProviderOptionalInt(input, "minScore")
	if err != nil {
		return err
	}
	maxScore, hasMax, err := providers.ProviderOptionalInt(input, "maxScore")
	if err != nil {
		return err
	}
	if hasMin && hasMax && minScore > maxScore {
		return contract.Errorf(contract.ErrInvalidInput, "minScore must be less than or equal to maxScore")
	}

	return nil
}

func bestbuyPipeEqualsClause(field, value string) string {
	if bestbuyStartsWithClause(field, value) {
		return value
	}
	parts := bestbuyPipeParts(value)
	if len(parts) <= 1 {
		return field + "=" + value
	}
	clauses := make([]string, 0, len(parts))
	for _, part := range parts {
		clauses = append(clauses, field+"="+part)
	}

	return strings.Join(clauses, "|")
}

func bestbuyPipeTextClause(field, value string) (string, error) {
	if bestbuyStartsWithClause(field, value) {
		return value, nil
	}
	parts := bestbuyPipeParts(value)
	if len(parts) <= 1 {
		return bestbuyTextOrRawClause(field, value)
	}
	clauses := make([]string, 0, len(parts))
	for _, part := range parts {
		clause, err := bestbuyTextOrRawClause(field, part)
		if err != nil {
			return "", err
		}
		clauses = append(clauses, clause)
	}

	return strings.Join(clauses, "|"), nil
}

func bestbuyPipeParts(value string) []string {
	raw := strings.Split(value, "|")
	parts := make([]string, 0, len(raw))
	for _, part := range raw {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}

	return parts
}

func bestbuyTextOrRawClause(field, value string) (string, error) {
	if bestbuyStartsWithClause(field, value) {
		return value, nil
	}
	quoted, err := bestbuyQuote(value)
	if err != nil {
		return "", err
	}

	return field + "=" + quoted, nil
}

func bestbuyComparatorOrRawClause(field, value string) string {
	if bestbuyStartsWithClause(field, value) {
		return value
	}
	trimmed := strings.TrimSpace(value)
	for _, prefix := range []string{">=", "<=", "!=", ">", "<", "="} {
		if strings.HasPrefix(trimmed, prefix) {
			return field + trimmed
		}
	}

	return field + "=" + value
}

func bestbuyStartsWithClause(field, value string) bool {
	trimmed := strings.TrimSpace(value)

	return strings.HasPrefix(trimmed, field+"=") || strings.HasPrefix(trimmed, field+">") ||
		strings.HasPrefix(trimmed, field+"<") || strings.HasPrefix(trimmed, field+"!")
}

// bestbuyQuote mirrors the reference quoting: an already quoted value must be a
// valid JSON string, otherwise it is quoted as-is.
func bestbuyQuote(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		var parsed string
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "Best Buy filter value contains invalid quoted text")
		}

		return trimmed, nil
	}
	encoded, err := json.Marshal(trimmed)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "Best Buy filter value is invalid")
	}

	return string(encoded), nil
}

func bestbuyFirstItem(payload map[string]any, collectionKey, label string) (any, error) {
	items, _ := payload[collectionKey].([]any)
	if len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s was not found", label)
	}
	first, ok := items[0].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bestbuy %s item is invalid", collectionKey)
	}

	return first, nil
}

func bestbuyRequiredValue(input map[string]any, name string) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}
	text := bestbuyScalarString(value)
	if strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}

	return text, nil
}

// bestbuyScalarString renders a SKU or store id the way the reference does,
// including integer inputs that arrive as int in Go tests and float64 from JSON.
func bestbuyScalarString(value any) string {
	if integer, ok := value.(int); ok {
		return strconv.Itoa(integer)
	}

	return providers.ProviderStringValue(value)
}

func bestbuyNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	default:
		return 0, false
	}
}

func bestbuyInt(value any) (int, bool) {
	number, ok := bestbuyNumber(value)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}

func bestbuyNumberString(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func bestbuyErrorMessage(raw []byte, status int) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		if message, ok := payload["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := payload["error"].(string); ok && message != "" {
			return message
		}
		if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
			if message, ok := errors[0].(string); ok {
				return message
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return fmt.Sprintf("bestbuy request failed with %d", status)
}
