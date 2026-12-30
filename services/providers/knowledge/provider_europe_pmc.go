package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	europePmcAPIBaseURL         = "https://www.ebi.ac.uk/europepmc/webservices/rest"
	europePmcAnnotationsBaseURL = "https://www.ebi.ac.uk/europepmc/annotations_api"
	europePmcGrantsBaseURL      = "https://www.ebi.ac.uk/europepmc/GristAPI/rest"
	// Intentional upstream-fidelity exception to providerRequestTimeout:
	// Europe PMC's own client uses 45_000 ms (see
	// _reference/src/providers/europe_pmc/request.ts).
	europePmcRequestTimeout = 45 * time.Second
)

// europePMCExecutor implements the Europe PMC literature, annotation and grant
// actions across the three EBI hosts the upstream provider uses.
type europePMCExecutor struct {
	client             *http.Client
	apiBaseURL         string
	annotationsBaseURL string
	grantsBaseURL      string
	requestTimeout     time.Duration
}

func NewEuropePMCExecutor() *europePMCExecutor {
	return &europePMCExecutor{
		client:             http.DefaultClient,
		apiBaseURL:         europePmcAPIBaseURL,
		annotationsBaseURL: europePmcAnnotationsBaseURL,
		grantsBaseURL:      europePmcGrantsBaseURL,
		requestTimeout:     europePmcRequestTimeout,
	}
}

