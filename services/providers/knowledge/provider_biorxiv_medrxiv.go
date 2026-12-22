package knowledge

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// biorxivMedrxivExecutor implements the bioRxiv and medRxiv API actions.
type biorxivMedrxivExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBiorxivMedrxivExecutor() *biorxivMedrxivExecutor {
	return &biorxivMedrxivExecutor{client: http.DefaultClient, baseURL: "https://api.biorxiv.org"}
}

func (e *biorxivMedrxivExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "biorxiv_medrxiv.list_preprints":
		return e.listPreprints(ctx, req.Input)
	case "biorxiv_medrxiv.get_preprint":
		return e.getPreprint(ctx, req.Input)
	case "biorxiv_medrxiv.list_published_articles":
		return e.listPublishedArticles(ctx, req.Input)
	case "biorxiv_medrxiv.list_publisher_articles":
		return e.listPublisherArticles(ctx, req.Input)
	case "biorxiv_medrxiv.get_content_statistics":
		return e.getContentStatistics(ctx, req.Input)
	case "biorxiv_medrxiv.get_usage_statistics":
		return e.getUsageStatistics(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *biorxivMedrxivExecutor) listPreprints(ctx context.Context, input map[string]any) (any, error) {
	server, err := biorxivServer(input)
	if err != nil {
		return nil, err
	}
	dateRange, err := biorxivDateRange(input)
	if err != nil {
		return nil, err
	}
	cursor, err := biorxivCursor(input)
	if err != nil {
		return nil, err
	}
	category, err := biorxivOptionalNonEmptyString(input, "category")
	if err != nil {
		return nil, err
	}

	path := "details/" + server + "/" + dateRange + "/" + strconv.Itoa(cursor) + "/json"
	if category != "" {
		path += "?" + url.Values{"category": {category}}.Encode()
	}
	payload, err := e.request(ctx, path)
	if err != nil {
		return nil, err
	}
	preprints := biorxivCollection(payload)
	out := biorxivPage(payload, len(preprints))
	out["preprints"] = preprints

	return out, nil
}

func (e *biorxivMedrxivExecutor) getPreprint(ctx context.Context, input map[string]any) (any, error) {
	server, err := biorxivServer(input)
	if err != nil {
		return nil, err
	}
	doi, err := providers.ProviderInputString(input, "doi")
	if err != nil {
		return nil, err
	}
	encodedDOI, err := biorxivDOI(doi)
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, "details/"+server+"/"+encodedDOI+"/na/json")
	if err != nil {
		return nil, err
	}
	preprints := biorxivCollection(payload)

	return map[string]any{"found": len(preprints) > 0, "preprints": preprints}, nil
}

func (e *biorxivMedrxivExecutor) listPublishedArticles(ctx context.Context, input map[string]any) (any, error) {
	dateRange, err := biorxivDateRange(input)
	if err != nil {
		return nil, err
	}
	cursor, err := biorxivCursor(input)
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, "pub/"+dateRange+"/"+strconv.Itoa(cursor)+"/json")
	if err != nil {
		return nil, err
	}
	publications := biorxivCollection(payload)
	out := biorxivPage(payload, len(publications))
	out["publications"] = publications

	return out, nil
}

func (e *biorxivMedrxivExecutor) listPublisherArticles(ctx context.Context, input map[string]any) (any, error) {
	dateRange, err := biorxivDateRange(input)
	if err != nil {
		return nil, err
	}
	cursor, err := biorxivCursor(input)
	if err != nil {
		return nil, err
	}
	prefix, err := providers.ProviderInputString(input, "publisherPrefix")
	if err != nil {
		return nil, err
	}
	encodedPrefix, err := biorxivPathSegment(prefix)
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, "publisher/"+encodedPrefix+"/"+dateRange+"/"+strconv.Itoa(cursor))
	if err != nil {
		return nil, err
	}
	publications := biorxivCollection(payload)
	out := biorxivPage(payload, len(publications))
	out["publications"] = publications

	return out, nil
}

func (e *biorxivMedrxivExecutor) getContentStatistics(ctx context.Context, input map[string]any) (any, error) {
	interval, err := biorxivInterval(input)
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, "sum/"+interval+"/json")
	if err != nil {
		return nil, err
	}
	statistics, err := biorxivStatistics(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"statistics": statistics}, nil
}

