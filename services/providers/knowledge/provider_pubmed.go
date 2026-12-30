package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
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
	pubmedToolName          = "openconnector"
	pubmedMaxJSONBytes      = 1 << 20
	pubmedMaxXMLBytes       = 10 << 20
	pubmedMaxRetries        = 2
	pubmedRetryAfterCap     = 30 * time.Second
	pubmedDefaultRetryDelay = 250 * time.Millisecond
)

// pubmedExecutor implements the PubMed actions across the NCBI E-utilities,
// the PubMed Citation Matcher and the PMC ID Converter.
type pubmedExecutor struct {
	client             *http.Client
	baseURL            string
	citationMatcherURL string
	idConverterURL     string
	sleep              func(context.Context, time.Duration) error
}

func NewPubmedExecutor() *pubmedExecutor {
	return &pubmedExecutor{
		client:             http.DefaultClient,
		baseURL:            "https://eutils.ncbi.nlm.nih.gov/entrez/eutils/",
		citationMatcherURL: "https://pubmed.ncbi.nlm.nih.gov/api/citmatch/",
		idConverterURL:     "https://pmc.ncbi.nlm.nih.gov/tools/idconv/api/v1/articles/",
	}
}

func (e *pubmedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "PubMed", true)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "pubmed.search_articles":
		return e.searchArticles(ctx, apiKey, req.Input)
	case "pubmed.match_citation":
		return e.matchCitation(ctx, apiKey, req.Input)
	case "pubmed.get_article":
		return e.getArticle(ctx, apiKey, req.Input)
	case "pubmed.get_articles":
		return e.getArticles(ctx, apiKey, req.Input)
	case "pubmed.find_related_articles":
		return e.findRelatedArticles(ctx, apiKey, req.Input)
	case "pubmed.get_citing_articles":
		return e.linkedArticles(ctx, apiKey, req.Input, "pubmed_pubmed_citedin")
	case "pubmed.get_article_references":
		return e.linkedArticles(ctx, apiKey, req.Input, "pubmed_pubmed_refs")
	case "pubmed.convert_article_ids":
		return e.convertArticleIDs(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// --- HTTP transport -------------------------------------------------------

type pubmedReply struct {
	body       []byte
	status     int
	retryAfter string
}

func (e *pubmedExecutor) fetch(ctx context.Context, method, target, accept string, form url.Values, maxBytes int) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		reply, err := e.once(ctx, method, target, accept, form, maxBytes)
		if err != nil {
			return nil, err
		}
		if reply.status >= 200 && reply.status < 300 {
			return reply.body, nil
		}
		if attempt < pubmedMaxRetries && (reply.status == http.StatusTooManyRequests || reply.status >= 500) {
			if err := e.pause(ctx, pubmedRetryDelay(reply.retryAfter, attempt)); err != nil {
				return nil, err
			}
			continue
		}

		return nil, pubmedStatusError(reply.body, reply.status)
	}
}

func (e *pubmedExecutor) once(ctx context.Context, method, target, accept string, form url.Values, maxBytes int) (pubmedReply, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, providers.ProviderRequestTimeout)
	defer cancel()

	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return pubmedReply{}, contract.Errorf(contract.ErrInvalidInput, "The PubMed request URL is invalid.")
	}
	request.Header.Set("accept", accept)
	request.Header.Set("user-agent", providers.ProviderUserAgent)
	if form != nil {
		request.Header.Set("content-type", "application/x-www-form-urlencoded")
	}

	response, err := providers.ProviderHTTPClient(ctx, client).Do(request)
	if err != nil {
		return pubmedReply{}, contract.Errorf(contract.ErrProviderRequest, "PubMed request failed: %s.", err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, int64(maxBytes)+1))
	if err != nil {
		return pubmedReply{}, contract.Errorf(contract.ErrProviderRequest, "Reading the PubMed response failed: %s.", err)
	}
	if len(raw) > maxBytes {
		return pubmedReply{}, contract.Errorf(contract.ErrProviderRequest, "The PubMed response exceeded %d bytes.", maxBytes)
	}

	return pubmedReply{body: raw, status: response.StatusCode, retryAfter: response.Header.Get("Retry-After")}, nil
}

func (e *pubmedExecutor) pause(ctx context.Context, delay time.Duration) error {
	sleep := e.sleep
	if sleep == nil {
		sleep = pubmedSleep
	}

	return sleep(ctx, delay)
}