func (e *europePMCExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "europe_pmc.search_publications":
		return e.searchPublications(ctx, req.Input)
	case "europe_pmc.get_publication":
		return e.getPublication(ctx, req.Input)
	case "europe_pmc.get_references":
		return e.relatedPublications(ctx, "references", req.Input)
	case "europe_pmc.get_citations":
		return e.relatedPublications(ctx, "citations", req.Input)
	case "europe_pmc.get_data_links":
		return e.getDataLinks(ctx, req.Input)
	case "europe_pmc.get_full_text_xml":
		return e.getFullTextXML(ctx, req.Input)
	case "europe_pmc.get_evaluations":
		return e.getEvaluations(ctx, req.Input)
	case "europe_pmc.check_article_status":
		return e.checkArticleStatus(ctx, req.Input)
	case "europe_pmc.get_annotations_by_articles":
		return e.getAnnotationsByArticles(ctx, req.Input)
	case "europe_pmc.search_annotations_by_entity":
		return e.searchAnnotationsByEntity(ctx, req.Input)
	case "europe_pmc.search_annotations_by_relationship":
		return e.searchAnnotationsByRelationship(ctx, req.Input)
	case "europe_pmc.search_annotations_by_provider":
		return e.searchAnnotationsByProvider(ctx, req.Input)
	case "europe_pmc.search_annotations_by_section_or_type":
		return e.searchAnnotationsBySectionOrType(ctx, req.Input)
	case "europe_pmc.search_grants":
		return e.searchGrants(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// europePmcRequest is one call to an EBI Europe PMC endpoint.
type europePmcRequest struct {
	BaseURL string
	Path    string
	Query   url.Values
	Method  string
	Body    any
	Accept  string
}

type europePmcResponse struct {
	Body        []byte
	ContentType string
	Status      int
}

// requestText performs one request with the provider's 45 second timeout and
// the shared response size cap, then maps a non-2xx status onto /v1 errors.
func (e *europePMCExecutor) requestText(ctx context.Context, request europePmcRequest) (europePmcResponse, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	timeout := e.requestTimeout
	if timeout <= 0 {
		timeout = europePmcRequestTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	baseURL := request.BaseURL
	if baseURL == "" {
		baseURL = e.apiBaseURL
	}
	endpoint, err := url.Parse(strings.TrimRight(baseURL, "/") + "/" + strings.TrimPrefix(request.Path, "/"))
	if err != nil {
		return europePmcResponse{}, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	if len(request.Query) > 0 {
		query := endpoint.Query()
		for name, values := range request.Query {
			for _, value := range values {
				query.Add(name, value)
			}
		}
		endpoint.RawQuery = query.Encode()
	}

	var body io.Reader
	if request.Body != nil {
		raw, err := json.Marshal(request.Body)
		if err != nil {
			return europePmcResponse{}, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
		}
		body = bytes.NewReader(raw)
	}

	method := request.Method
	if method == "" {
		method = http.MethodGet
	}
	httpRequest, err := http.NewRequestWithContext(ctx, method, endpoint.String(), body)
	if err != nil {
		return europePmcResponse{}, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	accept := request.Accept
	if accept == "" {
		accept = "application/json"
	}
	httpRequest.Header.Set("accept", accept)
	httpRequest.Header.Set("user-agent", providers.ProviderUserAgent)
	if request.Body != nil {
		httpRequest.Header.Set("content-type", "application/json")
	}

	response, err := providers.ProviderHTTPClient(ctx, client).Do(httpRequest)
	if err != nil {
		return europePmcResponse{}, contract.Errorf(contract.ErrProviderRequest, "Provider request failed: %s.", err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, providers.ProviderMaxResponseBytes+1))
	if err != nil {
		return europePmcResponse{}, contract.Errorf(contract.ErrProviderRequest, "Reading the provider response failed: %s.", err)
	}
	if int64(len(raw)) > providers.ProviderMaxResponseBytes {
		return europePmcResponse{}, contract.Errorf(contract.ErrProviderRequest, "The provider response exceeded %d bytes.", providers.ProviderMaxResponseBytes)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return europePmcResponse{}, europePmcStatusError(response.StatusCode, raw)
	}

	return europePmcResponse{Body: raw, ContentType: response.Header.Get("content-type"), Status: response.StatusCode}, nil
}

func europePmcStatusError(status int, body []byte) error {
	message := europePmcErrorMessage(body)
	if message == "" {
		message = fmt.Sprintf("Europe PMC request failed with status %d", status)
	}
	return providers.ProviderStatusError(status, message)
}

func europePmcErrorMessage(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}

	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
		record, _ := value.(map[string]any)
		for _, field := range []string{"message", "error", "errormsg"} {
			if text := europePmcOptionalString(record[field]); text != "" {
				return text
			}
		}

		return ""
	}
	if len(trimmed) <= 500 {
		return trimmed
	}

	return trimmed + "…"
}

func europePmcJSON(response europePmcResponse) (any, error) {
	var value any
	if err := json.Unmarshal(response.Body, &value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Europe PMC returned invalid JSON")
	}

	return value, nil
}

func europePmcObject(response europePmcResponse) (map[string]any, error) {
	value, err := europePmcJSON(response)
	if err != nil {
		return nil, err
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Europe PMC returned an invalid payload")
	}

	return record, nil
}

func (e *europePMCExecutor) searchPublications(ctx context.Context, input map[string]any) (any, error) {
	query, err := europePmcRequiredString(input, "query")
	if err != nil {
		return nil, err
	}
	resultType := europePmcInputString(input, "resultType")
	if resultType == "" {
		resultType = "lite"
	}
	pageSize, hasPageSize, err := providers.ProviderOptionalInt(input, "pageSize")
	if err != nil {
		return nil, err
	}
	if hasPageSize && (pageSize < 1 || pageSize > 1000) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 1000.")
	}

	params := url.Values{"query": {query}, "resultType": {resultType}, "format": {"json"}}
	if synonym := europePmcBooleanString(input["synonym"]); synonym != "" {
		params.Set("synonym", synonym)
	}
	if cursorMark := europePmcInputString(input, "cursorMark"); cursorMark != "" {
		params.Set("cursorMark", cursorMark)
	}
	if hasPageSize {
		params.Set("pageSize", strconv.Itoa(pageSize))
	}
	if sortValue := europePmcInputString(input, "sort"); sortValue != "" {
		params.Set("sort", sortValue)
	}

	response, err := e.requestText(ctx, europePmcRequest{Path: "/search", Query: params})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	rawResults := europePmcNestedRecordArray(payload["resultList"], "result")
	publications := make([]any, 0, len(rawResults))
	for _, raw := range rawResults {
		publication, err := europePmcNormalizePublication(raw)
		if err != nil {
			return nil, err
		}
		publications = append(publications, publication)
	}
	hitCount, err := europePmcNonNegativeInteger(payload["hitCount"], "hitCount")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"version":        europePmcNullableString(payload["version"]),
		"hitCount":       hitCount,
		"nextCursorMark": europePmcNullableString(payload["nextCursorMark"]),
		"publications":   publications,
		"request":        europePmcRecordOrEmpty(payload["request"]),
		"rawResults":     rawResults,
	}, nil
}

func (e *europePMCExecutor) getPublication(ctx context.Context, input map[string]any) (any, error) {
	source, err := europePmcRequiredString(input, "source")
	if err != nil {
		return nil, err
	}
	id, err := europePmcRequiredString(input, "id")
	if err != nil {
		return nil, err
	}
	resultType := europePmcInputString(input, "resultType")
	if resultType == "" {
		resultType = "core"
	}

	response, err := e.requestText(ctx, europePmcRequest{
		Path:  "/article/" + europePmcEncodeComponent(source) + "/" + europePmcEncodeComponent(id),
		Query: url.Values{"resultType": {resultType}, "format": {"json"}},
	})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	rawPublication := europePmcRecord(payload["result"])
	var publication any
	if rawPublication != nil && europePmcOptionalString(rawPublication["id"]) != "" && europePmcOptionalString(rawPublication["source"]) != "" {
		normalized, err := europePmcNormalizePublication(rawPublication)
		if err != nil {
			return nil, err
		}
		publication = normalized
	}

	return map[string]any{
		"found":       publication != nil,
		"version":     europePmcNullableString(payload["version"]),
		"publication": publication,
		"request":     europePmcRecordOrEmpty(payload["request"]),
	}, nil
}

func (e *europePMCExecutor) relatedPublications(ctx context.Context, relation string, input map[string]any) (any, error) {
	source, err := europePmcRequiredString(input, "source")
	if err != nil {
		return nil, err
	}
	id, err := europePmcRequiredString(input, "id")
	if err != nil {
		return nil, err
	}
	page, hasPage, err := providers.ProviderOptionalInt(input, "page")
	if err != nil {
		return nil, err
	}
	if !hasPage {
		page = 1
	}
	if page < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
	}
	pageSize, hasPageSize, err := providers.ProviderOptionalInt(input, "pageSize")
	if err != nil {
		return nil, err
	}
	if !hasPageSize {
		pageSize = 25
	}
	if pageSize < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be at least 1.")
	}

	response, err := e.requestText(ctx, europePmcRequest{
		Path: "/" + europePmcEncodeComponent(source) + "/" + europePmcEncodeComponent(id) + "/" + relation,
		Query: url.Values{
			"page":     {strconv.Itoa(page)},
			"pageSize": {strconv.Itoa(pageSize)},
			"format":   {"json"},
		},
	})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	listKey, itemKey := "referenceList", "reference"
	if relation == "citations" {
		listKey, itemKey = "citationList", "citation"
	}
	rawResults := europePmcNestedRecordArray(payload[listKey], itemKey)
	related := make([]any, 0, len(rawResults))
	for _, raw := range rawResults {
		related = append(related, europePmcNormalizeRelatedPublication(raw))
	}
	hitCount, err := europePmcNonNegativeInteger(payload["hitCount"], "hitCount")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"version":    europePmcNullableString(payload["version"]),
		"hitCount":   hitCount,
		"page":       page,
		"pageSize":   pageSize,
		relation:     related,
		"request":    europePmcRecordOrEmpty(payload["request"]),
		"rawResults": rawResults,
	}, nil
}

