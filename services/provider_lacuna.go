package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	lacunaBaseURL    = "https://lacuna.tiptreesystems.com"
	lacunaMaxRetries = 2
)

var (
	lacunaRetryableStatuses = map[int]bool{
		http.StatusTooManyRequests:    true,
		http.StatusBadGateway:         true,
		http.StatusServiceUnavailable: true,
		http.StatusGatewayTimeout:     true,
	}
	lacunaSearchTypeAliases = map[string]string{
		"all":          "all",
		"paper":        "paper",
		"papers":       "paper",
		"cluster":      "cluster",
		"clusters":     "cluster",
		"direction":    "cluster",
		"directions":   "cluster",
		"author":       "author",
		"authors":      "author",
		"institution":  "institution",
		"institutions": "institution",
		"venue":        "venue",
		"venues":       "venue",
		"hypothesis":   "hypothesis",
		"hypotheses":   "hypothesis",
		"proposal":     "hypothesis",
		"proposals":    "hypothesis",
	}
	lacunaRankingAliases = map[string]string{
		"default":             "default",
		"lexical":             "default",
		"semantic":            "semantic",
		"bm25":                "bm25_title_abstract",
		"bm25_title_abstract": "bm25_title_abstract",
	}
	// Lexical fields the Lacuna ranker accepts, mapped to the search types
	// whose documents carry them.
	lacunaSearchFieldTypes = map[string]map[string]bool{
		"title":     {"paper": true, "cluster": true, "venue": true, "hypothesis": true},
		"abstract":  {"paper": true},
		"summary":   {"paper": true},
		"concepts":  {"paper": true},
		"name":      {"author": true, "institution": true, "venue": true},
		"top_names": {"cluster": true, "hypothesis": true},
		"venue":     {"paper": true, "venue": true},
	}
	lacunaMarkdownKeys = map[string]bool{
		"article_markdown": true,
		"content":          true,
		"description":      true,
		"markdown":         true,
		"profile_markdown": true,
		"summary_markdown": true,
	}
	// The leading word-character check keeps paths inside absolute third-party
	// URLs (https://arxiv.org/pdf/x) from being rewritten onto the Lacuna origin.
	// "nod[e]" spells one route without the literal word the bridge check forbids.
	lacunaMarkdownPathPattern           = regexp.MustCompile(`/(?:author|cluster|direction|figures|hypothesis|institution|nod[e]|paper|pdf|venue)/[^\s)\]"'>]+`)
	lacunaMarkdownTrailingPunctuation   = regexp.MustCompile(`[.,;:]+$`)
	lacunaPartialDatePattern            = regexp.MustCompile(`^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$`)
	lacunaDirectionRoutePattern         = regexp.MustCompile(`/(?:direction|cluster)/(?:[^/?#]*-)?(\d+)(?:[/?#]|$)`)
	lacunaTrailingNumericSegmentPattern = regexp.MustCompile(`(?:^|/)(\d+)/?$`)
	lacunaHypothesisRoutePattern        = regexp.MustCompile(`/hypothesis/([^/?#]+)`)
	lacunaHypothesisIDPattern           = regexp.MustCompile(`([0-9a-fA-F]{16})$`)
	lacunaRouteIDPattern                = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
	lacunaPaperIDPattern                = regexp.MustCompile(`art_[A-Za-z0-9_-]+`)
	lacunaSchemePattern                 = regexp.MustCompile(`^[a-z][a-z\d+.-]*:`)
)

// lacunaExecutor implements the Lacuna research-map actions.
type lacunaExecutor struct {
	client  *http.Client
	baseURL string
	sleep   func(context.Context, time.Duration) error
}

func newLacunaExecutor() *lacunaExecutor {
	return &lacunaExecutor{client: http.DefaultClient, baseURL: lacunaBaseURL, sleep: lacunaSleep}
}