// pubmedSleep waits out a retry delay, returning early when the request is
// canceled.
func pubmedSleep(ctx context.Context, delay time.Duration) error {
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

// pubmedRetryDelay reads Retry-After as seconds or an HTTP date, capped at 30s.
func pubmedRetryDelay(retryAfter string, attempt int) time.Duration {
	retryAfter = strings.TrimSpace(retryAfter)
	if retryAfter != "" {
		if seconds, err := strconv.ParseFloat(retryAfter, 64); err == nil && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds >= 0 {
			return time.Duration(math.Min(seconds*1000, float64(pubmedRetryAfterCap/time.Millisecond))) * time.Millisecond
		}
		if date, err := http.ParseTime(retryAfter); err == nil {
			delay := time.Until(date)
			if delay < 0 {
				delay = 0
			}
			if delay > pubmedRetryAfterCap {
				delay = pubmedRetryAfterCap
			}

			return delay
		}
	}

	return pubmedDefaultRetryDelay << attempt
}

func pubmedStatusError(raw []byte, status int) error {
	message := pubmedErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("PubMed request failed with HTTP %d.", status)
	}
	return providers.ProviderStatusError(status, message)
}

func pubmedErrorMessage(raw []byte) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ""
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed), &payload); err == nil && payload != nil {
		if direct, _ := payload["error"].(string); direct != "" {
			return direct
		}
		if errors, ok := payload["errors"].([]any); ok {
			parts := []string{}
			for _, item := range errors {
				if text, ok := item.(string); ok {
					parts = append(parts, text)
				}
			}
			if joined := strings.Join(parts, "; "); joined != "" {
				return joined
			}
		}
	}

	return pubmedTruncate(trimmed, 500)
}

func pubmedTruncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}

	return string(runes[:limit])
}

// --- E-utilities ----------------------------------------------------------

func (e *pubmedExecutor) eutils(ctx context.Context, apiKey, utility string, params url.Values, accept string, maxBytes int) ([]byte, error) {
	values := url.Values{}
	values.Set("db", "pubmed")
	values.Set("tool", pubmedToolName)
	for name, list := range params {
		for _, value := range list {
			values.Add(name, value)
		}
	}
	if apiKey != "" {
		values.Set("api_key", apiKey)
	}

	base := strings.TrimRight(e.baseURL, "/") + "/" + utility
	method, target := http.MethodGet, base+"?"+values.Encode()
	var form url.Values
	// Long search terms are sent as a form POST so the URL stays bounded.
	if utility == "esearch.fcgi" && len(params.Get("term")) > 500 {
		method, target, form = http.MethodPost, base, values
	}

	raw, err := e.fetch(ctx, method, target, accept, form, maxBytes)
	if err != nil {
		// Transport errors quote the request URL, which carries api_key.
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return raw, nil
}

func (e *pubmedExecutor) eutilsJSON(ctx context.Context, apiKey, utility string, params url.Values) (map[string]any, error) {
	params.Set("retmode", "json")
	raw, err := e.eutils(ctx, apiKey, utility, params, "application/json", pubmedMaxJSONBytes)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "PubMed "+utility+" response")
	if err != nil {
		return nil, err
	}

	return payload, nil
}

func (e *pubmedExecutor) searchArticles(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	offset, _, err := providers.ProviderOptionalInt(input, "offset")
	if err != nil {
		return nil, err
	}
	if offset < 0 || offset > 9999 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be between 0 and 9999.")
	}
	limit, found, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return nil, err
	}
	if !found {
		limit = 10
	}
	if limit < 1 || limit > 50 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 50.")
	}
	if offset+limit > 10000 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "offset plus limit must not exceed 10000 for PubMed searches.")
	}

	params := url.Values{}
	params.Set("term", query)
	params.Set("retstart", strconv.Itoa(offset))
	params.Set("retmax", strconv.Itoa(limit))
	sort := providers.ProviderOptionalString(input, "sort")
	if sort != "" {
		upstream, ok := pubmedSortValues[sort]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sort is not supported by PubMed.")
		}
		params.Set("sort", upstream)
	}
	from, to, err := pubmedPublicationDateRange(input["publicationDateRange"])
	if err != nil {
		return nil, err
	}
	if from != "" || to != "" {
		params.Set("datetype", "pdat")
		params.Set("mindate", pubmedFormatDate(from))
		params.Set("maxdate", pubmedFormatDate(to))
	}

	payload, err := e.eutilsJSON(ctx, apiKey, "esearch.fcgi", params)
	if err != nil {
		return nil, err
	}
	result, err := pubmedRequiredObject(payload, "esearchresult", "PubMed esearchresult")
	if err != nil {
		return nil, err
	}
	pmids, err := pubmedRequiredStringArray(result, "idlist", "PubMed search idlist")
	if err != nil {
		return nil, err
	}
	total, err := pubmedIntegerString(result["count"], "PubMed search count")
	if err != nil {
		return nil, err
	}

	queryTranslation := any(nil)
	if translation, ok := result["querytranslation"].(string); ok {
		queryTranslation = translation
	}
	articles := []any{}
	if len(pmids) > 0 {
		articles, err = e.fetchArticles(ctx, apiKey, pmids)
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{
		"total":            total,
		"offset":           offset,
		"limit":            limit,
		"queryTranslation": queryTranslation,
		"articles":         articles,
	}, nil
}

