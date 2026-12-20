package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
)

const (
	crossrefDefaultBaseURL    = "https://api.crossref.org/v1"
	crossrefMaxResponseBytes  = 4 * 1024 * 1024
	crossrefCursorPrefix      = "crossref_cursor_v1."
	crossrefJSONAccept        = "application/vnd.crossref-api-message+json, application/json"
	crossrefCursorInstruction = "cursor must be * or a nextCursor returned by the same Crossref action"
	crossrefCursorMismatch    = "cursor does not belong to this Crossref action and exact query"
)

var crossrefResourcePaths = map[string]string{
	"journal": "journals",
	"member":  "members",
	"funder":  "funders",
	"prefix":  "prefixes",
	"type":    "types",
}

var crossrefChangeFilters = map[string][2]string{
	"created": {"from-created-date", "until-created-date"},
	"updated": {"from-update-date", "until-update-date"},
	"indexed": {"from-index-date", "until-index-date"},
}

var crossrefCitationMediaTypes = map[string]string{
	"bibtex":      "application/x-bibtex",
	"ris":         "application/x-research-info-systems",
	"csl_json":    "application/vnd.citationstyles.csl+json",
	"formatted":   "text/x-bibliography",
	"rdf_xml":     "application/rdf+xml",
	"turtle":      "text/turtle",
	"unixref_xml": "application/vnd.crossref.unixref+xml",
	"unixsd_xml":  "application/vnd.crossref.unixsd+xml",
}

// crossrefExecutor implements the Crossref works, resources and citation
// actions.
type crossrefExecutor struct {
	client  *http.Client
	baseURL string
}

func newCrossrefExecutor() *crossrefExecutor {
	return &crossrefExecutor{client: http.DefaultClient, baseURL: crossrefDefaultBaseURL}
}