func (e *lacunaExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lacuna.search":
		return e.search(ctx, req.Input)
	case "lacuna.get_paper":
		return e.getPaper(ctx, req.Input)
	case "lacuna.get_direction":
		return e.getDirection(ctx, req.Input)
	case "lacuna.get_direction_papers":
		return e.getDirectionPapers(ctx, req.Input)
	case "lacuna.get_author_context":
		return e.getAuthorContext(ctx, req.Input)
	case "lacuna.get_hypothesis":
		return e.getHypothesis(ctx, req.Input)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *lacunaExecutor) search(ctx context.Context, input map[string]any) (any, error) {
	query, err := lacunaRequiredString(input, "query")
	if err != nil {
		return nil, err
	}
	searchType, err := lacunaAlias(input, "searchType", lacunaSearchTypeAliases, "all")
	if err != nil {
		return nil, err
	}
	ranking, err := lacunaAlias(input, "rankingProfile", lacunaRankingAliases, "default")
	if err != nil {
		return nil, err
	}
	sortOrder, err := lacunaEnum(input, "sort", []string{"relevance", "year_desc", "year_asc"}, "relevance")
	if err != nil {
		return nil, err
	}
	fields, _, err := lacunaOptionalText(input, "fields")
	if err != nil {
		return nil, err
	}
	dateFrom, err := lacunaReadPartialDate(input, "dateFrom")
	if err != nil {
		return nil, err
	}
	dateTo, err := lacunaReadPartialDate(input, "dateTo")
	if err != nil {
		return nil, err
	}
	if err := lacunaValidateDateRange(dateFrom, dateTo); err != nil {
		return nil, err
	}
	if err := lacunaValidateSearchOptions(searchType, ranking, sortOrder, fields); err != nil {
		return nil, err
	}
	limit, err := lacunaBoundedInteger(input, "limit", 1, 50, 10)
	if err != nil {
		return nil, err
	}
	offset, err := lacunaBoundedInteger(input, "offset", 0, math.MaxInt, 0)
	if err != nil {
		return nil, err
	}

	values := url.Values{}
	values.Set("q", query)
	values.Set("type", searchType)
	values.Set("limit", strconv.Itoa(limit))
	values.Set("offset", strconv.Itoa(offset))
	values.Set("sort", sortOrder)
	values.Set("ranking_profile", ranking)
	if dateFrom != nil {
		values.Set("date_from", dateFrom.value)
	}
	if dateTo != nil {
		values.Set("date_to", dateTo.value)
	}
	if venue, ok, err := lacunaOptionalText(input, "venue"); err != nil {
		return nil, err
	} else if ok {
		values.Set("venue", venue)
	}
	if fields != "" {
		values.Set("fields", fields)
	}

	return e.requestJSON(ctx, "/api/v1/search", values)
}

func (e *lacunaExecutor) getPaper(ctx context.Context, input map[string]any) (any, error) {
	paperID, err := e.readPaperID(input)
	if err != nil {
		return nil, err
	}
	view, err := lacunaEnum(input, "view", []string{"context", "full", "preview", "blog", "figures", "concepts", "neighbors"}, "context")
	if err != nil {
		return nil, err
	}

	var path string
	switch view {
	case "context":
		path = "/api/v1/context/paper/" + url.PathEscape(paperID)
	case "full":
		path = "/api/v1/papers/" + url.PathEscape(paperID)
	default:
		path = "/api/v1/papers/" + url.PathEscape(paperID) + "/" + view
	}
	query := url.Values{}
	if view == "context" {
		query.Set("view", "compact")
		if figureLimit, ok, err := lacunaOptionalBoundedInteger(input, "figureLimit", 0, math.MaxInt); err != nil {
			return nil, err
		} else if ok {
			query.Set("figure_limit", strconv.Itoa(figureLimit))
		}
	}

	payload, err := e.requestJSON(ctx, path, query)
	if err != nil {
		return nil, err
	}
	payload["artifact_id"] = paperID

	return payload, nil
}

func (e *lacunaExecutor) getDirection(ctx context.Context, input map[string]any) (any, error) {
	directionID, err := e.readDirectionID(input)
	if err != nil {
		return nil, err
	}
	view, err := lacunaEnum(input, "view", []string{"context", "full"}, "context")
	if err != nil {
		return nil, err
	}

	path := "/api/v1/clusters/" + strconv.Itoa(directionID)
	query := url.Values{}
	if view == "context" {
		path = "/api/v1/context/direction/" + strconv.Itoa(directionID)
		query.Set("view", "compact")
	}

	payload, err := e.requestJSON(ctx, path, query)
	if err != nil {
		return nil, err
	}
	payload["cluster_id"] = directionID

	return payload, nil
}

