package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// fundzwatchEventTypes are the business event types the API accepts.
var fundzwatchEventTypes = []string{"funding", "acquisition", "hiring", "contract", "product_launch"}

// fundzwatchCohorts maps the public answer-section actions to their feed path
// and response field.
var fundzwatchCohorts = map[string][2]string{
	"fundzwatch.get_funded_and_hiring": {"/v1/funded_hiring", "funded_hiring"},
	"fundzwatch.get_renewal_radar":     {"/v1/renewal_radar", "renewal_radar"},
	"fundzwatch.get_stacked_borrowers": {"/v1/stacked_borrowers", "stacked_borrowers"},
	"fundzwatch.get_benefit_plans":     {"/v1/benefit_plans", "benefit_plans"},
	"fundzwatch.get_money_in_motion":   {"/v1/money_in_motion", "money_in_motion"},
}

// fundzwatchExecutor implements the FundzWatch market and watchlist actions.
type fundzwatchExecutor struct {
	client  *http.Client
	baseURL string
}

func newFundzwatchExecutor() *fundzwatchExecutor {
	return &fundzwatchExecutor{client: http.DefaultClient, baseURL: "https://api.fundz.net"}
}

func (e *fundzwatchExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	apiKey, err := fundzwatchCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	if route, ok := fundzwatchCohorts[req.ActionID]; ok {
		return e.cohort(ctx, apiKey, req.Input, route[0], route[1])
	}

	switch req.ActionID {
	case "fundzwatch.get_lenders":
		return e.lenders(ctx, apiKey, req.Input)
	case "fundzwatch.get_brokers":
		return e.brokers(ctx, apiKey, req.Input)
	case "fundzwatch.get_scored_leads":
		return e.scoredLeads(ctx, apiKey, req.Input)
	case "fundzwatch.get_events":
		return e.events(ctx, apiKey, req.Input)
	case "fundzwatch.get_market_pulse":
		return e.wrapper(ctx, apiKey, "/v1/watch/market/pulse", "pulse")
	case "fundzwatch.get_market_brief":
		return e.wrapper(ctx, apiKey, "/v1/watch/market/brief", "brief")
	case "fundzwatch.get_usage":
		return e.usage(ctx, apiKey)
	case "fundzwatch.get_watchlist":
		return e.watchlist(ctx, apiKey)
	case "fundzwatch.add_to_watchlist":
		return e.addToWatchlist(ctx, apiKey, req.Input)
	case "fundzwatch.get_watchlist_events":
		return e.watchlistEvents(ctx, apiKey, req.Input)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// fundzwatchCredential reads the apiKey field of a connection credential.
func fundzwatchCredential(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	var credential struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The FundzWatch credential must be JSON with apiKey.")
	}
	return strings.TrimSpace(credential.APIKey), nil
}

func (e *fundzwatchExecutor) cohort(ctx context.Context, apiKey string, input map[string]any, path, field string) (any, error) {
	query, err := fundzwatchCohortQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{path: path, query: query})
	if err != nil {
		return nil, err
	}
	companies, err := fundzwatchArray(payload[field], field)
	if err != nil {
		return nil, err
	}
	summary, err := fundzwatchRecord(payload["summary"], "summary")
	if err != nil {
		return nil, err
	}
	meta, err := fundzwatchRecord(payload["meta"], "meta")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{"companies": companies, "summary": summary, "meta": meta}), nil
}

func (e *fundzwatchExecutor) lenders(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	query, err := fundzwatchInputString(input, "query")
	if err != nil {
		return nil, err
	}
	page, err := fundzwatchPage(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{
		path:  "/v1/lenders",
		query: map[string]string{"q": query, "page": page},
	})
	if err != nil {
		return nil, err
	}
	lenders, err := fundzwatchArray(payload["lenders"], "lenders")
	if err != nil {
		return nil, err
	}
	meta, err := fundzwatchRecord(payload["meta"], "meta")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{"lenders": lenders, "meta": meta}), nil
}

func (e *fundzwatchExecutor) brokers(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	query, err := fundzwatchInputString(input, "query")
	if err != nil {
		return nil, err
	}
	state, err := fundzwatchState(input)
	if err != nil {
		return nil, err
	}
	page, err := fundzwatchPage(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{
		path:  "/v1/brokers",
		query: map[string]string{"q": query, "state": state, "page": page},
	})
	if err != nil {
		return nil, err
	}
	brokers, err := fundzwatchArray(payload["brokers"], "brokers")
	if err != nil {
		return nil, err
	}
	meta, err := fundzwatchRecord(payload["meta"], "meta")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{"brokers": brokers, "meta": meta}), nil
}