func (e *crossrefExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "crossref.get_work":
		return e.getWork(ctx, req)
	case "crossref.get_work_agency":
		return e.getWorkAgency(ctx, req)
	case "crossref.list_works":
		return e.listWorks(ctx, req)
	case "crossref.match_reference":
		return e.matchReference(ctx, req)
	case "crossref.list_changed_works":
		return e.listChangedWorks(ctx, req)
	case "crossref.list_scoped_works":
		return e.listScopedWorks(ctx, req)
	case "crossref.get_resource":
		return e.getResource(ctx, req)
	case "crossref.list_resources":
		return e.listResources(ctx, req)
	case "crossref.export_work_citation":
		return e.exportWorkCitation(ctx, req)
	case "crossref.list_citation_styles":
		return e.listCitationOptions(ctx, req, "/styles")
	case "crossref.list_citation_locales":
		return e.listCitationOptions(ctx, req, "/locales")
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *crossrefExecutor) getWork(ctx context.Context, req ExecuteRequest) (any, error) {
	doi, err := crossrefRequiredDOI(req.Input)
	if err != nil {
		return nil, err
	}

	payload, err := e.requestJSON(ctx, req, "/works/"+url.PathEscape(doi), crossrefIdentityParams(req.Input))
	if err != nil {
		return nil, err
	}
	raw, err := crossrefMessageObject(payload, "Crossref returned an invalid work payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{"work": crossrefNormalizeWork(raw)}, nil
}

func (e *crossrefExecutor) getWorkAgency(ctx context.Context, req ExecuteRequest) (any, error) {
	doi, err := crossrefRequiredDOI(req.Input)
	if err != nil {
		return nil, err
	}

	payload, err := e.requestJSON(ctx, req, "/works/"+url.PathEscape(doi)+"/agency", crossrefIdentityParams(req.Input))
	if err != nil {
		return nil, err
	}
	message, err := crossrefMessageObject(payload, "Crossref returned an invalid agency payload")
	if err != nil {
		return nil, err
	}
	raw, ok := crossrefOptionalRecord(message["agency"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Crossref returned an invalid agency payload.")
	}

	agency := map[string]any{
		"id":    crossrefStringValue(raw["id"]),
		"label": crossrefStringValue(raw["label"]),
		"raw":   raw,
	}

	return map[string]any{"doi": doi, "agency": agency}, nil
}

func (e *crossrefExecutor) listWorks(ctx context.Context, req ExecuteRequest) (any, error) {
	worksParams, err := crossrefWorksParams(req.Input)
	if err != nil {
		return nil, err
	}
	path, params, cursorContext, err := crossrefPrepareCursor(ctx, "/works", worksParams)
	if err != nil {
		return nil, err
	}

	payload, err := e.requestJSON(ctx, req, path, params)
	if err != nil {
		return nil, err
	}

	return crossrefNormalizeWorksList(ctx, payload, cursorContext)
}

func (e *crossrefExecutor) matchReference(ctx context.Context, req ExecuteRequest) (any, error) {
	reference, err := providerInputString(req.Input, "reference")
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("query.bibliographic", strings.TrimSpace(reference))
	params.Set("sort", "score")
	params.Set("order", "desc")
	rows := 5
	if value, ok, err := providerOptionalInt(req.Input, "rows"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > 20 {
			return nil, runtimeErr(ErrInvalidInput, "rows must be between 1 and 20.")
		}
		rows = value
	}
	params.Set("rows", strconv.Itoa(rows))
	crossrefSetOptionalString(params, req.Input, "mailto", "mailto")

	payload, err := e.requestJSON(ctx, req, "/works", params)
	if err != nil {
		return nil, err
	}

	return crossrefNormalizeWorksList(ctx, payload, "")
}

func (e *crossrefExecutor) listChangedWorks(ctx context.Context, req ExecuteRequest) (any, error) {
	changeSource := "indexed"
	if value, ok := crossrefOptionalInputString(req.Input, "changeSource"); ok {
		changeSource = value
	}
	changeFilter, ok := crossrefChangeFilters[changeSource]
	if !ok {
		return nil, runtimeErr(ErrInvalidInput, "unsupported Crossref change source: %s", changeSource)
	}

	fromDate, err := crossrefReadTimestamp(req.Input, "fromDate")
	if err != nil {
		return nil, err
	}
	untilDate, err := crossrefReadTimestamp(req.Input, "untilDate")
	if err != nil {
		return nil, err
	}
	if crossrefCompareTimestamps(untilDate.upper, fromDate.lower) < 0 {
		return nil, runtimeErr(ErrInvalidInput, "untilDate must not be earlier than fromDate")
	}

	filters := []string{changeFilter[0] + ":" + fromDate.value, changeFilter[1] + ":" + untilDate.value}
	if workType, ok := crossrefOptionalInputString(req.Input, "workType"); ok {
		if err := crossrefValidateFilterValue(workType, "workType"); err != nil {
			return nil, err
		}
		filters = append(filters, "type:"+workType)
	}

	params := url.Values{}
	params.Set("filter", strings.Join(filters, ","))
	rows := 100
	if value, ok, err := providerOptionalInt(req.Input, "rows"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > 100 {
			return nil, runtimeErr(ErrInvalidInput, "rows must be between 1 and 100.")
		}
		rows = value
	}
	params.Set("rows", strconv.Itoa(rows))
	cursor := "*"
	if value, ok := crossrefOptionalInputString(req.Input, "cursor"); ok {
		cursor = value
	}
	params.Set("cursor", cursor)
	crossrefSetOptionalString(params, req.Input, "mailto", "mailto")

	path, params, cursorContext, err := crossrefPrepareCursor(ctx, "/works", params)
	if err != nil {
		return nil, err
	}

	payload, err := e.requestJSON(ctx, req, path, params)
	if err != nil {
		return nil, err
	}

	return crossrefNormalizeWorksList(ctx, payload, cursorContext)
}

func (e *crossrefExecutor) listScopedWorks(ctx context.Context, req ExecuteRequest) (any, error) {
	scope, err := crossrefResourceType(req.Input, "scope")
	if err != nil {
		return nil, err
	}
	id, err := providerInputString(req.Input, "id")
	if err != nil {
		return nil, err
	}

	worksParams, err := crossrefWorksParams(req.Input)
	if err != nil {
		return nil, err
	}
	path := "/" + crossrefResourcePaths[scope] + "/" + url.PathEscape(strings.TrimSpace(id)) + "/works"
	path, params, cursorContext, err := crossrefPrepareCursor(ctx, path, worksParams)
	if err != nil {
		return nil, err
	}

	payload, err := e.requestJSON(ctx, req, path, params)
	if err != nil {
		return nil, err
	}

	return crossrefNormalizeWorksList(ctx, payload, cursorContext)
}

func (e *crossrefExecutor) getResource(ctx context.Context, req ExecuteRequest) (any, error) {
	resourceType, err := crossrefResourceType(req.Input, "resourceType")
	if err != nil {
		return nil, err
	}
	id, err := providerInputString(req.Input, "id")
	if err != nil {
		return nil, err
	}

	path := "/" + crossrefResourcePaths[resourceType] + "/" + url.PathEscape(strings.TrimSpace(id))
	payload, err := e.requestJSON(ctx, req, path, crossrefIdentityParams(req.Input))
	if err != nil {
		return nil, err
	}
	raw, err := crossrefMessageObject(payload, "Crossref returned an invalid resource payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{"resource": crossrefNormalizeResource(raw, resourceType)}, nil
}

func (e *crossrefExecutor) listResources(ctx context.Context, req ExecuteRequest) (any, error) {
	collection, err := crossrefResourceCollection(req.Input)
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	crossrefSetOptionalString(params, req.Input, "query", "query")
	crossrefSetOptionalString(params, req.Input, "filter", "filter")
	if err := crossrefSetOptionalInt(params, req.Input, "rows", "rows", 0, 100); err != nil {
		return nil, err
	}
	if err := crossrefSetOptionalInt(params, req.Input, "offset", "offset", 0, 10000); err != nil {
		return nil, err
	}
	crossrefSetOptionalString(params, req.Input, "cursor", "cursor")
	crossrefSetOptionalString(params, req.Input, "mailto", "mailto")

	path, params, cursorContext, err := crossrefPrepareCursor(ctx, "/"+collection, params)
	if err != nil {
		return nil, err
	}

	payload, err := e.requestJSON(ctx, req, path, params)
	if err != nil {
		return nil, err
	}

	return crossrefNormalizeResourceList(ctx, payload, collection, cursorContext)
}

func (e *crossrefExecutor) exportWorkCitation(ctx context.Context, req ExecuteRequest) (any, error) {
	doi, err := crossrefRequiredDOI(req.Input)
	if err != nil {
		return nil, err
	}

	format := "bibtex"
	if value, ok := crossrefOptionalInputString(req.Input, "format"); ok {
		format = value
	}
	mediaType, ok := crossrefCitationMediaTypes[format]
	if !ok {
		return nil, runtimeErr(ErrInvalidInput, "unsupported Crossref citation format: %s", format)
	}

	style, hasStyle := crossrefOptionalInputString(req.Input, "style")
	locale, hasLocale := crossrefOptionalInputString(req.Input, "locale")
	if format != "formatted" && (hasStyle || hasLocale) {
		return nil, runtimeErr(ErrInvalidInput, "style and locale are only supported when format is formatted")
	}

	accept := mediaType
	if format == "formatted" {
		if hasStyle {
			if err := crossrefValidateHeaderParameter(style, "style"); err != nil {
				return nil, err
			}
			accept += "; style=" + style
		}
		if hasLocale {
			if err := crossrefValidateHeaderParameter(locale, "locale"); err != nil {
				return nil, err
			}
			accept += "; locale=" + locale
		}
	}

	apiKey, err := crossrefAPIKey(req.Credentials)
	if err != nil {
		return nil, err
	}
	raw, status, header, err := e.request(ctx, "/works/"+url.PathEscape(doi)+"/transform", crossrefIdentityParams(req.Input), accept, apiKey)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, crossrefResponseError(raw, status)
	}

	contentType := header.Get("Content-Type")
	if contentType == "" {
		contentType = mediaType
	}

	return map[string]any{
		"doi":         doi,
		"format":      format,
		"contentType": contentType,
		"content":     string(raw),
	}, nil
}

func (e *crossrefExecutor) listCitationOptions(ctx context.Context, req ExecuteRequest, path string) (any, error) {
	payload, err := e.requestJSON(ctx, req, path, crossrefIdentityParams(req.Input))
	if err != nil {
		return nil, err
	}

	message, err := crossrefMessageObject(payload, "Crossref returned an invalid citation option list payload")
	if err != nil {
		return nil, err
	}
	items := []string{}
	if list, ok := message["items"].([]any); ok {
		for _, item := range list {
			if value, ok := item.(string); ok {
				items = append(items, value)
			}
		}
	}
	totalResults := len(items)
	if value, ok := crossrefOptionalInteger(message["total-results"]); ok {
		totalResults = value
	}

	return map[string]any{"totalResults": totalResults, "items": items}, nil
}

func (e *crossrefExecutor) requestJSON(ctx context.Context, req ExecuteRequest, path string, params url.Values) (map[string]any, error) {
	apiKey, err := crossrefAPIKey(req.Credentials)
	if err != nil {
		return nil, err
	}
	raw, status, _, err := e.request(ctx, path, params, crossrefJSONAccept, apiKey)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, crossrefResponseError(raw, status)
	}

	value := crossrefParsePayload(raw)
	envelope, ok := value.(map[string]any)
	if !ok || envelope["status"] != "ok" {
		return nil, runtimeErr(ErrProviderRequest, "Crossref returned an invalid response envelope.")
	}

	return envelope, nil
}

func (e *crossrefExecutor) request(ctx context.Context, path string, params url.Values, accept, apiKey string) ([]byte, int, http.Header, error) {
	target := e.baseURL + path
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{"accept": accept}
	if apiKey != "" {
		headers["Crossref-Plus-API-Token"] = "Bearer " + apiKey
	}
	header := http.Header{}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:         http.MethodGet,
		URL:            target,
		Headers:        headers,
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, 0, nil, err
	}
	if len(raw) > crossrefMaxResponseBytes {
		return nil, status, nil, runtimeErr(ErrProviderRequest, "Crossref response exceeds %d bytes.", crossrefMaxResponseBytes)
	}

	return raw, status, header, nil
}