var pubmedSortValues = map[string]string{
	"first_author":     "Author",
	"journal":          "JournalName",
	"publication_date": "pub date",
	"relevance":        "relevance",
}

func pubmedPublicationDateRange(value any) (string, string, error) {
	if value == nil {
		return "", "", nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "publicationDateRange must be an object.")
	}
	from, err := providers.ProviderInputString(record, "from")
	if err != nil {
		return "", "", err
	}
	to, err := providers.ProviderInputString(record, "to")
	if err != nil {
		return "", "", err
	}
	if from > to {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "publicationDateRange.from must not be after publicationDateRange.to.")
	}

	return from, to, nil
}

func pubmedFormatDate(value string) string {
	return strings.ReplaceAll(value, "-", "/")
}

func (e *pubmedExecutor) getArticle(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	pmid, err := pubmedPmid(input["pmid"], "pmid")
	if err != nil {
		return nil, err
	}
	articles, err := e.fetchArticles(ctx, apiKey, []string{pmid})
	if err != nil {
		return nil, err
	}
	if len(articles) == 0 {
		return map[string]any{"found": false, "article": nil}, nil
	}

	return map[string]any{"found": true, "article": articles[0]}, nil
}

func (e *pubmedExecutor) getArticles(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	pmids, err := pubmedPmidArray(input["pmids"])
	if err != nil {
		return nil, err
	}
	articles, err := e.fetchArticles(ctx, apiKey, pmids)
	if err != nil {
		return nil, err
	}
	returned := map[string]bool{}
	for _, article := range articles {
		if record, ok := article.(map[string]any); ok {
			if pmid, ok := record["pmid"].(string); ok {
				returned[pmid] = true
			}
		}
	}
	notFound := []string{}
	for _, pmid := range pmids {
		if !returned[pmid] {
			notFound = append(notFound, pmid)
		}
	}

	return map[string]any{"articles": articles, "notFoundPmids": notFound}, nil
}