func (e *fundzwatchExecutor) scoredLeads(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	body := map[string]any{}
	if value, ok, err := fundzwatchNumber(input, "minScore", 0, 100); err != nil {
		return nil, err
	} else if ok {
		body["min_score"] = value
	}
	if value, ok, err := fundzwatchInt(input, "maxResults", 1, 50); err != nil {
		return nil, err
	} else if ok {
		body["max_results"] = value
	}
	if value, err := fundzwatchStringArray(input, "buyingStages", nil); err != nil {
		return nil, err
	} else if value != nil {
		body["buying_stages"] = value
	}
	if value, err := fundzwatchStringArray(input, "industries", nil); err != nil {
		return nil, err
	} else if value != nil {
		body["industries"] = value
	}

	payload, err := e.request(ctx, apiKey, fundzwatchRequest{
		path:          "/v1/watch/signals",
		method:        http.MethodPost,
		body:          body,
		requireAPIKey: true,
	})
	if err != nil {
		return nil, err
	}
	signalsFound, err := fundzwatchInteger(payload["signals_found"], "signals_found")
	if err != nil {
		return nil, err
	}
	signals, err := fundzwatchArray(payload["signals"], "signals")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{"signalsFound": signalsFound, "signals": signals}), nil
}

func (e *fundzwatchExecutor) events(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	query := map[string]string{}
	types, err := fundzwatchStringArray(input, "types", fundzwatchEventTypes)
	if err != nil {
		return nil, err
	}
	if len(types) > 0 {
		query["types"] = strings.Join(types, ",")
	}
	days, ok, err := fundzwatchInt(input, "days", 1, 90)
	if err != nil {
		return nil, err
	}
	if ok {
		query["days"] = strconv.Itoa(days)
	}
	limit, ok, err := fundzwatchInt(input, "limit", 1, 200)
	if err != nil {
		return nil, err
	}
	if ok {
		query["limit"] = strconv.Itoa(limit)
	}
	offset, ok, err := fundzwatchInt(input, "offset", 0, 0)
	if err != nil {
		return nil, err
	}
	if ok {
		query["offset"] = strconv.Itoa(offset)
	}
	if industries, err := fundzwatchStringArray(input, "industries", nil); err != nil {
		return nil, err
	} else if len(industries) > 0 {
		query["industries"] = strings.Join(industries, ",")
	}
	if locations, err := fundzwatchStringArray(input, "locations", nil); err != nil {
		return nil, err
	} else if len(locations) > 0 {
		query["locations"] = strings.Join(locations, ",")
	}

	payload, err := e.request(ctx, apiKey, fundzwatchRequest{path: "/v1/watch/events", query: query, requireAPIKey: true})
	if err != nil {
		return nil, err
	}
	total, err := fundzwatchInteger(payload["total"], "total")
	if err != nil {
		return nil, err
	}
	events, err := fundzwatchArray(payload["events"], "events")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{"total": total, "events": events}), nil
}

func (e *fundzwatchExecutor) wrapper(ctx context.Context, apiKey, path, field string) (any, error) {
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{path: path, requireAPIKey: true})
	if err != nil {
		return nil, err
	}
	value, err := fundzwatchRecord(payload[field], field)
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{field: value}), nil
}

func (e *fundzwatchExecutor) usage(ctx context.Context, apiKey string) (any, error) {
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{path: "/v1/watch/usage", requireAPIKey: true})
	if err != nil {
		return nil, err
	}
	tier, err := fundzwatchRequiredString(payload["tier"], "tier")
	if err != nil {
		return nil, err
	}
	currentPeriod, err := fundzwatchRequiredString(payload["current_period"], "current_period")
	if err != nil {
		return nil, err
	}
	apiCallsUsed, err := fundzwatchInteger(payload["api_calls_used"], "api_calls_used")
	if err != nil {
		return nil, err
	}
	aiScoreCallsUsed, err := fundzwatchInteger(payload["ai_score_calls_used"], "ai_score_calls_used")
	if err != nil {
		return nil, err
	}
	limits, err := fundzwatchRecord(payload["limits"], "limits")
	if err != nil {
		return nil, err
	}
	var lastAPICall any
	if text, ok := payload["last_api_call"].(string); ok && strings.TrimSpace(text) != "" {
		lastAPICall = strings.TrimSpace(text)
	}
	return fundzwatchAttributed(payload, map[string]any{
		"tier":             tier,
		"currentPeriod":    currentPeriod,
		"apiCallsUsed":     apiCallsUsed,
		"aiScoreCallsUsed": aiScoreCallsUsed,
		"limits":           limits,
		"lastApiCall":      lastAPICall,
	}), nil
}