// crossrefAPIKey reads the optional Metadata Plus key from the Connection
// credential JSON. A no_auth Connection has no credential payload.
func crossrefAPIKey(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}

	var payload struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &payload); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The Crossref Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(payload.APIKey)
	if apiKey == "" {
		return "", runtimeErr(ErrCredentialInvalid, "The Crossref Connection credential needs an apiKey.")
	}

	return apiKey, nil
}

func crossrefResponseError(raw []byte, status int) error {
	message := crossrefErrorMessage(crossrefParsePayload(raw))
	if message == "" {
		message = fmt.Sprintf("Crossref request failed with status %d", status)
	}
	if status == http.StatusForbidden {
		message += ". Crossref has blocked this request pool; contact Crossref support if the block persists."
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		status = http.StatusBadGateway
	}

	return providerStatusError(status, message)
}

func crossrefParsePayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		return text
	}

	return value
}

func crossrefErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		if message, ok := value["message"].(string); ok {
			return message
		}
		if issues, ok := value["message"].([]any); ok {
			for _, issue := range issues {
				if record, ok := issue.(map[string]any); ok {
					if message, ok := record["message"].(string); ok {
						return message
					}
				}
			}
		}
	}

	return ""
}

func crossrefMessageObject(payload map[string]any, message string) (map[string]any, error) {
	raw, ok := crossrefOptionalRecord(payload["message"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "%s", message)
	}

	return raw, nil
}