func (e *europePMCExecutor) getDataLinks(ctx context.Context, input map[string]any) (any, error) {
	source, err := europePmcRequiredString(input, "source")
	if err != nil {
		return nil, err
	}
	id, err := europePmcRequiredString(input, "id")
	if err != nil {
		return nil, err
	}
	sectionLimit, hasSectionLimit, err := providers.ProviderOptionalInt(input, "sectionLimit")
	if err != nil {
		return nil, err
	}
	if hasSectionLimit && sectionLimit < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "sectionLimit must be at least 1.")
	}

	params := url.Values{"format": {"json"}}
	for field, name := range map[string]string{"category": "category", "obtainedBy": "obtainedBy", "fromDate": "fromDate"} {
		if value := europePmcInputString(input, field); value != "" {
			params.Set(name, value)
		}
	}
	if tags := europePmcOptionalStringArray(input["tags"]); tags != nil {
		params.Set("tags", strings.Join(tags, ","))
	}
	if hasSectionLimit {
		params.Set("sectionLimit", strconv.Itoa(sectionLimit))
	}

	response, err := e.requestText(ctx, europePmcRequest{
		Path:  "/" + europePmcEncodeComponent(source) + "/" + europePmcEncodeComponent(id) + "/datalinks",
		Query: params,
	})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	dataLinkList := europePmcRecord(payload["dataLinkList"])
	hitCount, err := europePmcNonNegativeInteger(payload["hitCount"], "hitCount")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"version":    europePmcNullableString(payload["version"]),
		"hitCount":   hitCount,
		"categories": europePmcRecordArray(dataLinkList["Category"]),
		"request":    europePmcRecordOrEmpty(payload["request"]),
		"raw":        payload,
	}, nil
}

func (e *europePMCExecutor) getFullTextXML(ctx context.Context, input map[string]any) (any, error) {
	pmcid, err := europePmcRequiredString(input, "pmcid")
	if err != nil {
		return nil, err
	}

	response, err := e.requestText(ctx, europePmcRequest{
		Path:   "/" + europePmcEncodeComponent(pmcid) + "/fullTextXML",
		Accept: "application/xml, text/xml",
	})
	if err != nil {
		return nil, err
	}
	body := string(response.Body)
	if !strings.Contains(body, "<article") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Europe PMC returned malformed full text XML")
	}
	var contentType any
	if response.ContentType != "" {
		contentType = response.ContentType
	}

	return map[string]any{
		"pmcid":         pmcid,
		"contentType":   contentType,
		"contentLength": europePmcTextLength(body),
		"xml":           body,
	}, nil
}

