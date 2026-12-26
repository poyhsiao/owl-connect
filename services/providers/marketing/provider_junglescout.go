package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const junglescoutDefaultBaseURL = "https://developer.junglescout.com/api/"

type junglescoutEndpoint struct {
	method   string
	path     string
	bodyType string
}

var junglescoutEndpoints = map[string]junglescoutEndpoint{
	"get_keywords_by_asin":         {http.MethodPost, "keywords/keywords_by_asin_query", "keywords_by_asin_query"},
	"get_keywords_by_keyword":      {http.MethodPost, "keywords/keywords_by_keyword_query", "keywords_by_keyword_query"},
	"get_historical_search_volume": {http.MethodGet, "keywords/historical_search_volume", ""},
	"search_products":              {http.MethodPost, "product_database_query", "product_database_query"},
	"get_sales_estimates":          {http.MethodGet, "sales_estimates_query", ""},
	"get_share_of_voice":           {http.MethodGet, "share_of_voice", ""},
}

var junglescoutKeywordRanges = [][2]string{
	{"min_monthly_search_volume_exact", "max_monthly_search_volume_exact"},
	{"min_monthly_search_volume_broad", "max_monthly_search_volume_broad"},
	{"min_word_count", "max_word_count"},
	{"min_organic_product_count", "max_organic_product_count"},
}

var junglescoutProductRanges = [][2]string{
	{"min_price", "max_price"}, {"min_net", "max_net"}, {"min_rank", "max_rank"},
	{"min_sales", "max_sales"}, {"min_revenue", "max_revenue"}, {"min_reviews", "max_reviews"},
	{"min_rating", "max_rating"}, {"min_weight", "max_weight"}, {"min_sellers", "max_sellers"},
	{"min_lqs", "max_lqs"}, {"min_updated_at", "max_updated_at"},
}

// JunglescoutExecutor implements the Jungle Scout JSON:API actions.
type JunglescoutExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJunglescoutExecutor() *JunglescoutExecutor {
	return &JunglescoutExecutor{Client: http.DefaultClient, BaseURL: junglescoutDefaultBaseURL}
}

func (e *JunglescoutExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return junglescoutDefaultBaseURL
	}
	base := strings.TrimRight(e.BaseURL, "/")
	return base + "/"
}