func (e *fundzwatchExecutor) watchlist(ctx context.Context, apiKey string) (any, error) {
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{path: "/v1/watch/watchlist", requireAPIKey: true})
	if err != nil {
		return nil, err
	}
	companies, err := fundzwatchArray(payload["companies"], "companies")
	if err != nil {
		return nil, err
	}
	total, err := fundzwatchInteger(payload["total"], "total")
	if err != nil {
		return nil, err
	}
	limit, err := fundzwatchInteger(payload["limit"], "limit")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{"companies": companies, "total": total, "limit": limit}), nil
}

func (e *fundzwatchExecutor) addToWatchlist(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	domains, err := fundzwatchStringArray(input, "domains", nil)
	if err != nil {
		return nil, err
	}
	if len(domains) == 0 {
		return nil, runtimeErr(ErrInvalidInput, "domains is required.")
	}
	payload, err := e.request(ctx, apiKey, fundzwatchRequest{
		path:          "/v1/watch/watchlist",
		method:        http.MethodPost,
		body:          map[string]any{"domains": domains},
		requireAPIKey: true,
	})
	if err != nil {
		return nil, err
	}
	added, err := fundzwatchInteger(payload["added"], "added")
	if err != nil {
		return nil, err
	}
	alreadyTracked, err := fundzwatchInteger(payload["already_tracked"], "already_tracked")
	if err != nil {
		return nil, err
	}
	notFound, err := fundzwatchInteger(payload["not_found"], "not_found")
	if err != nil {
		return nil, err
	}
	totalTracked, err := fundzwatchInteger(payload["total_tracked"], "total_tracked")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{
		"added":          added,
		"alreadyTracked": alreadyTracked,
		"notFound":       notFound,
		"totalTracked":   totalTracked,
	}), nil
}

func (e *fundzwatchExecutor) watchlistEvents(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	query := map[string]string{}
	if days, ok, err := fundzwatchInt(input, "days", 1, 90); err != nil {
		return nil, err
	} else if ok {
		query["days"] = strconv.Itoa(days)
	}
	if types, err := fundzwatchStringArray(input, "types", fundzwatchEventTypes); err != nil {
		return nil, err
	} else if len(types) > 0 {
		query["types"] = strings.Join(types, ",")
	}

	payload, err := e.request(ctx, apiKey, fundzwatchRequest{
		path:          "/v1/watch/watchlist/events",
		query:         query,
		requireAPIKey: true,
	})
	if err != nil {
		return nil, err
	}
	events, err := fundzwatchArray(payload["events"], "events")
	if err != nil {
		return nil, err
	}
	total, err := fundzwatchInteger(payload["total"], "total")
	if err != nil {
		return nil, err
	}
	trackedCompanies, err := fundzwatchInteger(payload["tracked_companies"], "tracked_companies")
	if err != nil {
		return nil, err
	}
	periodDays, err := fundzwatchInteger(payload["period_days"], "period_days")
	if err != nil {
		return nil, err
	}
	return fundzwatchAttributed(payload, map[string]any{
		"events":           events,
		"total":            total,
		"trackedCompanies": trackedCompanies,
		"periodDays":       periodDays,
	}), nil
}

type fundzwatchRequest struct {
	path          string
	method        string
	query         map[string]string
	body          map[string]any
	requireAPIKey bool
}

func (e *fundzwatchExecutor) request(ctx context.Context, apiKey string, in fundzwatchRequest) (map[string]any, error) {
	if in.requireAPIKey && apiKey == "" {
		return nil, providerStatusError(http.StatusUnauthorized, "Configure a FundzWatch API key for this action.")
	}

	endpoint := e.baseURL + in.path
	if len(in.query) > 0 {
		values := url.Values{}
		for name, value := range in.query {
			if value != "" {
				values.Set(name, value)
			}
		}
		if encoded := values.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
	}

	headers := map[string]string{}
	if apiKey != "" {
		headers["authorization"] = "Bearer " + apiKey
	}
	method := in.method
	if method == "" {
		method = http.MethodGet
	}
	var body any
	if in.body != nil {
		body = in.body
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	value, err := providerJSONValue(raw)
	if err != nil {
		return nil, runtimeErr(ErrProviderRequest, "FundzWatch returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, fundzwatchStatusError(status, value, apiKey != "")
	}
	payload, ok := value.(map[string]any)
	if !ok {
		return nil, fundzwatchInvalidResponse("response must be an object")
	}
	return payload, nil
}

func fundzwatchStatusError(status int, payload any, authenticated bool) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := object[field].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
	}
	if message == "" {
		message = fmt.Sprintf("FundzWatch request failed (%d)", status)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if authenticated {
			status = http.StatusUnauthorized
		} else {
			status = http.StatusBadRequest
		}
	}
	return providerStatusError(status, message)
}