func (e *europePMCExecutor) getEvaluations(ctx context.Context, input map[string]any) (any, error) {
	source, err := europePmcRequiredString(input, "source")
	if err != nil {
		return nil, err
	}
	id, err := europePmcRequiredString(input, "id")
	if err != nil {
		return nil, err
	}

	response, err := e.requestText(ctx, europePmcRequest{
		Path:  "/evaluations/" + europePmcEncodeComponent(source) + "/" + europePmcEncodeComponent(id),
		Query: url.Values{"format": {"json"}},
	})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	rawEvaluations := europePmcNestedRecordArray(payload["evaluationList"], "evaluation")
	evaluations := make([]any, 0, len(rawEvaluations))
	for _, raw := range rawEvaluations {
		evaluations = append(evaluations, europePmcNormalizeEvaluation(raw))
	}

	return map[string]any{
		"version":        europePmcNullableString(payload["version"]),
		"evaluations":    evaluations,
		"rawEvaluations": rawEvaluations,
	}, nil
}

func (e *europePMCExecutor) checkArticleStatus(ctx context.Context, input map[string]any) (any, error) {
	ids, err := europePmcArticleIDs(input["ids"])
	if err != nil {
		return nil, err
	}

	response, err := e.requestText(ctx, europePmcRequest{
		Path:   "/status-update-search",
		Query:  url.Values{"format": {"json"}},
		Method: http.MethodPost,
		Body:   map[string]any{"ids": ids},
	})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	rawUpdates := europePmcRecordArray(payload["articlesWithStatusUpdate"])
	updates := make([]any, 0, len(rawUpdates))
	for _, raw := range rawUpdates {
		updates = append(updates, europePmcNormalizeArticleStatusUpdate(raw))
	}

	return map[string]any{
		"metrics":    europePmcRecordOrEmpty(payload["metrics"]),
		"updates":    updates,
		"rawUpdates": rawUpdates,
	}, nil
}

func (e *europePMCExecutor) getAnnotationsByArticles(ctx context.Context, input map[string]any) (any, error) {
	articleIDs, err := europePmcAnnotationArticleIDs(input["articles"])
	if err != nil {
		return nil, err
	}

	params := url.Values{"format": {"JSON"}}
	for _, articleID := range articleIDs {
		params.Add("articleIds", articleID)
	}
	for name, field := range map[string]string{"type": "types", "subType": "subtypes", "section": "sections", "provider": "providers"} {
		for _, value := range europePmcOptionalStringArray(input[field]) {
			params.Add(name, value)
		}
	}

	response, err := e.requestText(ctx, europePmcRequest{
		BaseURL: e.annotationsBaseURL,
		Path:    "/annotationsByArticleIds",
		Query:   params,
	})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcJSON(response)
	if err != nil {
		return nil, err
	}
	rawArticles := europePmcRecordArray(payload)
	articles := make([]any, 0, len(rawArticles))
	for _, raw := range rawArticles {
		normalized, err := europePmcNormalizeAnnotatedArticle(raw)
		if err != nil {
			return nil, err
		}
		articles = append(articles, normalized)
	}

	return map[string]any{"articles": articles, "rawArticles": rawArticles}, nil
}

func (e *europePMCExecutor) searchAnnotationsByEntity(ctx context.Context, input map[string]any) (any, error) {
	entity, err := europePmcRequiredString(input, "entity")
	if err != nil {
		return nil, err
	}

	return e.searchAnnotations(ctx, "/annotationsByEntity", map[string]string{"entity": entity}, input)
}

func (e *europePMCExecutor) searchAnnotationsByRelationship(ctx context.Context, input map[string]any) (any, error) {
	firstEntity, err := europePmcRequiredString(input, "firstEntity")
	if err != nil {
		return nil, err
	}
	secondEntity, err := europePmcRequiredString(input, "secondEntity")
	if err != nil {
		return nil, err
	}

	return e.searchAnnotations(ctx, "/annotationsByRelationship", map[string]string{
		"firstEntity":  firstEntity,
		"secondEntity": secondEntity,
	}, input)
}

func (e *europePMCExecutor) searchAnnotationsByProvider(ctx context.Context, input map[string]any) (any, error) {
	provider, err := europePmcRequiredString(input, "provider")
	if err != nil {
		return nil, err
	}

	return e.searchAnnotations(ctx, "/annotationsByProvider", map[string]string{"provider": provider}, input)
}

func (e *europePMCExecutor) searchAnnotationsBySectionOrType(ctx context.Context, input map[string]any) (any, error) {
	annotationType := europePmcInputString(input, "type")
	section := europePmcInputString(input, "section")
	if annotationType == "" && section == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "type or section is required.")
	}

	return e.searchAnnotations(ctx, "/annotationsBySectionAndOrType", map[string]string{
		"type":    annotationType,
		"subType": europePmcInputString(input, "subtype"),
		"section": section,
	}, input)
}