func (e *pubmedExecutor) findRelatedArticles(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	sourcePmid, err := pubmedPmid(input["pmid"], "pmid")
	if err != nil {
		return nil, err
	}
	limit, err := pubmedLimit(input["limit"])
	if err != nil {
		return nil, err
	}

	payload, err := e.eutilsJSON(ctx, apiKey, "elink.fcgi", url.Values{
		"dbfrom":   {"pubmed"},
		"id":       {sourcePmid},
		"linkname": {"pubmed_pubmed"},
		"cmd":      {"neighbor"},
	})
	if err != nil {
		return nil, err
	}
	linked, err := pubmedLinkedPmids(payload, "pubmed_pubmed", "PubMed related article links")
	if err != nil {
		return nil, err
	}
	pmids := []string{}
	for _, pmid := range linked {
		if pmid != sourcePmid {
			pmids = append(pmids, pmid)
		}
		if len(pmids) >= limit {
			break
		}
	}
	articles := []any{}
	if len(pmids) > 0 {
		articles, err = e.fetchArticles(ctx, apiKey, pmids)
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{"sourcePmid": sourcePmid, "articles": articles}, nil
}

func (e *pubmedExecutor) linkedArticles(ctx context.Context, apiKey string, input map[string]any, linkName string) (any, error) {
	sourcePmid, err := pubmedPmid(input["pmid"], "pmid")
	if err != nil {
		return nil, err
	}
	limit, err := pubmedLimit(input["limit"])
	if err != nil {
		return nil, err
	}

	payload, err := e.eutilsJSON(ctx, apiKey, "elink.fcgi", url.Values{
		"dbfrom":   {"pubmed"},
		"id":       {sourcePmid},
		"linkname": {linkName},
		"cmd":      {"neighbor"},
	})
	if err != nil {
		return nil, err
	}
	linked, err := pubmedLinkedPmids(payload, linkName, "PubMed "+linkName+" links")
	if err != nil {
		return nil, err
	}
	if len(linked) > limit {
		linked = linked[:limit]
	}
	articles := []any{}
	if len(linked) > 0 {
		articles, err = e.fetchArticles(ctx, apiKey, linked)
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{"sourcePmid": sourcePmid, "articles": articles}, nil
}

func (e *pubmedExecutor) matchCitation(ctx context.Context, apiKey string, input map[string]any) (any, error) {
	citation, err := providers.ProviderInputString(input, "citation")
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.citationMatcherURL, "/") + "?method=heuristic&raw-text=" + url.QueryEscape(citation)
	raw, err := e.fetch(ctx, http.MethodGet, target, "application/json", nil, pubmedMaxJSONBytes)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "PubMed Citation Matcher response")
	if err != nil {
		return nil, err
	}
	if success, _ := payload["success"].(bool); !success {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed Citation Matcher reported an unsuccessful response.")
	}
	result, err := pubmedRequiredObject(payload, "result", "PubMed Citation Matcher result")
	if err != nil {
		return nil, err
	}
	pmids, err := pubmedCitationPmids(result["uids"])
	if err != nil {
		return nil, err
	}
	articles := []any{}
	if len(pmids) > 0 {
		articles, err = e.fetchArticles(ctx, apiKey, pmids)
		if err != nil {
			return nil, err
		}
	}

	return map[string]any{"matched": len(pmids) > 0, "articles": articles}, nil
}

func (e *pubmedExecutor) convertArticleIDs(ctx context.Context, input map[string]any) (any, error) {
	ids, err := pubmedArticleIDs(input["ids"])
	if err != nil {
		return nil, err
	}
	idType, err := providers.ProviderInputString(input, "idType")
	if err != nil {
		return nil, err
	}
	switch idType {
	case "doi", "mid", "pmcid", "pmid":
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "idType must be doi, mid, pmcid, or pmid.")
	}

	values := url.Values{}
	values.Set("ids", strings.Join(ids, ","))
	values.Set("idtype", idType)
	values.Set("format", "json")
	values.Set("tool", pubmedToolName)
	target := strings.TrimRight(e.idConverterURL, "/") + "?" + values.Encode()
	raw, err := e.fetch(ctx, http.MethodGet, target, "application/json", nil, pubmedMaxJSONBytes)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObject(raw, "PMC ID Converter response")
	if err != nil {
		return nil, err
	}
	records, err := pubmedObjectArray(payload["records"], "PMC ID Converter records")
	if err != nil {
		return nil, err
	}

	converted := make([]any, 0, len(records))
	for index, record := range records {
		requested, ok := pubmedOptionalIdentifier(record["requested-id"]).(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "PMC ID Converter records[%d].requested-id is malformed.", index)
		}
		converted = append(converted,
			map[string]any{
				"requestedId": requested,
				"pmid":        pubmedOptionalIdentifier(record["pmid"]),
				"pmcid":       pubmedOptionalString(record["pmcid"]),
				"doi":         pubmedOptionalString(record["doi"]),
				"mid":         pubmedOptionalString(record["mid"]),
				"error":       pubmedOptionalString(record["errmsg"]),
			})
	}

	return map[string]any{"records": converted}, nil
}

func (e *pubmedExecutor) fetchArticles(ctx context.Context, apiKey string, pmids []string) ([]any, error) {
	raw, err := e.eutils(ctx, apiKey, "efetch.fcgi", url.Values{
		"id":      {strings.Join(pmids, ",")},
		"retmode": {"xml"},
	}, "application/xml, text/xml", pubmedMaxXMLBytes)
	if err != nil {
		return nil, err
	}

	return pubmedParseArticleSet(raw)
}

// --- Input readers --------------------------------------------------------

func pubmedPmid(value any, field string) (string, error) {
	pmid, ok := value.(string)
	if !ok || pmid == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	for _, char := range pmid {
		if char < '0' || char > '9' {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain only digits.", field)
		}
	}

	return pmid, nil
}

