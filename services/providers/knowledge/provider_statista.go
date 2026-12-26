package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const statistaAPIBaseURL = "https://api.statista.ai"

type statistaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStatistaExecutor() *statistaExecutor {
	return &statistaExecutor{client: http.DefaultClient, baseURL: statistaAPIBaseURL}
}

func (e *statistaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Statista", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query := "", url.Values{}
	switch req.ActionID {
	case "statista.search_statistics":
		path = "/v1/search/statistics"
		for _, field := range []string{"q", "date_from", "date_to"} {
			if value := providers.ProviderOptionalString(input, field); value != "" {
				query.Set(field, value)
			}
		}
		for _, field := range []string{"offset", "size"} {
			value, ok, err := providers.ProviderOptionalInt(input, field)
			if err != nil {
				return nil, err
			} else if ok {
				query.Set(field, strconv.Itoa(value))
			}
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "premium"); err != nil {
			return nil, err
		} else if ok {
			query.Set("premium", strconv.FormatBool(value))
		}
	case "statista.get_statistic":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path, query = "/v1/data/statistic", url.Values{"id": {strconv.Itoa(id)}}
	case "statista.search_market_insights_indicators":
		q, err := providers.ProviderInputString(input, "q")
		if err != nil {
			return nil, err
		}
		path, query = "/v1/search/market-insights/indicators", url.Values{"q": {q}}
		if value, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil {
			return nil, err
		} else if ok {
			query.Set("size", strconv.Itoa(value))
		}
	case "statista.search_consumer_insights":
		q, err := providers.ProviderInputString(input, "q")
		if err != nil {
			return nil, err
		}
		path, query = "/v1/search/consumer-insights", url.Values{"q": {q}}
		if value, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil {
			return nil, err
		} else if ok {
			query.Set("size", strconv.Itoa(value))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint,
		Headers: map[string]string{"x-api-key": apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := statistaErrorMessage(raw)
		if message == "" {
			message = "Statista request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Statista response")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "statista.search_statistics":
		items := statistaRecords(record["items"])
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			normalized = append(normalized, statistaStatistic(item))
		}
		took := record["took"]
		if took == nil {
			took = map[string]any{}
		}
		return map[string]any{
			"items": normalized, "totalCount": statistaInt(record["total_count"]), "took": took, "raw": record,
		}, nil
	case "statista.get_statistic":
		return map[string]any{"statistic": statistaStatistic(record)}, nil
	case "statista.search_market_insights_indicators":
		items := statistaRecords(record["items"])
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			normalized = append(normalized, statistaMarketInsight(item))
		}
		return map[string]any{"items": normalized, "totalCount": statistaInt(record["total_count"]), "raw": record}, nil
	default:
		results := statistaRecords(record["results"])
		normalized := make([]any, 0, len(results))
		for _, item := range results {
			normalized = append(normalized, statistaConsumerInsight(item))
		}
		return map[string]any{"results": normalized, "raw": record}, nil
	}
}

func statistaRecords(value any) []map[string]any {
	items, _ := value.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func statistaInt(value any) int {
	number, _ := providers.ProviderInteger(value)
	return number
}

func statistaMap(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return record
}

func statistaStatistic(record map[string]any) map[string]any {
	images := make([]any, 0)
	for _, item := range statistaRecords(record["teaser_image_urls"]) {
		images = append(images, map[string]any{"width": statistaInt(item["width"]), "src": item["src"]})
	}
	return map[string]any{
		"identifier": statistaInt(record["identifier"]), "title": record["title"],
		"subject": record["subject"], "isPremium": record["is_premium"],
		"description": record["description"], "link": record["link"], "date": record["date"],
		"platform": record["platform"], "teaserImageUrls": images,
		"rankingScore": record["ranking_score"], "chart": statistaMap(record["chart"]), "raw": record,
	}
}

func statistaMarketInsight(record map[string]any) map[string]any {
	return map[string]any{
		"identifier": record["identifier"], "title": record["title"], "subject": record["subject"],
		"description": record["description"], "link": record["link"], "updatedAt": record["updated_at"],
		"industries":       statistaRecords(record["industries"]),
		"coveredTimeframe": record["covered_timeframe"], "coveredGeos": record["covered_geos"],
		"marketType": record["market_type"], "marketTypeDescription": record["market_type_description"],
		"raw": record,
	}
}

func statistaConsumerInsight(record map[string]any) map[string]any {
	answers := make([]any, 0)
	for _, item := range statistaRecords(record["answers_subset"]) {
		answers = append(answers, map[string]any{
			"answerId": item["answer_id"], "label": item["label"],
			"order": statistaInt(item["order"]), "code": statistaInt(item["code"]), "raw": item,
		})
	}
	return map[string]any{
		"questionId": record["question_id"], "indicator": record["indicator"], "label": record["label"],
		"questionType": record["question_type"], "metadata": statistaMap(record["metadata"]),
		"answersSubset": answers, "totalAnswers": statistaInt(record["total_answers"]), "raw": record,
	}
}

func statistaErrorMessage(raw []byte) string {
	if text := providers.ProviderJSONErrorMessage(raw, "message", "error"); text != "" {
		return text
	}
	record, err := providers.ProviderJSONObject(raw, "Statista error")
	if err != nil {
		return ""
	}
	errors, _ := record["errors"].([]any)
	for _, item := range errors {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"message", "detail", "title"} {
			if text, ok := entry[key].(string); ok && text != "" {
				return text
			}
		}
	}
	return ""
}