func (e *europePMCExecutor) searchAnnotations(ctx context.Context, path string, filters map[string]string, input map[string]any) (any, error) {
	params := url.Values{}
	for name, value := range filters {
		if value != "" {
			params.Set(name, value)
		}
	}
	params.Set("filter", europePmcFilter(input["onlyMatchingAnnotations"]))
	cursorMark, hasCursorMark, err := providers.ProviderOptionalNumber(input, "cursorMark")
	if err != nil {
		return nil, err
	}
	if hasCursorMark {
		params.Set("cursorMark", europePmcFormatNumber(cursorMark))
	}
	pageSize, hasPageSize, err := providers.ProviderOptionalInt(input, "pageSize")
	if err != nil {
		return nil, err
	}
	if hasPageSize && (pageSize < 1 || pageSize > 1000) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 1000.")
	}
	if hasPageSize {
		params.Set("pageSize", strconv.Itoa(pageSize))
	}
	params.Set("format", "JSON")

	response, err := e.requestText(ctx, europePmcRequest{BaseURL: e.annotationsBaseURL, Path: path, Query: params})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	rawArticles := europePmcRecordArray(payload["articles"])
	articles := make([]any, 0, len(rawArticles))
	for _, raw := range rawArticles {
		normalized, err := europePmcNormalizeAnnotatedArticle(raw)
		if err != nil {
			return nil, err
		}
		articles = append(articles, normalized)
	}

	return map[string]any{
		"cursorMark":     europePmcNullableNumber(payload["cursorMark"]),
		"nextCursorMark": europePmcNullableNumber(payload["nextCursorMark"]),
		"articles":       articles,
		"rawArticles":    rawArticles,
	}, nil
}

func (e *europePMCExecutor) searchGrants(ctx context.Context, input map[string]any) (any, error) {
	query, err := europePmcRequiredString(input, "query")
	if err != nil {
		return nil, err
	}
	resultType := europePmcInputString(input, "resultType")
	if resultType == "" {
		resultType = "lite"
	}
	page, hasPage, err := providers.ProviderOptionalInt(input, "page")
	if err != nil {
		return nil, err
	}
	if !hasPage {
		page = 1
	}
	if page < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
	}

	path := "/get/query=" + europePmcEncodeComponent(query) +
		"&resultType=" + resultType +
		"&page=" + strconv.Itoa(page) +
		"&format=json"
	response, err := e.requestText(ctx, europePmcRequest{BaseURL: e.grantsBaseURL, Path: path, Accept: "*/*"})
	if err != nil {
		return nil, err
	}
	payload, err := europePmcObject(response)
	if err != nil {
		return nil, err
	}
	request := europePmcRecord(payload["Request"])
	rawResults := europePmcNestedRecordArray(payload["RecordList"], "Record")
	grants := make([]any, 0, len(rawResults))
	for _, raw := range rawResults {
		grants = append(grants, europePmcNormalizeGrant(raw))
	}
	hitCount, err := europePmcNonNegativeInteger(payload["HitCount"], "HitCount")
	if err != nil {
		return nil, err
	}
	queryOut := europePmcNullableString(request["Query"])
	if queryOut == nil {
		queryOut = query
	}
	resultTypeOut := europePmcNullableString(request["ResultType"])
	if resultTypeOut == nil {
		resultTypeOut = resultType
	}
	pageOut := europePmcInteger(request["Page"])
	if pageOut == nil {
		pageOut = page
	}

	return map[string]any{
		"hitCount":   hitCount,
		"query":      queryOut,
		"resultType": resultTypeOut,
		"page":       pageOut,
		"grants":     grants,
		"rawResults": rawResults,
	}, nil
}

func europePmcNormalizePublication(raw map[string]any) (map[string]any, error) {
	id, err := europePmcRequiredResponseString(raw["id"], "publication id")
	if err != nil {
		return nil, err
	}
	source, err := europePmcRequiredResponseString(raw["source"], "publication source")
	if err != nil {
		return nil, err
	}
	journalInfo := europePmcRecord(raw["journalInfo"])
	journal := europePmcRecord(journalInfo["journal"])

	return map[string]any{
		"id":                  id,
		"source":              source,
		"pmid":                europePmcNullableString(raw["pmid"]),
		"pmcid":               europePmcNullableString(raw["pmcid"]),
		"doi":                 europePmcNullableString(raw["doi"]),
		"title":               europePmcNullableString(raw["title"]),
		"authorString":        europePmcNullableString(raw["authorString"]),
		"journalTitle":        europePmcNullableString(journal["title"]),
		"journalAbbreviation": europePmcFirstNonNil(europePmcNullableString(journal["medlineAbbreviation"]), europePmcNullableString(journal["isoabbreviation"])),
		"publicationYear":     europePmcFirstNonNil(europePmcNullableInteger(raw["pubYear"]), europePmcNullableInteger(journalInfo["yearOfPublication"])),
		"publicationDate":     europePmcFirstNonNil(europePmcNullableString(raw["firstPublicationDate"]), europePmcNullableString(journalInfo["printPublicationDate"]), europePmcNullableString(raw["electronicPublicationDate"])),
		"abstractText":        europePmcNullableString(raw["abstractText"]),
		"citedByCount":        europePmcNullableInteger(raw["citedByCount"]),
		"isOpenAccess":        europePmcNullableYesNo(raw["isOpenAccess"]),
		"hasFullText":         europePmcNullableYesNo(raw["inEPMC"]),
		"hasReferences":       europePmcNullableYesNo(raw["hasReferences"]),
		"europePmcUrl":        "https://europepmc.org/article/" + europePmcEncodeComponent(source) + "/" + europePmcEncodeComponent(id),
		"raw":                 raw,
	}, nil
}