func pubmedPmidArray(value any) ([]string, error) {
	list, err := pubmedAnyArray(value)
	if err != nil || len(list) == 0 || len(list) > 50 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "pmids must contain between 1 and 50 PubMed IDs.")
	}
	pmids := make([]string, 0, len(list))
	for index, item := range list {
		pmid, err := pubmedPmid(item, fmt.Sprintf("pmids[%d]", index))
		if err != nil {
			return nil, err
		}
		pmids = append(pmids, pmid)
	}

	return pmids, nil
}

func pubmedLimit(value any) (int, error) {
	input := map[string]any{"limit": value}
	limit, found, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return 0, err
	}
	if !found {
		limit = 10
	}
	if limit < 1 || limit > 50 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 50.")
	}

	return limit, nil
}

func pubmedArticleIDs(value any) ([]string, error) {
	list, err := pubmedAnyArray(value)
	if err != nil || len(list) == 0 || len(list) > 200 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids must contain between 1 and 200 article identifiers.")
	}
	ids := make([]string, 0, len(list))
	for index, item := range list {
		id, ok := item.(string)
		if !ok || strings.TrimSpace(id) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids[%d] must be a non-empty string.", index)
		}
		ids = append(ids, id)
	}

	return ids, nil
}

// pubmedAnyArray accepts a decoded JSON array or a direct []string.
func pubmedAnyArray(value any) ([]any, error) {
	switch list := value.(type) {
	case []any:
		return list, nil
	case []string:
		items := make([]any, len(list))
		for index, item := range list {
			items[index] = item
		}

		return items, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "value must be an array.")
	}
}

// --- Response readers -----------------------------------------------------

func pubmedRequiredObject(payload map[string]any, field, label string) (map[string]any, error) {
	value, exists := payload[field]
	if !exists {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing.", label)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func pubmedRequiredStringArray(payload map[string]any, field, label string) ([]string, error) {
	value, exists := payload[field]
	if !exists {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing.", label)
	}
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array of strings.", label)
	}
	values := make([]string, 0, len(list))
	for _, item := range list {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array of strings.", label)
		}
		values = append(values, text)
	}

	return values, nil
}

func pubmedObjectArray(value any, label string) ([]map[string]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array of objects.", label)
	}
	records := make([]map[string]any, 0, len(list))
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array of objects.", label)
		}
		records = append(records, record)
	}

	return records, nil
}

func pubmedLinkedPmids(payload map[string]any, linkName, label string) ([]string, error) {
	value, exists := payload["linksets"]
	if !exists || value == nil {
		return []string{}, nil
	}
	linksets, err := pubmedObjectArray(value, label+" linkset")
	if err != nil {
		return nil, err
	}
	for _, linkset := range linksets {
		databases, exists := linkset["linksetdbs"]
		if !exists || databases == nil {
			continue
		}
		entries, err := pubmedObjectArray(databases, label+" database")
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if name, _ := entry["linkname"].(string); name != linkName {
				continue
			}
			return pubmedRequiredStringArray(entry, "links", label)
		}
	}

	return []string{}, nil
}

func pubmedCitationPmids(value any) ([]string, error) {
	records, err := pubmedObjectArray(value, "PubMed Citation Matcher UIDs")
	if err != nil {
		return nil, err
	}
	pmids := make([]string, 0, len(records))
	for index, record := range records {
		pmid, err := pubmedPmid(record["pubmed"], fmt.Sprintf("PubMed Citation Matcher UIDs[%d].pubmed", index))
		if err != nil {
			return nil, err
		}
		pmids = append(pmids, pmid)
	}

	return pmids, nil
}

func pubmedOptionalIdentifier(value any) any {
	switch item := value.(type) {
	case float64:
		if item == math.Trunc(item) && item >= 0 && item <= 1<<53 {
			return strconv.FormatInt(int64(item), 10)
		}

		return nil
	case string:
		if item != "" {
			return item
		}

		return nil
	default:
		return nil
	}
}

func pubmedOptionalString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func pubmedIntegerString(value any, label string) (int, error) {
	text, _ := value.(string)
	parsed, err := strconv.Atoi(text)
	if err != nil || parsed < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s is malformed.", label)
	}

	return parsed, nil
}

// --- XML parsing ----------------------------------------------------------