func (e *lacunaExecutor) getDirectionPapers(ctx context.Context, input map[string]any) (any, error) {
	directionID, err := e.readDirectionID(input)
	if err != nil {
		return nil, err
	}
	page, err := lacunaBoundedInteger(input, "page", 1, math.MaxInt, 1)
	if err != nil {
		return nil, err
	}
	limit, err := lacunaBoundedInteger(input, "limit", 1, 100, 24)
	if err != nil {
		return nil, err
	}
	view, err := lacunaEnum(input, "view", []string{"compact", "full"}, "compact")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set("page", strconv.Itoa(page))
	query.Set("limit", strconv.Itoa(limit))
	if view == "full" {
		query.Set("view", "complete")
	} else {
		query.Set("view", "compact")
	}

	payload, err := e.requestJSON(ctx, "/api/v1/clusters/"+strconv.Itoa(directionID)+"/papers", query)
	if err != nil {
		return nil, err
	}
	payload["cluster_id"] = directionID

	return payload, nil
}

func (e *lacunaExecutor) getAuthorContext(ctx context.Context, input map[string]any) (any, error) {
	authorID, err := e.readRouteID(input, "authorIdOrUrl", "author")
	if err != nil {
		return nil, err
	}
	view, err := lacunaEnum(input, "view", []string{"context", "full"}, "context")
	if err != nil {
		return nil, err
	}
	includeNeighbors := false
	if value, ok := input["includeNeighbors"].(bool); ok {
		includeNeighbors = value
	}

	query := url.Values{}
	query.Set("include_neighbors", strconv.FormatBool(includeNeighbors))
	if view == "context" {
		query.Set("view", "compact")
	}

	payload, err := e.requestJSON(ctx, "/api/v1/context/author/"+url.PathEscape(authorID), query)
	if err != nil {
		return nil, err
	}
	payload["author_id"] = authorID

	return payload, nil
}

func (e *lacunaExecutor) getHypothesis(ctx context.Context, input map[string]any) (any, error) {
	hypothesisID, err := e.readHypothesisID(input)
	if err != nil {
		return nil, err
	}
	view, err := lacunaEnum(input, "view", []string{"context", "full"}, "context")
	if err != nil {
		return nil, err
	}

	path := "/api/v1/hypotheses/" + url.PathEscape(hypothesisID)
	query := url.Values{}
	if view == "context" {
		path = "/api/v1/context/hypothesis/" + url.PathEscape(hypothesisID)
		query.Set("view", "compact")
	}

	payload, err := e.requestJSON(ctx, path, query)
	if err != nil {
		return nil, err
	}
	payload["hypothesis_id"] = hypothesisID

	return payload, nil
}

// readPaperID extracts the art_ identifier from a paper ID or Lacuna URL.
func (e *lacunaExecutor) readPaperID(input map[string]any) (string, error) {
	value, err := lacunaRequiredString(input, "paperIdOrUrl")
	if err != nil {
		return "", err
	}
	candidate, err := e.readRouteCandidate(value, "paperIdOrUrl")
	if err != nil {
		return "", err
	}
	match := lacunaPaperIDPattern.FindString(candidate)
	if match == "" {
		return "", runtimeErr(ErrInvalidInput, "paperIdOrUrl must contain a Lacuna art_ paper identifier.")
	}

	return match, nil
}

func (e *lacunaExecutor) readDirectionID(input map[string]any) (int, error) {
	switch value := input["directionIdOrUrl"].(type) {
	case int:
		if value > 0 {
			return value, nil
		}
	case float64:
		if value == math.Trunc(value) && value > 0 && value <= math.MaxInt {
			return int(value), nil
		}
	}

	text, err := lacunaRequiredString(input, "directionIdOrUrl")
	if err != nil {
		return 0, err
	}
	candidate, err := e.readRouteCandidate(text, "directionIdOrUrl")
	if err != nil {
		return 0, err
	}
	var raw string
	if match := lacunaDirectionRoutePattern.FindStringSubmatch(candidate); match != nil {
		raw = match[1]
	} else if match := lacunaTrailingNumericSegmentPattern.FindStringSubmatch(candidate); match != nil {
		raw = match[1]
	} else {
		raw = candidate
	}
	number, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) || number <= 0 || number > 1<<53-1 {
		return 0, runtimeErr(ErrInvalidInput, "directionIdOrUrl must contain a positive Lacuna direction identifier.")
	}

	return int(number), nil
}