func crossrefIdentityParams(input map[string]any) url.Values {
	params := url.Values{}
	crossrefSetOptionalString(params, input, "mailto", "mailto")

	return params
}

func crossrefWorksParams(input map[string]any) (url.Values, error) {
	params := url.Values{}
	for _, field := range []struct{ input, param string }{
		{"query", "query"},
		{"queryBibliographic", "query.bibliographic"},
		{"queryTitle", "query.title"},
		{"queryAuthor", "query.author"},
		{"queryContainerTitle", "query.container-title"},
		{"filter", "filter"},
		{"sort", "sort"},
		{"order", "order"},
		{"facet", "facet"},
		{"cursor", "cursor"},
		{"mailto", "mailto"},
	} {
		crossrefSetOptionalString(params, input, field.input, field.param)
	}
	for _, field := range []struct {
		name    string
		minimum int
		maximum int
	}{
		{"rows", 0, 100},
		{"offset", 0, 10000},
		{"sample", 1, 100},
	} {
		value, ok, err := providerOptionalInt(input, field.name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if value < field.minimum || value > field.maximum {
			return nil, runtimeErr(ErrInvalidInput, "%s must be between %d and %d.", field.name, field.minimum, field.maximum)
		}
		params.Set(field.name, strconv.Itoa(value))
	}

	return params, nil
}

func crossrefSetOptionalString(params url.Values, input map[string]any, name, key string) {
	if value, ok := crossrefOptionalInputString(input, name); ok {
		params.Set(key, value)
	}
}

func crossrefSetOptionalInt(params url.Values, input map[string]any, name, key string, minimum, maximum int) error {
	value, ok, err := providerOptionalInt(input, name)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if value < minimum || value > maximum {
		return runtimeErr(ErrInvalidInput, "%s must be between %d and %d.", name, minimum, maximum)
	}
	params.Set(key, strconv.Itoa(value))

	return nil
}

func crossrefOptionalInputString(input map[string]any, name string) (string, bool) {
	value, ok := input[name].(string)
	if !ok {
		return "", false
	}
	value = strings.TrimSpace(value)

	return value, value != ""
}

func crossrefRequiredDOI(input map[string]any) (string, error) {
	value, err := providerInputString(input, "doi")
	if err != nil {
		return "", err
	}

	return crossrefNormalizeDOI(value)
}

func crossrefNormalizeDOI(value string) (string, error) {
	doi := strings.TrimSpace(value)
	lower := strings.ToLower(doi)
	isDOIURL := false
	for _, prefix := range []string{"https://doi.org/", "http://doi.org/"} {
		if strings.HasPrefix(lower, prefix) {
			doi = doi[len(prefix):]
			isDOIURL = true
			break
		}
	}
	if !isDOIURL && strings.HasPrefix(lower, "doi:") {
		doi = doi[len("doi:"):]
	}
	if isDOIURL {
		decoded, err := url.PathUnescape(doi)
		if err != nil {
			return "", runtimeErr(ErrInvalidInput, "doi URL contains invalid percent encoding")
		}
		doi = decoded
	}
	doi = strings.TrimSpace(doi)
	if doi == "" {
		return "", runtimeErr(ErrInvalidInput, "doi is required")
	}

	return doi, nil
}

func crossrefResourceType(input map[string]any, name string) (string, error) {
	value, err := providerInputString(input, name)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if _, ok := crossrefResourcePaths[value]; ok {
		return value, nil
	}

	return "", runtimeErr(ErrInvalidInput, "unsupported Crossref resource type: %s", value)
}

func crossrefResourceCollection(input map[string]any) (string, error) {
	value, err := providerInputString(input, "collection")
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	switch value {
	case "journals", "members", "funders", "types", "licenses":
		return value, nil
	default:
		return "", runtimeErr(ErrInvalidInput, "unsupported Crossref collection: %s", value)
	}
}

func crossrefValidateFilterValue(value, fieldName string) error {
	for _, character := range value {
		if character < 32 || character == 127 || character == ',' || character == ':' {
			return runtimeErr(ErrInvalidInput, "%s contains unsupported filter characters", fieldName)
		}
	}

	return nil
}

func crossrefValidateHeaderParameter(value, fieldName string) error {
	for _, character := range value {
		if character < 32 || character == 127 || character == ';' || character == ',' {
			return runtimeErr(ErrInvalidInput, "%s contains unsupported header characters", fieldName)
		}
	}

	return nil
}

type crossrefTimestamp struct {
	value string
	lower [6]int
	upper [6]int
}

func crossrefReadTimestamp(input map[string]any, fieldName string) (crossrefTimestamp, error) {
	value, err := providerInputString(input, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}
	value = strings.TrimSpace(value)
	normalized := strings.TrimSuffix(value, "Z")
	datePart := normalized
	timePart := ""
	hasTime := false
	if index := strings.Index(normalized, "T"); index >= 0 {
		datePart = normalized[:index]
		timePart = normalized[index+1:]
		hasTime = true
	}
	dateSegments := strings.Split(datePart, "-")
	timeSegments := []string{}
	if hasTime {
		timeSegments = strings.Split(timePart, ":")
	}
	if len(dateSegments) < 1 || len(dateSegments) > 3 || len(timeSegments) > 3 ||
		(hasTime && (len(dateSegments) != 3 || len(timeSegments) == 0)) {
		return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
	}

	year, err := crossrefTimestampPart(dateSegments[0], 4, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}
	if year == nil {
		return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
	}
	month, err := crossrefOptionalTimestampPart(dateSegments, 1, 2, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}
	day, err := crossrefOptionalTimestampPart(dateSegments, 2, 2, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}
	hour, err := crossrefOptionalTimestampPart(timeSegments, 0, 2, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}
	minute, err := crossrefOptionalTimestampPart(timeSegments, 1, 2, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}
	second, err := crossrefOptionalTimestampPart(timeSegments, 2, 2, fieldName)
	if err != nil {
		return crossrefTimestamp{}, err
	}

	lowerMonth := 1
	if month != nil {
		if *month < 1 || *month > 12 {
			return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
		}
		lowerMonth = *month
	}
	if day != nil {
		limitMonth := lowerMonth
		if *day < 1 || *day > crossrefDaysInMonth(*year, limitMonth) {
			return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
		}
	}
	if hour != nil && (*hour < 0 || *hour > 23) {
		return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
	}
	if minute != nil && (*minute < 0 || *minute > 59) {
		return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
	}
	if second != nil && (*second < 0 || *second > 59) {
		return crossrefTimestamp{}, crossrefInvalidTimestamp(fieldName)
	}

	upperMonth := 12
	if month != nil {
		upperMonth = *month
	}
	lowerDay := 1
	if day != nil {
		lowerDay = *day
	}
	upperDay := crossrefDaysInMonth(*year, upperMonth)
	if day != nil {
		upperDay = *day
	}
	lowerHour, upperHour := 0, 23
	if hour != nil {
		lowerHour, upperHour = *hour, *hour
	}
	lowerMinute, upperMinute := 0, 59
	if minute != nil {
		lowerMinute, upperMinute = *minute, *minute
	}
	lowerSecond, upperSecond := 0, 59
	if second != nil {
		lowerSecond, upperSecond = *second, *second
	}

	return crossrefTimestamp{
		value: value,
		lower: [6]int{*year, lowerMonth, lowerDay, lowerHour, lowerMinute, lowerSecond},
		upper: [6]int{*year, upperMonth, upperDay, upperHour, upperMinute, upperSecond},
	}, nil
}

func crossrefOptionalTimestampPart(segments []string, index, length int, fieldName string) (*int, error) {
	if index >= len(segments) {
		return nil, nil
	}

	return crossrefTimestampPart(segments[index], length, fieldName)
}

func crossrefTimestampPart(value string, length int, fieldName string) (*int, error) {
	if len(value) != length {
		return nil, crossrefInvalidTimestamp(fieldName)
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return nil, crossrefInvalidTimestamp(fieldName)
		}
	}
	number, _ := strconv.Atoi(value)

	return &number, nil
}