func fundzwatchAttributed(payload, value map[string]any) map[string]any {
	attribution, _ := payload["attribution"].(map[string]any)
	if attribution == nil {
		if meta, ok := payload["meta"].(map[string]any); ok {
			attribution, _ = meta["attribution"].(map[string]any)
		}
	}
	if attribution != nil {
		value["attribution"] = attribution
	}
	return value
}

func fundzwatchInvalidResponse(message string) error {
	return runtimeErr(ErrProviderRequest, "Invalid FundzWatch response: %s", message)
}

func fundzwatchRecord(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, fundzwatchInvalidResponse(field + " must be an object")
	}
	return record, nil
}

func fundzwatchArray(value any, field string) ([]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, fundzwatchInvalidResponse(field + " must be an array of objects")
	}
	for _, item := range list {
		if _, ok := item.(map[string]any); !ok {
			return nil, fundzwatchInvalidResponse(field + " must be an array of objects")
		}
	}
	return list, nil
}

func fundzwatchInteger(value any, field string) (int, error) {
	switch number := value.(type) {
	case float64:
		if !math.IsNaN(number) && !math.IsInf(number, 0) && number == math.Trunc(number) {
			return int(number), nil
		}
	case int:
		return number, nil
	}
	return 0, fundzwatchInvalidResponse(field + " must be an integer")
}

func fundzwatchRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fundzwatchInvalidResponse(field + " is required")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fundzwatchInvalidResponse(field + " is required")
	}
	return text, nil
}

func fundzwatchCohortQuery(input map[string]any) (map[string]string, error) {
	query, err := fundzwatchInputString(input, "query")
	if err != nil {
		return nil, err
	}
	state, err := fundzwatchState(input)
	if err != nil {
		return nil, err
	}
	return map[string]string{"query": query, "state": state}, nil
}

func fundzwatchInputString(input map[string]any, name string) (string, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", runtimeErr(ErrInvalidInput, "%s must be a string.", name)
	}
	return strings.TrimSpace(text), nil
}

func fundzwatchState(input map[string]any) (string, error) {
	state, err := fundzwatchInputString(input, "state")
	if err != nil {
		return "", err
	}
	if state == "" {
		return "", nil
	}
	if len(state) != 2 {
		return "", runtimeErr(ErrInvalidInput, "state must be a two-letter US state code.")
	}
	return strings.ToUpper(state), nil
}

func fundzwatchPage(input map[string]any) (string, error) {
	page, ok, err := providerOptionalInt(input, "page")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	if page < 1 {
		return "", runtimeErr(ErrInvalidInput, "page must be at least 1.")
	}
	return strconv.Itoa(page), nil
}

// fundzwatchInt reads an optional integer and enforces inclusive bounds; a
// zero maximum means the value has no upper bound.
func fundzwatchInt(input map[string]any, name string, minimum, maximum int) (int, bool, error) {
	value, ok, err := providerOptionalInt(input, name)
	if err != nil || !ok {
		return value, ok, err
	}
	if value < minimum || (maximum != 0 && value > maximum) {
		return 0, false, runtimeErr(ErrInvalidInput, "%s is out of range.", name)
	}
	return value, true, nil
}

func fundzwatchNumber(input map[string]any, name string, minimum, maximum float64) (float64, bool, error) {
	value, ok, err := providerOptionalNumber(input, name)
	if err != nil || !ok {
		return value, ok, err
	}
	if value < minimum || value > maximum {
		return 0, false, runtimeErr(ErrInvalidInput, "%s is out of range.", name)
	}
	return value, true, nil
}

// fundzwatchStringArray validates an optional array-of-strings input.
func fundzwatchStringArray(input map[string]any, name string, allowed []string) ([]string, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return nil, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, runtimeErr(ErrInvalidInput, "%s must be an array of strings.", name)
	}
	if len(list) == 0 {
		return nil, runtimeErr(ErrInvalidInput, "%s must contain at least one item.", name)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, runtimeErr(ErrInvalidInput, "%s must be an array of non-empty strings.", name)
		}
		if len(allowed) > 0 && !fundzwatchAllowed(text, allowed) {
			return nil, runtimeErr(ErrInvalidInput, "%s contains an unsupported value: %s.", name, text)
		}
		out = append(out, text)
	}
	return out, nil
}

func fundzwatchAllowed(value string, allowed []string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