// pubmedXMLElement is an order-preserving XML element: content keeps character
// data and child elements interleaved so text extraction matches the document.
type pubmedXMLElement struct {
	name    string
	attrs   map[string]string
	content []any // string or *pubmedXMLElement
}

func pubmedParseXML(raw []byte) (*pubmedXMLElement, error) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity
	var root *pubmedXMLElement
	var stack []*pubmedXMLElement
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			element := &pubmedXMLElement{name: value.Name.Local, attrs: make(map[string]string, len(value.Attr))}
			for _, attribute := range value.Attr {
				element.attrs[attribute.Name.Local] = attribute.Value
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.content = append(parent.content, element)
			} else {
				root = element
			}
			stack = append(stack, element)
		case xml.CharData:
			if len(stack) > 0 {
				current := stack[len(stack)-1]
				current.content = append(current.content, string(value))
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if root == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed returned an empty XML document.")
	}

	return root, nil
}

func (n *pubmedXMLElement) children(name string) []*pubmedXMLElement {
	if n == nil {
		return nil
	}
	children := []*pubmedXMLElement{}
	for _, item := range n.content {
		child, ok := item.(*pubmedXMLElement)
		if ok && child.name == name {
			children = append(children, child)
		}
	}

	return children
}

func (n *pubmedXMLElement) first(name string) *pubmedXMLElement {
	children := n.children(name)
	if len(children) == 0 {
		return nil
	}

	return children[0]
}

func (n *pubmedXMLElement) attr(name string) string {
	if n == nil {
		return ""
	}

	return n.attrs[name]
}

func (n *pubmedXMLElement) text() string {
	if n == nil {
		return ""
	}
	var builder strings.Builder
	for _, item := range n.content {
		pubmedCollectText(&builder, item)
	}

	return strings.Join(strings.Fields(builder.String()), " ")
}

func pubmedCollectText(builder *strings.Builder, value any) {
	switch item := value.(type) {
	case string:
		builder.WriteString(item)
	case *pubmedXMLElement:
		for _, child := range item.content {
			pubmedCollectText(builder, child)
		}
	}
}

func (n *pubmedXMLElement) childText(name string) string {
	return n.first(name).text()
}

func (n *pubmedXMLElement) childTexts(name string) []string {
	values := []string{}
	for _, child := range n.children(name) {
		if text := child.text(); text != "" {
			values = append(values, text)
		}
	}

	return values
}

func pubmedParseArticleSet(raw []byte) ([]any, error) {
	root, err := pubmedParseXML(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed returned malformed article XML.")
	}
	if root.name != "PubmedArticleSet" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed returned an article response without PubmedArticleSet.")
	}

	articles := []any{}
	for _, item := range root.content {
		element, ok := item.(*pubmedXMLElement)
		if !ok {
			continue
		}
		switch element.name {
		case "PubmedArticle":
			article, err := pubmedParseArticle(element)
			if err != nil {
				return nil, err
			}
			articles = append(articles, article)
		case "PubmedBookArticle":
			article, err := pubmedParseBookArticle(element)
			if err != nil {
				return nil, err
			}
			articles = append(articles, article)
		}
	}

	return articles, nil
}

func pubmedParseArticle(element *pubmedXMLElement) (map[string]any, error) {
	citation := element.first("MedlineCitation")
	if citation == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed article is missing MedlineCitation.")
	}
	article := citation.first("Article")
	if article == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed citation is missing Article.")
	}
	pmid := citation.childText("PMID")
	if pmid == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed citation is missing PMID.")
	}

	journal := article.first("Journal")
	identifiers := pubmedArticleIdentifiers(element)

	return pubmedArticleRecord(pubmedArticleRecordOptions{
		pmid:             pmid,
		title:            article.childText("ArticleTitle"),
		abstractParent:   article,
		authorsParent:    article,
		journal:          pubmedReadJournal(journal),
		publicationDate:  pubmedReadPublicationDate(journal),
		publicationTypes: article.first("PublicationTypeList").childTexts("PublicationType"),
		meshTerms:        pubmedReadMeshTerms(citation),
		keywords:         pubmedReadKeywords(citation),
		languages:        article.childTexts("Language"),
		doi:              pubmedFirstIdentifier(identifiers, "doi", pubmedReadElectronicDoi(article)),
		pmcid:            pubmedFirstIdentifier(identifiers, "pmc", ""),
	}), nil
}