func crossrefInvalidTimestamp(fieldName string) error {
	return runtimeErr(ErrInvalidInput, "%s must use a valid Crossref ISO timestamp", fieldName)
}

func crossrefDaysInMonth(year, month int) int {
	if month == 2 {
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}
		return 28
	}
	switch month {
	case 4, 6, 9, 11:
		return 30
	default:
		return 31
	}
}

func crossrefCompareTimestamps(left, right [6]int) int {
	for index := range left {
		if difference := left[index] - right[index]; difference != 0 {
			return difference
		}
	}

	return 0
}

func crossrefPrepareCursor(ctx context.Context, path string, params url.Values) (string, url.Values, string, error) {
	cursor := params.Get("cursor")
	if cursor == "" {
		return path, params, "", nil
	}
	cursorContext := crossrefCursorContext(path, params)
	if cursor == "*" {
		return path, params, cursorContext, nil
	}
	decoded, err := crossrefDecodeCursor(ctx, cursor, cursorContext)
	if err != nil {
		return "", nil, "", err
	}
	params.Set("cursor", decoded)

	return path, params, cursorContext, nil
}

func crossrefCursorContext(path string, params url.Values) string {
	keys := make([]string, 0, len(params))
	for key, values := range params {
		if key == "cursor" || key == "mailto" || len(values) == 0 {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	query := make([][]string, 0, len(keys))
	for _, key := range keys {
		query = append(query, []string{key, params.Get(key)})
	}
	payload, _ := json.Marshal(struct {
		Path  string     `json:"path"`
		Query [][]string `json:"query"`
	}{Path: path, Query: query})
	sum := sha256.Sum256(payload)

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func crossrefCursorSecret(ctx context.Context) ([]byte, error) {
	cfg := config.From(ctx)
	encrypter, err := crypt.New(cfg.App.Key, cfg.App.Cipher)
	if err != nil {
		return nil, runtimeErr(ErrProviderRequest, "Crossref cursor signing is not configured.")
	}

	return encrypter.Keys()[0], nil
}

func crossrefSignCursor(secret []byte, payload string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))

	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func crossrefEncodeCursor(ctx context.Context, cursor, cursorContext string) (string, error) {
	secret, err := crossrefCursorSecret(ctx)
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(struct {
		Cursor  string `json:"cursor"`
		Context string `json:"context"`
	}{Cursor: cursor, Context: cursorContext})
	encoded := base64.RawURLEncoding.EncodeToString(payload)

	return crossrefCursorPrefix + encoded + "." + crossrefSignCursor(secret, encoded), nil
}

func crossrefDecodeCursor(ctx context.Context, value, expectedContext string) (string, error) {
	if !strings.HasPrefix(value, crossrefCursorPrefix) {
		return "", runtimeErr(ErrInvalidInput, crossrefCursorInstruction)
	}
	token := value[len(crossrefCursorPrefix):]
	separator := strings.Index(token, ".")
	if separator <= 0 || separator != strings.LastIndex(token, ".") {
		return "", runtimeErr(ErrInvalidInput, crossrefCursorMismatch)
	}
	payload, signature := token[:separator], token[separator+1:]
	secret, err := crossrefCursorSecret(ctx)
	if err != nil {
		return "", err
	}
	expectedSignature := crossrefSignCursor(secret, payload)
	if !hmac.Equal([]byte(signature), []byte(expectedSignature)) {
		return "", runtimeErr(ErrInvalidInput, crossrefCursorMismatch)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", runtimeErr(ErrInvalidInput, crossrefCursorMismatch)
	}
	var record struct {
		Cursor  string `json:"cursor"`
		Context string `json:"context"`
	}
	if err := json.Unmarshal(decoded, &record); err != nil || record.Cursor == "" || record.Context != expectedContext {
		return "", runtimeErr(ErrInvalidInput, crossrefCursorMismatch)
	}

	return record.Cursor, nil
}

func crossrefNormalizeWorksList(ctx context.Context, payload map[string]any, cursorContext string) (map[string]any, error) {
	message, err := crossrefMessageObject(payload, "Crossref returned an invalid works list payload")
	if err != nil {
		return nil, err
	}
	rawItems := crossrefObjectArray(message["items"])
	meta, err := crossrefNormalizeListMeta(ctx, message, len(rawItems), cursorContext)
	if err != nil {
		return nil, err
	}
	works := make([]any, 0, len(rawItems))
	for _, item := range rawItems {
		works = append(works, crossrefNormalizeWork(item))
	}
	facets, ok := crossrefOptionalRecord(message["facets"])
	if !ok {
		facets = map[string]any{}
	}

	return map[string]any{"meta": meta, "works": works, "facets": facets}, nil
}

func crossrefNormalizeResourceList(ctx context.Context, payload map[string]any, collection, cursorContext string) (map[string]any, error) {
	message, err := crossrefMessageObject(payload, "Crossref returned an invalid resource list payload")
	if err != nil {
		return nil, err
	}
	rawItems := crossrefObjectArray(message["items"])
	meta, err := crossrefNormalizeListMeta(ctx, message, len(rawItems), cursorContext)
	if err != nil {
		return nil, err
	}
	resourceType := strings.TrimSuffix(collection, "s")
	resources := make([]any, 0, len(rawItems))
	for _, item := range rawItems {
		resources = append(resources, crossrefNormalizeResource(item, resourceType))
	}

	return map[string]any{"meta": meta, "resources": resources}, nil
}

func crossrefNormalizeListMeta(ctx context.Context, message map[string]any, itemCount int, cursorContext string) (map[string]any, error) {
	meta := map[string]any{
		"totalResults":  nil,
		"returnedCount": itemCount,
		"nextCursor":    nil,
	}
	if total, ok := crossrefOptionalInteger(message["total-results"]); ok {
		meta["totalResults"] = total
	}
	upstreamCursor, ok := crossrefOptionalString(message["next-cursor"])
	if ok && cursorContext != "" {
		encoded, err := crossrefEncodeCursor(ctx, upstreamCursor, cursorContext)
		if err != nil {
			return nil, err
		}
		meta["nextCursor"] = encoded
	}

	return meta, nil
}

func crossrefNormalizeWork(raw map[string]any) map[string]any {
	work := map[string]any{
		"doi":            crossrefStringValue(raw["DOI"]),
		"title":          crossrefFirstString(raw["title"]),
		"subtitle":       crossrefFirstString(raw["subtitle"]),
		"type":           crossrefStringValue(raw["type"]),
		"publisher":      crossrefStringValue(raw["publisher"]),
		"containerTitle": crossrefFirstString(raw["container-title"]),
		"publishedAt":    crossrefFirstValue(crossrefNormalizeDate(raw["published"]), crossrefNormalizeDate(raw["issued"])),
		"url":            crossrefStringValue(raw["URL"]),
		"abstract":       crossrefStringValue(raw["abstract"]),
		"authors":        crossrefNormalizeAuthors(raw["author"]),
		"referenceCount": nil,
		"citedByCount":   nil,
		"score":          nil,
		"raw":            raw,
	}
	if value, ok := crossrefOptionalInteger(raw["references-count"]); ok {
		work["referenceCount"] = value
	} else if value, ok := crossrefOptionalInteger(raw["reference-count"]); ok {
		work["referenceCount"] = value
	}
	if value, ok := crossrefOptionalInteger(raw["is-referenced-by-count"]); ok {
		work["citedByCount"] = value
	}
	if value, ok := crossrefOptionalNumber(raw["score"]); ok {
		work["score"] = value
	}

	return work
}

func crossrefNormalizeAuthors(value any) []any {
	rawAuthors := crossrefObjectArray(value)
	authors := make([]any, 0, len(rawAuthors))
	for _, raw := range rawAuthors {
		authors = append(authors, map[string]any{
			"given":    crossrefStringValue(raw["given"]),
			"family":   crossrefStringValue(raw["family"]),
			"name":     crossrefStringValue(raw["name"]),
			"orcid":    crossrefStringValue(raw["ORCID"]),
			"sequence": crossrefStringValue(raw["sequence"]),
		})
	}

	return authors
}

func crossrefNormalizeResource(raw map[string]any, resourceType string) map[string]any {
	counts, _ := crossrefOptionalRecord(raw["counts"])
	resourceID := crossrefFirstValue(
		crossrefStringValue(raw["id"]),
		crossrefNumberString(raw["id"]),
		crossrefPrefixID(raw["prefix"]),
		crossrefFirstString(raw["ISSN"]),
		crossrefStringValue(raw["URL"]),
	)
	displayName := crossrefFirstValue(
		crossrefStringValue(raw["title"]),
		crossrefStringValue(raw["name"]),
		crossrefStringValue(raw["primary-name"]),
		crossrefStringValue(raw["label"]),
	)
	if displayName == nil && resourceType == "license" {
		displayName = crossrefStringValue(raw["URL"])
	}
	uri := crossrefFirstValue(crossrefStringValue(raw["uri"]))
	if uri == nil && resourceType == "prefix" {
		uri = crossrefStringValue(raw["prefix"])
	}
	if uri == nil {
		uri = crossrefStringValue(raw["URL"])
	}
	workCount := crossrefFirstValue(
		crossrefIntegerValue(raw["work-count"]),
		crossrefIntegerValue(raw["descendant-work-count"]),
		crossrefIntegerValue(counts["total-dois"]),
	)

	return map[string]any{
		"id":          resourceID,
		"displayName": displayName,
		"location":    crossrefStringValue(raw["location"]),
		"uri":         uri,
		"workCount":   workCount,
		"raw":         raw,
	}
}

func crossrefNormalizeDate(value any) any {
	date, ok := crossrefOptionalRecord(value)
	if !ok {
		return nil
	}
	parts, ok := date["date-parts"].([]any)
	if !ok || len(parts) == 0 {
		return nil
	}
	firstPart, ok := parts[0].([]any)
	if !ok || len(firstPart) == 0 {
		return nil
	}
	if _, ok := crossrefOptionalInteger(firstPart[0]); !ok {
		return nil
	}

	normalized := make([]string, 0, len(firstPart))
	for index, part := range firstPart {
		number, ok := crossrefOptionalInteger(part)
		if !ok {
			break
		}
		if index == 0 {
			normalized = append(normalized, strconv.Itoa(number))
		} else {
			normalized = append(normalized, fmt.Sprintf("%02d", number))
		}
	}
	if len(normalized) == 0 {
		return nil
	}

	return strings.Join(normalized, "-")
}

func crossrefPrefixID(value any) any {
	prefix, ok := crossrefOptionalString(value)
	if !ok {
		return nil
	}
	const marker = "/prefix/"
	if index := strings.LastIndex(prefix, marker); index >= 0 {
		return prefix[index+len(marker):]
	}

	return prefix
}

func crossrefFirstString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	if list, ok := value.([]any); ok {
		for _, item := range list {
			if text, ok := item.(string); ok {
				return text
			}
		}
	}

	return nil
}

func crossrefFirstValue(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}

	return nil
}

func crossrefStringValue(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func crossrefIntegerValue(value any) any {
	if number, ok := crossrefOptionalInteger(value); ok {
		return number
	}

	return nil
}

func crossrefNumberString(value any) any {
	if number, ok := crossrefOptionalNumber(value); ok {
		if number == math.Trunc(number) {
			return strconv.FormatInt(int64(number), 10)
		}

		return strconv.FormatFloat(number, 'f', -1, 64)
	}

	return nil
}

func crossrefObjectArray(value any) []map[string]any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	records := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func crossrefOptionalRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)

	return record, ok
}

func crossrefOptionalString(value any) (string, bool) {
	text, ok := value.(string)

	return text, ok
}

func crossrefOptionalInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if number == math.Trunc(number) && !math.IsInf(number, 0) && !math.IsNaN(number) {
			return int(number), true
		}
	}

	return 0, false
}

func crossrefOptionalNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case int:
		return float64(number), true
	case float64:
		if !math.IsInf(number, 0) && !math.IsNaN(number) {
			return number, true
		}
	}

	return 0, false
}