func (e *JunglescoutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Jungle Scout")
	if err != nil {
		return nil, err
	}
	var credential struct {
		KeyName string `json:"keyName"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jungle Scout Connection credential must be JSON with an apiKey and keyName.")
	}
	keyName := strings.TrimSpace(credential.KeyName)
	if keyName == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Jungle Scout Connection credential needs a keyName.")
	}

	action := strings.TrimPrefix(req.ActionID, "junglescout.")
	endpoint, ok := junglescoutEndpoints[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	values := make(map[string]any, len(req.Input))
	for k, v := range req.Input {
		values[k] = v
	}
	if err := junglescoutValidate(action, values); err != nil {
		return nil, err
	}

	target := e.baseURL() + endpoint.path
	if endpoint.method == http.MethodGet {
		target += "?" + junglescoutQuery(values).Encode()
	} else {
		target += "?" + junglescoutQuery(junglescoutQueryFields(values)).Encode()
	}
	headers := map[string]string{
		"Authorization": keyName + ":" + apiKey,
		"accept":        "application/vnd.junglescout.v1+json",
		"content-type":  "application/vnd.api+json",
		"x-api-type":    "junglescout",
	}
	call := providers.ProviderCall{Method: endpoint.method, URL: target, Headers: headers}
	if endpoint.bodyType != "" {
		call.Body = map[string]any{
			"data": map[string]any{
				"type":       endpoint.bodyType,
				"attributes": junglescoutAttributes(values),
			},
		}
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, junglescoutRedact(err, apiKey, keyName+":"+apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, junglescoutRedact(err, apiKey, keyName+":"+apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, junglescoutRedact(providers.ProviderStatusError(status, junglescoutErrorMessage(payload)), apiKey, keyName+":"+apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jungle Scout returned an invalid JSON:API response.")
	}
	if _, ok := record["data"]; !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jungle Scout returned an invalid JSON:API response.")
	}
	return record, nil
}

func junglescoutValidate(action string, values map[string]any) error {
	switch action {
	case "get_keywords_by_asin":
		items, ok := values["asins"].([]any)
		if !ok || len(items) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "asins must be a non-empty array.")
		}
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			asin, err := junglescoutASIN(item, false)
			if err != nil {
				return err
			}
			normalized = append(normalized, asin)
		}
		values["asins"] = normalized
		return junglescoutRanges(values, junglescoutKeywordRanges)
	case "get_keywords_by_keyword":
		text, err := junglescoutRequiredString(values["search_terms"], "search_terms")
		if err != nil {
			return err
		}
		values["search_terms"] = text
		if categories, ok := values["categories"].([]any); ok {
			for i, item := range categories {
				text, err := junglescoutRequiredString(item, "categories")
				if err != nil {
					return err
				}
				categories[i] = text
			}
		}
		return junglescoutRanges(values, junglescoutKeywordRanges)
	case "get_historical_search_volume":
		text, err := junglescoutRequiredString(values["keyword"], "keyword")
		if err != nil {
			return err
		}
		values["keyword"] = text
		if err := junglescoutDateRange(values, 366); err != nil {
			return err
		}
	case "search_products":
		if err := junglescoutRanges(values, junglescoutProductRanges); err != nil {
			return err
		}
		for _, key := range []string{"min_updated_at", "max_updated_at"} {
			if value, ok := values[key]; ok {
				text, err := junglescoutRequiredString(value, key)
				if err != nil {
					return err
				}
				if !junglescoutISODate(text) {
					return contract.Errorf(contract.ErrInvalidInput, "%s must use YYYY-MM-DD format.", key)
				}
			}
		}
	case "get_sales_estimates":
		asin, err := junglescoutASIN(values["asin"], true)
		if err != nil {
			return err
		}
		values["asin"] = asin
		if err := junglescoutDateRange(values, 0); err != nil {
			return err
		}
		endDate, _ := values["end_date"].(string)
		if endDate >= time.Now().UTC().Format("2006-01-02") {
			return contract.Errorf(contract.ErrInvalidInput, "end_date must be before the current date.")
		}
	case "get_share_of_voice":
		text, err := junglescoutRequiredString(values["keyword"], "keyword")
		if err != nil {
			return err
		}
		values["keyword"] = text
	}
	return nil
}

func junglescoutRequiredString(value any, field string) (string, error) {
	text, _ := value.(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	return text, nil
}

func junglescoutASIN(value any, salesEstimate bool) (string, error) {
	text, err := junglescoutRequiredString(value, "asin")
	if err != nil {
		return "", err
	}
	asin := strings.ToUpper(text)
	if len(asin) != 10 || !junglescoutASCIIAlnum(asin) {
		return "", contract.Errorf(contract.ErrInvalidInput, "ASIN must contain 10 ASCII letters or digits.")
	}
	if salesEstimate && !strings.HasPrefix(asin, "B") && !junglescoutASCIIDigits(asin[:9]) {
		return "", contract.Errorf(contract.ErrInvalidInput, "ASIN must use the format accepted by Jungle Scout sales estimates.")
	}
	return asin, nil
}

func junglescoutASCIIAlnum(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

func junglescoutASCIIDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func junglescoutISODate(value string) bool {
	if len(value) != 10 || value[4] != '-' || value[7] != '-' {
		return false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func junglescoutDateRange(values map[string]any, maxDays int) error {
	start, err := junglescoutRequiredString(values["start_date"], "start_date")
	if err != nil {
		return err
	}
	end, err := junglescoutRequiredString(values["end_date"], "end_date")
	if err != nil {
		return err
	}
	if !junglescoutISODate(start) || !junglescoutISODate(end) {
		return contract.Errorf(contract.ErrInvalidInput, "start_date and end_date must use YYYY-MM-DD format.")
	}
	if start > end {
		return contract.Errorf(contract.ErrInvalidInput, "start_date must not be greater than end_date.")
	}
	if maxDays > 0 {
		startTime, _ := time.Parse("2006-01-02", start)
		endTime, _ := time.Parse("2006-01-02", end)
		if endTime.Sub(startTime) > time.Duration(maxDays)*24*time.Hour {
			return contract.Errorf(contract.ErrInvalidInput, "start_date and end_date must be no more than %d days apart.", maxDays)
		}
	}
	return nil
}

func junglescoutRanges(values map[string]any, ranges [][2]string) error {
	for _, pair := range ranges {
		min, minOK := junglescoutComparable(values[pair[0]])
		max, maxOK := junglescoutComparable(values[pair[1]])
		if minOK && maxOK && min > max {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be greater than %s.", pair[0], pair[1])
		}
	}
	return nil
}

func junglescoutComparable(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	}
	return "", false
}

func junglescoutQueryFields(values map[string]any) map[string]any {
	query := map[string]any{}
	for _, key := range []string{"marketplace", "sort", "collapse_by_parent", "page_size", "cursor"} {
		if value, ok := values[key]; ok {
			query[key] = value
		}
	}
	return query
}

func junglescoutQuery(values map[string]any) url.Values {
	query := url.Values{}
	for key, value := range values {
		var text string
		switch typed := value.(type) {
		case string:
			text = typed
		case float64:
			text = strconv.FormatFloat(typed, 'f', -1, 64)
		case int:
			text = strconv.Itoa(typed)
		case bool:
			text = strconv.FormatBool(typed)
		default:
			continue
		}
		switch key {
		case "page_size":
			key = "page[size]"
		case "cursor":
			key = "page[cursor]"
		}
		query.Set(key, text)
	}
	return query
}

func junglescoutAttributes(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		if _, excluded := junglescoutQueryFields(values)[key]; excluded {
			continue
		}
		out[key] = value
	}
	return out
}

func junglescoutErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"detail", "title", "code"} {
				if text, ok := first[key].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}

func junglescoutRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}
	return err
}