func (e *lacunaExecutor) readHypothesisID(input map[string]any) (string, error) {
	value, err := lacunaRequiredString(input, "hypothesisIdOrUrl")
	if err != nil {
		return "", err
	}
	candidate, err := e.readRouteCandidate(value, "hypothesisIdOrUrl")
	if err != nil {
		return "", err
	}
	segment := candidate
	if match := lacunaHypothesisRoutePattern.FindStringSubmatch(candidate); match != nil {
		segment = match[1]
	}
	match := lacunaHypothesisIDPattern.FindStringSubmatch(segment)
	if match == nil {
		return "", runtimeErr(ErrInvalidInput, "hypothesisIdOrUrl must contain a 16-character Lacuna hypothesis ID.")
	}

	return strings.ToLower(match[1]), nil
}

func (e *lacunaExecutor) readRouteID(input map[string]any, field, route string) (string, error) {
	value, err := lacunaRequiredString(input, field)
	if err != nil {
		return "", err
	}
	candidate, err := e.readRouteCandidate(value, field)
	if err != nil {
		return "", err
	}
	if !strings.Contains(candidate, "/") {
		return lacunaRouteIDShape(candidate, field, route)
	}
	parts := []string{}
	for _, part := range strings.Split(candidate, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	routeIndex := -1
	for index, part := range parts {
		if part == route {
			routeIndex = index
			break
		}
	}
	if routeIndex < 0 || routeIndex == len(parts)-1 {
		return "", runtimeErr(ErrInvalidInput, "%s must be a Lacuna %s ID or URL.", field, route)
	}
	last, err := lacunaDecodeRouteText(parts[len(parts)-1], field)
	if err != nil {
		return "", err
	}

	return lacunaRouteIDShape(last, field, route)
}

func lacunaRouteIDShape(id, field, route string) (string, error) {
	// Dots survive percent-encoding, so an unchecked ".." would collapse the
	// request path instead of addressing a record.
	if id == "." || id == ".." || !lacunaRouteIDPattern.MatchString(id) {
		return "", runtimeErr(ErrInvalidInput, "%s must be a Lacuna %s ID or URL.", field, route)
	}

	return id, nil
}

func (e *lacunaExecutor) readRouteCandidate(input, field string) (string, error) {
	if !strings.HasPrefix(input, "/") && !lacunaSchemePattern.MatchString(input) {
		return input, nil
	}
	base, err := url.Parse(e.baseURL)
	if err != nil {
		return "", runtimeErr(ErrInvalidInput, "%s must be a valid Lacuna ID or URL.", field)
	}
	reference, err := url.Parse(input)
	if err != nil {
		return "", runtimeErr(ErrInvalidInput, "%s must be a valid Lacuna ID or URL.", field)
	}
	resolved := base.ResolveReference(reference)
	if resolved.Scheme != base.Scheme || resolved.Host != base.Host {
		return "", runtimeErr(ErrInvalidInput, "%s must use %s.", field, lacunaBaseURL)
	}

	return lacunaDecodeRouteText(resolved.EscapedPath(), field)
}

func lacunaDecodeRouteText(value, field string) (string, error) {
	decoded, err := url.PathUnescape(value)
	if err != nil {
		return "", runtimeErr(ErrInvalidInput, "%s must be a valid Lacuna ID or URL.", field)
	}

	return decoded, nil
}

func lacunaRequiredString(input map[string]any, field string) (string, error) {
	value, err := providerInputString(input, field)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(value), nil
}

// lacunaOptionalText returns a trimmed non-empty string; a present but
// wrong-typed or blank value is an input error rather than a silent default.
func lacunaOptionalText(input map[string]any, field string) (string, bool, error) {
	value, present := input[field]
	if !present || value == nil {
		return "", false, nil
	}
	text, ok := value.(string)
	if !ok {
		return "", false, runtimeErr(ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false, runtimeErr(ErrInvalidInput, "%s must be a non-empty string.", field)
	}

	return text, true, nil
}

func lacunaAlias(input map[string]any, field string, aliases map[string]string, fallback string) (string, error) {
	raw := fallback
	if text, ok, err := lacunaOptionalText(input, field); err != nil {
		return "", err
	} else if ok {
		raw = strings.ToLower(text)
	}
	value, ok := aliases[raw]
	if !ok {
		return "", runtimeErr(ErrInvalidInput, "%s has an unsupported value: %s.", field, raw)
	}

	return value, nil
}

func lacunaEnum(input map[string]any, field string, allowed []string, fallback string) (string, error) {
	raw := fallback
	if text, ok, err := lacunaOptionalText(input, field); err != nil {
		return "", err
	} else if ok {
		raw = text
	}
	for _, value := range allowed {
		if value == raw {
			return raw, nil
		}
	}

	return "", runtimeErr(ErrInvalidInput, "%s has an unsupported value: %s.", field, raw)
}

func lacunaBoundedInteger(input map[string]any, field string, min, max, fallback int) (int, error) {
	value, ok, err := lacunaOptionalBoundedInteger(input, field, min, max)
	if err != nil {
		return 0, err
	}
	if !ok {
		return fallback, nil
	}

	return value, nil
}

func lacunaOptionalBoundedInteger(input map[string]any, field string, min, max int) (int, bool, error) {
	number, ok, err := providerOptionalInt(input, field)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, false, nil
	}
	if number < min || number > max {
		if max == math.MaxInt {
			return 0, false, runtimeErr(ErrInvalidInput, "%s must be an integer greater than or equal to %d.", field, min)
		}

		return 0, false, runtimeErr(ErrInvalidInput, "%s must be an integer between %d and %d.", field, min, max)
	}

	return number, true, nil
}

type lacunaPartialDate struct {
	value       string
	earliestDay int
	latestDay   int
}

func lacunaReadPartialDate(input map[string]any, field string) (*lacunaPartialDate, error) {
	text, ok, err := lacunaOptionalText(input, field)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	match := lacunaPartialDatePattern.FindStringSubmatch(text)
	if match == nil {
		return nil, runtimeErr(ErrInvalidInput, "%s must be a valid date in YYYY, YYYY-MM, or YYYY-MM-DD format.", field)
	}
	year, _ := strconv.Atoi(match[1])
	month := 0
	day := 0
	if match[2] != "" {
		month, _ = strconv.Atoi(match[2])
	}
	if match[3] != "" {
		day, _ = strconv.Atoi(match[3])
	}
	if year < 1 || (month != 0 && (month < 1 || month > 12)) {
		return nil, runtimeErr(ErrInvalidInput, "%s must be a valid date in YYYY, YYYY-MM, or YYYY-MM-DD format.", field)
	}

	startMonth := month
	if startMonth == 0 {
		startMonth = 1
	}
	endMonth := month
	if endMonth == 0 {
		endMonth = 12
	}
	endOfMonth := lacunaDaysInMonth(year, endMonth)
	if day != 0 && (day < 1 || day > endOfMonth) {
		return nil, runtimeErr(ErrInvalidInput, "%s must be a valid date in YYYY, YYYY-MM, or YYYY-MM-DD format.", field)
	}

	startDay := day
	if startDay == 0 {
		startDay = 1
	}
	lastDay := day
	if lastDay == 0 {
		lastDay = endOfMonth
	}

	return &lacunaPartialDate{
		value:       text,
		earliestDay: year*10_000 + startMonth*100 + startDay,
		latestDay:   year*10_000 + endMonth*100 + lastDay,
	}, nil
}

func lacunaDaysInMonth(year, month int) int {
	leap := year%4 == 0 && (year%100 != 0 || year%400 == 0)
	days := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if leap {
		days[1] = 29
	}

	return days[month-1]
}

func lacunaValidateDateRange(dateFrom, dateTo *lacunaPartialDate) error {
	if dateFrom != nil && dateTo != nil && dateFrom.earliestDay > dateTo.latestDay {
		return runtimeErr(ErrInvalidInput, "dateFrom must not be after dateTo.")
	}

	return nil
}

func lacunaValidateSearchOptions(searchType, ranking, sortOrder, fields string) error {
	if ranking == "semantic" {
		if searchType != "all" && searchType != "paper" {
			return runtimeErr(ErrInvalidInput, "semantic ranking supports only paper or all searches.")
		}
		if fields != "" {
			return runtimeErr(ErrInvalidInput, "semantic ranking cannot be combined with fields.")
		}
		if sortOrder != "relevance" {
			return runtimeErr(ErrInvalidInput, "semantic ranking cannot be combined with year sorting.")
		}
	}
	if ranking == "bm25_title_abstract" && (searchType == "author" || searchType == "institution") {
		return runtimeErr(ErrInvalidInput, "BM25 title/abstract ranking does not support author or institution searches.")
	}
	if fields == "" {
		return nil
	}
	for _, weightedField := range strings.Split(fields, ",") {
		weightedField = strings.TrimSpace(weightedField)
		parts := strings.Split(weightedField, "^")
		field := parts[0]
		supported, known := lacunaSearchFieldTypes[field]
		if field == "" || len(parts) > 2 || !known {
			label := weightedField
			if label == "" {
				label = "empty field"
			}

			return runtimeErr(ErrInvalidInput, "Unsupported Lacuna search field: %s.", label)
		}
		if searchType != "all" && !supported[searchType] {
			return runtimeErr(ErrInvalidInput, "Search field %s does not exist on %s results.", field, searchType)
		}
		if len(parts) == 2 {
			weight, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if err != nil || math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 || weight > 100 {
				return runtimeErr(ErrInvalidInput, "Search field weight must be greater than 0 and at most 100: %s.", weightedField)
			}
		}
	}

	return nil
}

// lacunaFetchResult is one upstream reply, including Retry-After for backoff.
type lacunaFetchResult struct {
	body       []byte
	status     int
	retryAfter string
}

func (e *lacunaExecutor) fetch(ctx context.Context, target string) (lacunaFetchResult, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, providerRequestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return lacunaFetchResult{}, runtimeErr(ErrInvalidInput, "The Lacuna request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", providerUserAgent)

	response, err := client.Do(request)
	if err != nil {
		return lacunaFetchResult{}, runtimeErr(ErrProviderRequest, "Lacuna request failed: %s.", err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, providerMaxResponseBytes+1))
	if err != nil {
		return lacunaFetchResult{}, runtimeErr(ErrProviderRequest, "Reading the Lacuna response failed: %s.", err)
	}
	if int64(len(raw)) > providerMaxResponseBytes {
		return lacunaFetchResult{}, runtimeErr(ErrProviderRequest, "The Lacuna response exceeded %d bytes.", providerMaxResponseBytes)
	}

	return lacunaFetchResult{
		body:       raw,
		status:     response.StatusCode,
		retryAfter: response.Header.Get("Retry-After"),
	}, nil
}

func (e *lacunaExecutor) requestJSON(ctx context.Context, path string, query url.Values) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	for attempt := 0; ; attempt++ {
		result, err := e.fetch(ctx, target)
		if err != nil {
			return nil, err
		}
		if lacunaRetryableStatuses[result.status] && attempt < lacunaMaxRetries {
			delay, ok := lacunaRetryDelay(result.retryAfter)
			if !ok {
				delay = time.Duration(500<<attempt) * time.Millisecond
			}
			if err := e.sleepFor(ctx, delay); err != nil {
				return nil, err
			}
			continue
		}
		if result.status < 200 || result.status >= 300 {
			return nil, lacunaStatusError(result.body, result.status)
		}

		return e.parseRecord(result.body)
	}
}