func europePmcNormalizeRelatedPublication(raw map[string]any) map[string]any {
	return map[string]any{
		"id":                  europePmcNullableString(raw["id"]),
		"source":              europePmcNullableString(raw["source"]),
		"citationType":        europePmcNullableString(raw["citationType"]),
		"title":               europePmcNullableString(raw["title"]),
		"authorString":        europePmcNullableString(raw["authorString"]),
		"journalAbbreviation": europePmcNullableString(raw["journalAbbreviation"]),
		"publicationYear":     europePmcNullableInteger(raw["pubYear"]),
		"volume":              europePmcNullableString(raw["volume"]),
		"issue":               europePmcNullableString(raw["issue"]),
		"pageInfo":            europePmcNullableString(raw["pageInfo"]),
		"citedByCount":        europePmcNullableInteger(raw["citedByCount"]),
		"citedOrder":          europePmcNullableInteger(raw["citedOrder"]),
		"matched":             europePmcNullableYesNo(raw["match"]),
		"raw":                 raw,
	}
}

func europePmcNormalizeEvaluation(raw map[string]any) map[string]any {
	evaluatorsList := europePmcRecord(raw["evaluatorsList"])

	return map[string]any{
		"id":             europePmcNullableInteger(raw["id"]),
		"title":          europePmcNullableString(raw["title"]),
		"doi":            europePmcNullableString(raw["doi"]),
		"url":            europePmcNullableString(raw["url"]),
		"dataOrigin":     europePmcNullableString(raw["dataOrigin"]),
		"platform":       europePmcNullableString(raw["platform"]),
		"type":           europePmcNullableString(raw["type"]),
		"evaluationDate": europePmcNullableString(raw["evaluationDate"]),
		"dateUpdated":    europePmcNullableString(raw["dateUpdated"]),
		"evaluators":     europePmcRecordArray(evaluatorsList["evaluator"]),
		"raw":            raw,
	}
}

func europePmcNormalizeArticleStatusUpdate(raw map[string]any) map[string]any {
	statusUpdates := europePmcOptionalStringArray(raw["statusUpdates"])
	if statusUpdates == nil {
		statusUpdates = []string{}
	}

	return map[string]any{
		"source":               europePmcNullableString(raw["src"]),
		"externalId":           europePmcNullableString(raw["extId"]),
		"title":                europePmcNullableString(raw["title"]),
		"firstPublicationDate": europePmcNullableString(raw["firstPublishDate"]),
		"statusUpdates":        statusUpdates,
		"links":                europePmcRecordArray(raw["links"]),
		"raw":                  raw,
	}
}

func europePmcNormalizeAnnotatedArticle(raw map[string]any) (map[string]any, error) {
	source, err := europePmcRequiredResponseString(raw["source"], "annotation article source")
	if err != nil {
		return nil, err
	}
	externalID, err := europePmcRequiredResponseString(raw["extId"], "annotation article identifier")
	if err != nil {
		return nil, err
	}
	annotations := europePmcRecordArray(raw["annotations"])
	normalized := make([]any, 0, len(annotations))
	for _, annotation := range annotations {
		normalized = append(normalized, europePmcNormalizeAnnotation(annotation))
	}

	return map[string]any{
		"source":      source,
		"externalId":  externalID,
		"pmcid":       europePmcNullableString(raw["pmcid"]),
		"fullTextIds": europePmcStringArray(raw["fullTextIdList"]),
		"annotations": normalized,
		"raw":         raw,
	}, nil
}

func europePmcNormalizeAnnotation(raw map[string]any) map[string]any {
	tags := europePmcRecordArray(raw["tags"])
	normalizedTags := make([]map[string]any, 0, len(tags))
	for _, tag := range tags {
		normalizedTags = append(normalizedTags, map[string]any{
			"name": europePmcNullableString(tag["name"]),
			"uri":  europePmcNullableString(tag["uri"]),
		})
	}

	return map[string]any{
		"id":        europePmcNullableString(raw["id"]),
		"type":      europePmcNullableString(raw["type"]),
		"subtype":   europePmcNullableString(raw["subType"]),
		"provider":  europePmcNullableString(raw["provider"]),
		"section":   europePmcNullableString(raw["section"]),
		"fileName":  europePmcNullableString(raw["fileName"]),
		"frequency": europePmcNullableInteger(raw["frequency"]),
		"prefix":    europePmcNullableString(raw["prefix"]),
		"exact":     europePmcNullableString(raw["exact"]),
		"postfix":   europePmcNullableString(raw["postfix"]),
		"tags":      normalizedTags,
		"raw":       raw,
	}
}