func (e *biorxivMedrxivExecutor) getUsageStatistics(ctx context.Context, input map[string]any) (any, error) {
	server, err := biorxivServer(input)
	if err != nil {
		return nil, err
	}
	interval, err := biorxivInterval(input)
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, "usage/"+interval+"/"+server+"/json")
	if err != nil {
		return nil, err
	}
	statistics, err := biorxivStatistics(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"statistics": statistics}, nil
}

func (e *biorxivMedrxivExecutor) request(ctx context.Context, path string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/" + path})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := fmt.Sprintf("bioRxiv API request failed with status %d.", status)
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(status, message)
		}

		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}

	payload, err := providers.ProviderJSONObject(raw, "bioRxiv API")
	if err != nil {
		return nil, err
	}
	if message := biorxivMessage(payload["messages"]); message != nil {
		if statusText, ok := message["status"].(string); ok {
			switch statusText {
			case "ok", "no posts found", "no articles found":
			default:
				return nil, providers.ProviderStatusError(http.StatusBadRequest, statusText)
			}
		}
	}

	return payload, nil
}

func biorxivServer(input map[string]any) (string, error) {
	server, err := providers.ProviderInputString(input, "server")
	if err != nil {
		return "", err
	}
	if server != "biorxiv" && server != "medrxiv" {
		return "", contract.Errorf(contract.ErrInvalidInput, "server must be biorxiv or medrxiv.")
	}

	return server, nil
}

func biorxivInterval(input map[string]any) (string, error) {
	interval, err := providers.ProviderInputString(input, "interval")
	if err != nil {
		return "", err
	}
	switch interval {
	case "monthly":
		return "m", nil
	case "yearly":
		return "y", nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "interval must be monthly or yearly.")
	}
}

func biorxivDateRange(input map[string]any) (string, error) {
	start, err := providers.ProviderInputString(input, "startDate")
	if err != nil {
		return "", err
	}
	end, err := providers.ProviderInputString(input, "endDate")
	if err != nil {
		return "", err
	}
	startSegment, err := biorxivPathSegment(start)
	if err != nil {
		return "", err
	}
	endSegment, err := biorxivPathSegment(end)
	if err != nil {
		return "", err
	}

	return startSegment + "/" + endSegment, nil
}

func biorxivCursor(input map[string]any) (int, error) {
	cursor, ok, err := providers.ProviderOptionalInt(input, "cursor")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	if cursor < 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "cursor must be zero or greater.")
	}

	return cursor, nil
}

func biorxivOptionalNonEmptyString(input map[string]any, name string) (string, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return text, nil
}

func biorxivPathSegment(value string) (string, error) {
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "path segments cannot be . or ..")
	}

	return url.PathEscape(value), nil
}

func biorxivDOI(doi string) (string, error) {
	segments := strings.Split(doi, "/")
	if len(segments) < 2 {
		return "", contract.Errorf(contract.ErrInvalidInput, "doi must include a prefix and suffix.")
	}
	encoded := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "doi must include a prefix and suffix.")
		}
		encodedSegment, err := biorxivPathSegment(segment)
		if err != nil {
			return "", err
		}
		encoded = append(encoded, encodedSegment)
	}

	return strings.Join(encoded, "/"), nil
}

func biorxivCollection(payload map[string]any) []any {
	if items, ok := payload["collection"].([]any); ok {
		return items
	}

	return []any{}
}

func biorxivStatistics(payload map[string]any) ([]any, error) {
	keys := make([]string, 0, len(payload))
	for key := range payload {
		if key != "messages" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		if rows, ok := payload[key].([]any); ok {
			return rows, nil
		}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "bioRxiv API statistics are missing.")
}

func biorxivPage(payload map[string]any, fallbackCount int) map[string]any {
	page := map[string]any{"cursor": 0, "count": fallbackCount, "total": nil}
	message := biorxivMessage(payload["messages"])
	if message == nil {
		return page
	}
	if number, ok := biorxivNumber(message["cursor"]); ok {
		page["cursor"] = int(number)
	}
	if number, ok := biorxivNumber(message["count"]); ok {
		page["count"] = int(number)
	}
	if number, ok := biorxivNumber(message["total"]); ok {
		page["total"] = int(number)
	}

	return page
}

func biorxivMessage(value any) map[string]any {
	switch messages := value.(type) {
	case []any:
		if len(messages) == 0 {
			return nil
		}
		message, _ := messages[0].(map[string]any)
		return message
	case map[string]any:
		return messages
	default:
		return nil
	}
}

func biorxivNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, false
		}

		return number, true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return 0, false
		}

		return parsed, true
	default:
		return 0, false
	}
}