func pubmedParseBookArticle(element *pubmedXMLElement) (map[string]any, error) {
	document := element.first("BookDocument")
	if document == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed book article is missing BookDocument.")
	}
	book := document.first("Book")
	if book == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed book document is missing Book.")
	}
	pmid := document.childText("PMID")
	if pmid == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PubMed book document is missing PMID.")
	}

	identifiers := map[string]string{}
	pubmedAddIdentifiers(identifiers, document.first("ArticleIdList"))
	if bookData := element.first("PubmedBookData"); bookData != nil {
		pubmedAddIdentifiers(identifiers, bookData.first("ArticleIdList"))
	}

	title := document.childText("ArticleTitle")
	if title == "" {
		title = book.childText("BookTitle")
	}

	return pubmedArticleRecord(pubmedArticleRecordOptions{
		pmid:           pmid,
		title:          title,
		abstractParent: document,
		authorsParent:  document,
		journal: map[string]any{
			"title":        pubmedNullable(book.childText("BookTitle")),
			"abbreviation": nil,
			"issn":         nil,
			"volume":       pubmedNullable(book.childText("Volume")),
			"issue":        nil,
		},
		publicationDate:  pubmedReadDate(book.first("PubDate")),
		publicationTypes: document.childTexts("PublicationType"),
		meshTerms:        []string{},
		keywords:         pubmedReadKeywords(document),
		languages:        document.childTexts("Language"),
		doi:              pubmedFirstIdentifier(identifiers, "doi", pubmedReadElectronicDoi(book)),
		pmcid:            pubmedFirstIdentifier(identifiers, "pmc", ""),
	}), nil
}

type pubmedArticleRecordOptions struct {
	pmid             string
	title            string
	abstractParent   *pubmedXMLElement
	authorsParent    *pubmedXMLElement
	journal          map[string]any
	publicationDate  any
	publicationTypes []string
	meshTerms        []string
	keywords         []string
	languages        []string
	doi              string
	pmcid            string
}

func pubmedArticleRecord(options pubmedArticleRecordOptions) map[string]any {
	var pmcURL any
	if options.pmcid != "" {
		pmcURL = "https://pmc.ncbi.nlm.nih.gov/articles/" + options.pmcid + "/"
	}

	return map[string]any{
		"pmid":             options.pmid,
		"title":            options.title,
		"abstract":         pubmedReadAbstract(options.abstractParent),
		"authors":          pubmedReadAuthors(options.authorsParent),
		"journal":          options.journal,
		"publicationDate":  options.publicationDate,
		"publicationTypes": options.publicationTypes,
		"meshTerms":        options.meshTerms,
		"keywords":         options.keywords,
		"languages":        options.languages,
		"doi":              pubmedNullable(options.doi),
		"pmcid":            pubmedNullable(options.pmcid),
		"pubmedUrl":        "https://pubmed.ncbi.nlm.nih.gov/" + options.pmid + "/",
		"pmcUrl":           pmcURL,
	}
}

func pubmedReadAbstract(parent *pubmedXMLElement) []any {
	abstract := parent.first("Abstract")
	if abstract == nil {
		return []any{}
	}
	sections := []any{}
	for _, section := range abstract.children("AbstractText") {
		text := section.text()
		if text == "" {
			continue
		}
		label := section.attr("Label")
		if label == "" {
			label = section.attr("NlmCategory")
		}
		sections = append(sections, map[string]any{"label": pubmedNullable(label), "text": text})
	}

	return sections
}

func pubmedReadAuthors(parent *pubmedXMLElement) []any {
	authorList := parent.first("AuthorList")
	if authorList == nil {
		return []any{}
	}
	authors := []any{}
	for _, author := range authorList.children("Author") {
		collective := author.childText("CollectiveName")
		family := author.childText("LastName")
		given := author.childText("ForeName")
		if given == "" {
			given = author.childText("Initials")
		}
		name := collective
		if name == "" {
			name = strings.TrimSpace(strings.Join(pubmedNonEmpty(given, family), " "))
		}
		if name == "" {
			continue
		}

		orcid := any(nil)
		for _, identifier := range author.children("Identifier") {
			if strings.EqualFold(identifier.attr("Source"), "orcid") {
				if text := identifier.text(); text != "" {
					orcid = text
				}
				break
			}
		}
		affiliations := []string{}
		for _, info := range author.children("AffiliationInfo") {
			if affiliation := info.childText("Affiliation"); affiliation != "" {
				affiliations = append(affiliations, affiliation)
			}
		}
		authors = append(authors, map[string]any{"name": name, "orcid": orcid, "affiliations": affiliations})
	}

	return authors
}