func europePmcNormalizeGrant(raw map[string]any) map[string]any {
	grant := europePmcRecordOrEmpty(raw["Grant"])
	funder := europePmcRecord(grant["Funder"])
	amount := europePmcRecord(grant["Amount"])

	abstracts := make([]map[string]any, 0)
	for _, abstract := range europePmcRecordOrArray(grant["Abstract"]) {
		for _, normalized := range europePmcNormalizeGrantAbstract(abstract) {
			abstracts = append(abstracts, normalized)
		}
	}
	investigators := make([]map[string]any, 0)
	for _, person := range europePmcRecordOrArray(raw["Person"]) {
		investigators = append(investigators, europePmcNormalizeInvestigator(person))
	}
	institutions := make([]map[string]any, 0)
	for _, institution := range europePmcRecordOrArray(raw["Institution"]) {
		institutions = append(institutions, europePmcNormalizeInstitution(institution))
	}

	return map[string]any{
		"id":            europePmcNullableString(grant["Id"]),
		"doi":           europePmcNullableString(grant["Doi"]),
		"title":         europePmcNullableString(grant["Title"]),
		"abstracts":     abstracts,
		"funderName":    europePmcNullableString(funder["Name"]),
		"funderDoi":     europePmcNullableString(funder["FundRefID"]),
		"grantType":     europePmcNullableString(grant["Type"]),
		"categories":    europePmcStringOrArray(grant["Category"]),
		"stream":        europePmcNullableString(grant["Stream"]),
		"startDate":     europePmcNullableString(grant["StartDate"]),
		"endDate":       europePmcNullableString(grant["EndDate"]),
		"amount":        europePmcNullableNumber(amount["value"]),
		"currency":      europePmcNullableString(amount["Currency"]),
		"investigators": investigators,
		"institutions":  institutions,
		"raw":           raw,
	}
}

func europePmcNormalizeGrantAbstract(raw map[string]any) []map[string]any {
	text := europePmcNullableString(raw["value"])
	if text == nil {
		return nil
	}

	return []map[string]any{{
		"text":     text,
		"language": europePmcNullableString(raw["Language"]),
		"type":     europePmcNullableString(raw["Type"]),
	}}
}

func europePmcNormalizeInvestigator(raw map[string]any) map[string]any {
	var orcid any
	for _, alias := range europePmcRecordOrArray(raw["Alias"]) {
		if strings.ToUpper(europePmcOptionalString(alias["Source"])) == "ORCID" {
			orcid = europePmcNullableString(alias["value"])
			break
		}
	}

	return map[string]any{
		"givenName":  europePmcNullableString(raw["GivenName"]),
		"familyName": europePmcNullableString(raw["FamilyName"]),
		"initials":   europePmcNullableString(raw["Initials"]),
		"title":      europePmcNullableString(raw["Title"]),
		"orcid":      orcid,
	}
}

func europePmcNormalizeInstitution(raw map[string]any) map[string]any {
	return map[string]any{
		"name":            europePmcNullableString(raw["Name"]),
		"rorId":           europePmcNullableString(raw["RORID"]),
		"rorOfficialName": europePmcNullableString(raw["RorOfficialName"]),
	}
}

func europePmcRequiredString(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

func europePmcRequiredResponseString(value any, field string) (string, error) {
	text := europePmcOptionalString(value)
	if text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Europe PMC returned a missing %s", field)
	}

	return text, nil
}

func europePmcInputString(input map[string]any, name string) string {
	return strings.TrimSpace(providers.ProviderOptionalString(input, name))
}

func europePmcOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func europePmcNullableString(value any) any {
	if text := europePmcOptionalString(value); text != "" {
		return text
	}

	return nil
}

func europePmcFirstNonNil(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}

	return nil
}

func europePmcOptionalInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		if !math.IsNaN(number) && !math.IsInf(number, 0) && number == math.Trunc(number) {
			return int(number), true
		}
	}

	return 0, false
}

func europePmcNullableInteger(value any) any {
	if number, ok := europePmcOptionalInteger(value); ok {
		return number
	}
	if text := europePmcOptionalString(value); text != "" {
		number, err := strconv.ParseFloat(text, 64)
		if err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) && number == math.Trunc(number) {
			return int(number)
		}
	}

	return nil
}