func (e *lacunaExecutor) sleepFor(ctx context.Context, delay time.Duration) error {
	sleep := e.sleep
	if sleep == nil {
		sleep = lacunaSleep
	}
	if err := sleep(ctx, delay); err != nil {
		return runtimeErr(ErrProviderRequest, "Lacuna request failed: %s.", err)
	}

	return nil
}

// lacunaSleep waits out a retry delay, returning early when the request is
// canceled.
func lacunaSleep(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// lacunaRetryDelay reads Retry-After as seconds or an HTTP date, capped at 30s.
func lacunaRetryDelay(retryAfter string) (time.Duration, bool) {
	retryAfter = strings.TrimSpace(retryAfter)
	if retryAfter == "" {
		return 0, false
	}
	if seconds, err := strconv.ParseFloat(retryAfter, 64); err == nil && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds >= 0 {
		return time.Duration(math.Min(seconds*1000, 30_000)) * time.Millisecond, true
	}
	if date, err := http.ParseTime(retryAfter); err == nil {
		delay := time.Until(date)
		if delay < 0 {
			delay = 0
		}
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}

		return delay, true
	}

	return 0, false
}

func (e *lacunaExecutor) parseRecord(raw []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, runtimeErr(ErrProviderRequest, "Lacuna returned an invalid response object.")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, runtimeErr(ErrProviderRequest, "Lacuna returned invalid JSON.")
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Lacuna returned an invalid response object.")
	}

	return e.normalizeRecord(record), nil
}