func pubmedNonEmpty(values ...string) []string {
	kept := []string{}
	for _, value := range values {
		if value != "" {
			kept = append(kept, value)
		}
	}

	return kept
}

func pubmedReadJournal(journal *pubmedXMLElement) map[string]any {
	issue := journal.first("JournalIssue")

	return map[string]any{
		"title":        pubmedNullable(journal.childText("Title")),
		"abbreviation": pubmedNullable(journal.childText("ISOAbbreviation")),
		"issn":         pubmedNullable(journal.childText("ISSN")),
		"volume":       pubmedNullable(issue.childText("Volume")),
		"issue":        pubmedNullable(issue.childText("Issue")),
	}
}

func pubmedReadPublicationDate(journal *pubmedXMLElement) any {
	issue := journal.first("JournalIssue")

	return pubmedReadDate(issue.first("PubDate"))
}

func pubmedReadDate(date *pubmedXMLElement) any {
	if date == nil {
		return nil
	}
	if medline := date.childText("MedlineDate"); medline != "" {
		return medline
	}
	year := date.childText("Year")
	if year == "" {
		return nil
	}
	if season := date.childText("Season"); season != "" {
		return year + " " + season
	}
	parts := []string{year}
	if month := pubmedNormalizeMonth(date.childText("Month")); month != "" {
		parts = append(parts, month)
	}
	if day := pubmedNormalizeDay(date.childText("Day")); day != "" {
		parts = append(parts, day)
	}

	return strings.Join(parts, "-")
}

var pubmedMonthNumbers = map[string]string{
	"jan": "01", "feb": "02", "mar": "03", "apr": "04", "may": "05", "jun": "06",
	"jul": "07", "aug": "08", "sep": "09", "oct": "10", "nov": "11", "dec": "12",
}

func pubmedNormalizeMonth(value string) string {
	if value == "" {
		return ""
	}
	if digits := len(value); digits == 1 || digits == 2 {
		if number, err := strconv.Atoi(value); err == nil {
			return fmt.Sprintf("%02d", number)
		}
	}
	prefix := strings.ToLower(value)
	if len(prefix) > 3 {
		prefix = prefix[:3]
	}

	return pubmedMonthNumbers[prefix]
}

func pubmedNormalizeDay(value string) string {
	if len(value) == 0 || len(value) > 2 {
		return ""
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return ""
	}

	return fmt.Sprintf("%02d", number)
}

func pubmedReadMeshTerms(citation *pubmedXMLElement) []string {
	headings := citation.first("MeshHeadingList")
	terms := []string{}
	for _, heading := range headings.children("MeshHeading") {
		if term := heading.childText("DescriptorName"); term != "" {
			terms = append(terms, term)
		}
	}

	return terms
}

func pubmedReadKeywords(parent *pubmedXMLElement) []string {
	keywords := []string{}
	for _, list := range parent.children("KeywordList") {
		keywords = append(keywords, list.childTexts("Keyword")...)
	}

	return keywords
}

func pubmedArticleIdentifiers(element *pubmedXMLElement) map[string]string {
	identifiers := map[string]string{}
	if data := element.first("PubmedData"); data != nil {
		pubmedAddIdentifiers(identifiers, data.first("ArticleIdList"))
	}

	return identifiers
}

func pubmedAddIdentifiers(identifiers map[string]string, list *pubmedXMLElement) {
	for _, identifier := range list.children("ArticleId") {
		kind := strings.ToLower(identifier.attr("IdType"))
		value := identifier.text()
		if kind != "" && value != "" {
			identifiers[kind] = value
		}
	}
}

func pubmedReadElectronicDoi(article *pubmedXMLElement) string {
	for _, location := range article.children("ELocationID") {
		if strings.EqualFold(location.attr("EIdType"), "doi") {
			return location.text()
		}
	}

	return ""
}

func pubmedFirstIdentifier(identifiers map[string]string, kind, fallback string) string {
	if value := identifiers[kind]; value != "" {
		return value
	}

	return fallback
}

func pubmedNullable(value string) any {
	if value == "" {
		return nil
	}

	return value
}