func europePmcNonNegativeInteger(value any, field string) (int, error) {
	parsed, ok := europePmcNullableInteger(value).(int)
	if !ok || parsed < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Europe PMC returned an invalid %s", field)
	}

	return parsed, nil
}

func europePmcNullableNumber(value any) any {
	switch number := value.(type) {
	case int:
		return float64(number)
	case float64:
		if !math.IsNaN(number) && !math.IsInf(number, 0) {
			return number
		}
	}
	if text := europePmcOptionalString(value); text != "" {
		number, err := strconv.ParseFloat(text, 64)
		if err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
			return number
		}
	}

	return nil
}

func europePmcInteger(value any) any {
	var number float64
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		number = typed
	default:
		text := europePmcOptionalString(value)
		if text == "" {
			return nil
		}
		parsed, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil
		}
		number = parsed
	}
	if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
		return nil
	}

	return int(number)
}

func europePmcNullableYesNo(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}
	switch strings.ToUpper(europePmcOptionalString(value)) {
	case "Y", "YES", "TRUE":
		return true
	case "N", "NO", "FALSE":
		return false
	}

	return nil
}

func europePmcBooleanString(value any) string {
	flag, ok := value.(bool)
	if !ok {
		return ""
	}
	if flag {
		return "Y"
	}

	return "N"
}

func europePmcFilter(value any) string {
	if flag, ok := value.(bool); ok && !flag {
		return "0"
	}

	return "1"
}

func europePmcFormatNumber(value float64) string {
	if value == math.Trunc(value) && math.Abs(value) < 1e21 {
		return strconv.FormatInt(int64(value), 10)
	}

	return strconv.FormatFloat(value, 'g', -1, 64)
}

func europePmcEncodeComponent(value string) string {
	const hexDigits = "0123456789ABCDEF"

	var builder strings.Builder
	for index := range len(value) {
		char := value[index]
		if (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') ||
			strings.IndexByte("-_.!~*'()", char) >= 0 {
			builder.WriteByte(char)
			continue
		}
		builder.WriteByte('%')
		builder.WriteByte(hexDigits[char>>4])
		builder.WriteByte(hexDigits[char&0x0F])
	}

	return builder.String()
}

func europePmcTextLength(value string) int {
	length := 0
	for _, char := range value {
		if char > 0xFFFF {
			length += 2
			continue
		}
		length++
	}

	return length
}

func europePmcArticleIDs(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids is required.")
	}
	ids := make([]any, 0, len(items))
	for _, item := range items {
		record := europePmcRecord(item)
		source, err := europePmcRequiredString(record, "source")
		if err != nil {
			return nil, err
		}
		id, err := europePmcRequiredString(record, "id")
		if err != nil {
			return nil, err
		}
		ids = append(ids, map[string]any{"src": source, "extId": id})
	}

	return ids, nil
}

func europePmcAnnotationArticleIDs(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "articles is required.")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		record := europePmcRecord(item)
		source, err := europePmcRequiredString(record, "source")
		if err != nil {
			return nil, err
		}
		id, err := europePmcRequiredString(record, "id")
		if err != nil {
			return nil, err
		}
		ids = append(ids, source+":"+id)
	}

	return ids, nil
}

func europePmcRecord(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func europePmcRecordOrEmpty(value any) map[string]any {
	if record := europePmcRecord(value); record != nil {
		return record
	}

	return map[string]any{}
}

func europePmcRecordArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func europePmcNestedRecordArray(value any, key string) []map[string]any {
	return europePmcRecordArray(europePmcRecord(value)[key])
}

func europePmcRecordOrArray(value any) []map[string]any {
	if items, ok := value.([]any); ok {
		records := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				records = append(records, record)
			}
		}

		return records
	}
	if record := europePmcRecord(value); record != nil {
		return []map[string]any{record}
	}

	return []map[string]any{}
}

func europePmcOptionalStringArray(value any) []string {
	switch items := value.(type) {
	case []string:
		result := make([]string, 0, len(items))
		for _, item := range items {
			if text := europePmcOptionalString(item); text != "" {
				result = append(result, text)
			}
		}
		if len(result) == 0 {
			return nil
		}

		return result
	case []any:
		result := make([]string, 0, len(items))
		for _, item := range items {
			if text := europePmcOptionalString(item); text != "" {
				result = append(result, text)
			}
		}
		if len(result) == 0 {
			return nil
		}

		return result
	default:
		return nil
	}
}

func europePmcStringArray(value any) []string {
	if items := europePmcOptionalStringArray(value); items != nil {
		return items
	}

	return []string{}
}

func europePmcStringOrArray(value any) []string {
	if items, ok := value.([]any); ok {
		result := make([]string, 0, len(items))
		for _, item := range items {
			if text := europePmcNullableString(item); text != nil {
				result = append(result, text.(string))
			}
		}

		return result
	}
	if text := europePmcNullableString(value); text != nil {
		return []string{text.(string)}
	}

	return []string{}
}