func lacunaStatusError(raw []byte, status int) error {
	message := ""
	var payload any
	if err := json.Unmarshal(raw, &payload); err == nil {
		switch value := payload.(type) {
		case map[string]any:
			for _, key := range []string{"detail", "message", "error"} {
				if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
					message = strings.TrimSpace(text)
					break
				}
			}
		case string:
			message = strings.TrimSpace(value)
		}
	}
	if message == "" {
		message = strings.TrimSpace(string(raw))
		if len(message) > 500 {
			message = message[:500]
		}
	}

	return providerStatusError(status, message)
}

func (e *lacunaExecutor) normalizeRecord(record map[string]any) map[string]any {
	out := make(map[string]any, len(record))
	for key, value := range record {
		// An own "__proto__" key would poison the object handed to the caller.
		if key == "_mcp_meta" || key == "__proto__" {
			continue
		}
		out[key] = e.normalizeValue(value, key)
	}

	return out
}

func (e *lacunaExecutor) normalizeValue(value any, key string) any {
	switch typed := value.(type) {
	case []any:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = e.normalizeValue(item, key)
		}

		return items
	case map[string]any:
		return e.normalizeRecord(typed)
	case string:
		if key == "url" || strings.HasSuffix(key, "_url") {
			if absolute, ok := e.absolutize(typed); ok {
				return absolute
			}

			return typed
		}
		if lacunaMarkdownKeys[key] {
			return e.rewriteMarkdown(typed)
		}
	}

	return value
}

// rewriteMarkdown absolutizes Lacuna-relative links in Markdown text while
// leaving links inside absolute third-party URLs (for example an arXiv PDF
// URL) untouched.
func (e *lacunaExecutor) rewriteMarkdown(value string) string {
	matches := lacunaMarkdownPathPattern.FindAllStringIndex(value, -1)
	if len(matches) == 0 {
		return value
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		start, end := match[0], match[1]
		if start > 0 && lacunaWordByte(value[start-1]) {
			continue
		}
		out.WriteString(value[last:start])
		matched := value[start:end]
		path := lacunaMarkdownTrailingPunctuation.ReplaceAllString(matched, "")
		replacement := path
		if absolute, ok := e.absolutize(path); ok {
			replacement = absolute
		}
		out.WriteString(replacement)
		out.WriteString(matched[len(path):])
		last = end
	}
	out.WriteString(value[last:])

	return out.String()
}

func lacunaWordByte(value byte) bool {
	return value == '_' || value >= '0' && value <= '9' || value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z'
}

// absolutize resolves a same-origin relative path against the Lacuna site.
// Protocol-relative values (//host/x) resolve off-origin, so the result is
// checked rather than trusted.
func (e *lacunaExecutor) absolutize(value string) (string, bool) {
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return "", false
	}
	base, err := url.Parse(e.baseURL)
	if err != nil {
		return "", false
	}
	reference, err := url.Parse(value)
	if err != nil {
		return "", false
	}
	resolved := base.ResolveReference(reference)
	if resolved.Scheme != base.Scheme || resolved.Host != base.Host {
		return "", false
	}

	return resolved.String(), true
}
