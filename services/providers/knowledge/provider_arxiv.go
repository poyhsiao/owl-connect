package knowledge

import (
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const (
	arxivDefaultMaxResults = 10
	arxivMaxStartIndex     = 30000
	arxivMaxResultCount    = 100
)

// arxivExecutor implements the arXiv Atom API actions.
type arxivExecutor struct {
	client  *http.Client
	baseURL string
}

func NewArxivExecutor() *arxivExecutor {
	return &arxivExecutor{client: http.DefaultClient, baseURL: "https://export.arxiv.org/api"}
}

func (e *arxivExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "arxiv.search_papers":
		return e.searchPapers(ctx, req.Input)
	case "arxiv.search_by_author":
		return e.searchByField(ctx, req.Input, "author", "au")
	case "arxiv.search_by_title":
		return e.searchByField(ctx, req.Input, "title", "ti")
	case "arxiv.search_by_abstract":
		return e.searchByField(ctx, req.Input, "abstractQuery", "abs")
	case "arxiv.search_by_all_fields":
		return e.searchByAllFields(ctx, req.Input)
	case "arxiv.get_paper":
		return e.getPaper(ctx, req.Input)
	case "arxiv.get_papers":
		return e.getPapers(ctx, req.Input)
	case "arxiv.list_recent_papers":
		return e.listRecentPapers(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// arxivQueryOptions mirrors the upstream QueryOptions object.
type arxivQueryOptions struct {
	searchQuery string
	idList      []string
	start       int
	maxResults  int
	sortBy      string
	sortOrder   string
}

func (e *arxivExecutor) searchPapers(ctx context.Context, input map[string]any) (any, error) {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	options, err := arxivSearchOptions(input)
	if err != nil {
		return nil, err
	}
	options.searchQuery = strings.TrimSpace(query)

	return e.query(ctx, options)
}

func (e *arxivExecutor) searchByField(ctx context.Context, input map[string]any, field, prefix string) (any, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return nil, err
	}
	options, err := arxivSearchOptions(input)
	if err != nil {
		return nil, err
	}
	options.searchQuery = prefix + ":" + arxivFormatFieldValue(value)

	return e.query(ctx, options)
}

func (e *arxivExecutor) searchByAllFields(ctx context.Context, input map[string]any) (any, error) {
	parts := make([]string, 0, 5)
	for _, field := range []struct{ name, prefix string }{
		{"query", "all"},
		{"author", "au"},
		{"title", "ti"},
		{"abstractQuery", "abs"},
		{"category", "cat"},
	} {
		value := strings.TrimSpace(providers.ProviderOptionalString(input, field.name))
		if value != "" {
			parts = append(parts, field.prefix+":"+arxivFormatFieldValue(value))
		}
	}
	if len(parts) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one search field is required.")
	}

	options, err := arxivSearchOptions(input)
	if err != nil {
		return nil, err
	}
	options.searchQuery = strings.Join(parts, " AND ")

	return e.query(ctx, options)
}

func (e *arxivExecutor) getPaper(ctx context.Context, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}

	result, err := e.query(ctx, arxivQueryOptions{idList: []string{strings.TrimSpace(id)}, maxResults: 1})
	if err != nil {
		return nil, err
	}
	papers, _ := result["papers"].([]any)
	out := map[string]any{"found": len(papers) > 0, "paper": nil}
	if len(papers) > 0 {
		out["paper"] = papers[0]
	}

	return out, nil
}

func (e *arxivExecutor) getPapers(ctx context.Context, input map[string]any) (any, error) {
	ids, err := arxivStringArray(input, "ids")
	if err != nil {
		return nil, err
	}
	maxResults, err := arxivMaxResults(input, len(ids))
	if err != nil {
		return nil, err
	}

	return e.query(ctx, arxivQueryOptions{idList: ids, maxResults: maxResults})
}

func (e *arxivExecutor) listRecentPapers(ctx context.Context, input map[string]any) (any, error) {
	category, err := providers.ProviderInputString(input, "category")
	if err != nil {
		return nil, err
	}
	start, err := arxivStart(input)
	if err != nil {
		return nil, err
	}
	maxResults, err := arxivMaxResults(input, arxivDefaultMaxResults)
	if err != nil {
		return nil, err
	}
	sortOrder := arxivOptionalSortOrder(input)
	if sortOrder == "" {
		sortOrder = "descending"
	}

	return e.query(ctx, arxivQueryOptions{
		searchQuery: "cat:" + strings.TrimSpace(category),
		start:       start,
		maxResults:  maxResults,
		sortBy:      "submittedDate",
		sortOrder:   sortOrder,
	})
}

func arxivSearchOptions(input map[string]any) (arxivQueryOptions, error) {
	start, err := arxivStart(input)
	if err != nil {
		return arxivQueryOptions{}, err
	}
	maxResults, err := arxivMaxResults(input, arxivDefaultMaxResults)
	if err != nil {
		return arxivQueryOptions{}, err
	}

	return arxivQueryOptions{
		start:      start,
		maxResults: maxResults,
		sortBy:     arxivOptionalSortBy(input),
		sortOrder:  arxivOptionalSortOrder(input),
	}, nil
}

func arxivStart(input map[string]any) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "start")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	if value < 0 || value > arxivMaxStartIndex {
		return 0, contract.Errorf(contract.ErrInvalidInput, "start must be between 0 and %d.", arxivMaxStartIndex)
	}

	return value, nil
}

func arxivMaxResults(input map[string]any, fallback int) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "maxResults")
	if err != nil {
		return 0, err
	}
	if !ok {
		return fallback, nil
	}
	if value < 1 || value > arxivMaxResultCount {
		return 0, contract.Errorf(contract.ErrInvalidInput, "maxResults must be between 1 and %d.", arxivMaxResultCount)
	}

	return value, nil
}

func arxivOptionalSortBy(input map[string]any) string {
	switch value, _ := input["sortBy"].(string); value {
	case "relevance", "lastUpdatedDate", "submittedDate":
		return value
	default:
		return ""
	}
}

func arxivOptionalSortOrder(input map[string]any) string {
	switch value, _ := input["sortOrder"].(string); value {
	case "ascending", "descending":
		return value
	default:
		return ""
	}
}

func arxivStringArray(input map[string]any, name string) ([]string, error) {
	items := make([]string, 0, 4)
	switch value := input[name].(type) {
	case []any:
		for _, item := range value {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
			}
			items = append(items, strings.TrimSpace(text))
		}
	case []string:
		for _, text := range value {
			if strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
			}
			items = append(items, strings.TrimSpace(text))
		}
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
	}
	if len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of strings.", name)
	}
	if len(items) > arxivMaxResultCount {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain at most %d entries.", name, arxivMaxResultCount)
	}

	return items, nil
}

// arxivFormatFieldValue quotes a value containing whitespace, mirroring the
// upstream structured-field formatting.
func arxivFormatFieldValue(value string) string {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, `"`) || !strings.ContainsFunc(trimmed, unicode.IsSpace) {
		return trimmed
	}

	return `"` + strings.ReplaceAll(trimmed, `"`, `\"`) + `"`
}

func (e *arxivExecutor) query(ctx context.Context, options arxivQueryOptions) (map[string]any, error) {
	values := url.Values{}
	values.Set("start", strconv.Itoa(options.start))
	values.Set("max_results", strconv.Itoa(options.maxResults))
	if options.searchQuery != "" {
		values.Set("search_query", options.searchQuery)
	}
	if len(options.idList) > 0 {
		values.Set("id_list", strings.Join(options.idList, ","))
	}
	if options.sortBy != "" {
		values.Set("sortBy", options.sortBy)
	}
	if options.sortOrder != "" {
		values.Set("sortOrder", options.sortOrder)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/query?" + values.Encode(),
		Headers: map[string]string{"accept": "application/atom+xml, application/xml, text/xml"},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := arxivErrorMessage(raw, status)

		return nil, providers.ProviderStatusError(status, message)
	}

	return parseArxivFeed(raw)
}

func arxivErrorMessage(raw []byte, status int) string {
	message := arxivNormalizeWhitespace(string(raw))
	if runes := []rune(message); len(runes) > 300 {
		message = string(runes[:300])
	}
	if message == "" {
		message = fmt.Sprintf("arxiv returned HTTP %d", status)
	}

	return message
}

type arxivFeedXML struct {
	XMLName      xml.Name         `xml:"feed"`
	TotalResults string           `xml:"totalResults"`
	StartIndex   string           `xml:"startIndex"`
	ItemsPerPage string           `xml:"itemsPerPage"`
	Entries      []arxivAtomEntry `xml:"entry"`
}

type arxivAtomEntry struct {
	ID              string            `xml:"id"`
	Title           string            `xml:"title"`
	Summary         string            `xml:"summary"`
	Published       string            `xml:"published"`
	Updated         string            `xml:"updated"`
	Authors         []arxivAtomAuthor `xml:"author"`
	Categories      []arxivAtomTerm   `xml:"category"`
	PrimaryCategory arxivAtomTerm     `xml:"primary_category"`
	Links           []arxivAtomLink   `xml:"link"`
	DOI             string            `xml:"doi"`
	JournalRef      string            `xml:"journal_ref"`
	Comment         string            `xml:"comment"`
}

type arxivAtomAuthor struct {
	Name string `xml:"name"`
}

type arxivAtomTerm struct {
	Term string `xml:"term,attr"`
}

type arxivAtomLink struct {
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
	Href string `xml:"href,attr"`
}

func parseArxivFeed(raw []byte) (map[string]any, error) {
	var feed arxivFeedXML
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "arxiv returned malformed atom feed")
	}

	totalResults, err := arxivFeedNumber(feed.TotalResults)
	if err != nil {
		return nil, err
	}
	startIndex, err := arxivFeedNumber(feed.StartIndex)
	if err != nil {
		return nil, err
	}
	itemsPerPage, err := arxivFeedNumber(feed.ItemsPerPage)
	if err != nil {
		return nil, err
	}

	papers := make([]any, 0, len(feed.Entries))
	for _, entry := range feed.Entries {
		paper := arxivPaper(entry)
		if paper["id"] == "" || paper["title"] == "" || paper["abstractUrl"] == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "arxiv returned malformed paper entry")
		}
		papers = append(papers, paper)
	}

	return map[string]any{
		"totalResults": totalResults,
		"startIndex":   startIndex,
		"itemsPerPage": itemsPerPage,
		"papers":       papers,
	}, nil
}

func arxivFeedNumber(text string) (any, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "arxiv returned malformed atom feed")
	}
	if value == math.Trunc(value) {
		return int(value), nil
	}

	return value, nil
}

func arxivPaper(entry arxivAtomEntry) map[string]any {
	entryID := strings.TrimSpace(entry.ID)

	alternateURL := ""
	var pdfURL any
	for _, link := range entry.Links {
		if link.Rel == "alternate" && alternateURL == "" {
			alternateURL = link.Href
		}
		if pdfURL == nil && link.Rel == "related" && link.Type == "application/pdf" {
			pdfURL = link.Href
		}
	}
	abstractURL := alternateURL
	if abstractURL == "" && strings.Contains(entryID, "/abs/") {
		abstractURL = entryID
	}

	source := entryID
	if source == "" {
		source = abstractURL
	}
	id, baseID, version := arxivExtractID(source)

	authors := make([]string, 0, len(entry.Authors))
	for _, author := range entry.Authors {
		name := arxivNormalizeWhitespace(author.Name)
		if name != "" {
			authors = append(authors, name)
		}
	}
	categories := make([]string, 0, len(entry.Categories))
	for _, category := range entry.Categories {
		if category.Term != "" {
			categories = append(categories, category.Term)
		}
	}
	var primaryCategory any
	if entry.PrimaryCategory.Term != "" {
		primaryCategory = entry.PrimaryCategory.Term
	}

	return map[string]any{
		"id":              id,
		"baseId":          baseID,
		"version":         version,
		"title":           arxivNormalizeWhitespace(entry.Title),
		"summary":         arxivNormalizeWhitespace(entry.Summary),
		"publishedAt":     strings.TrimSpace(entry.Published),
		"updatedAt":       strings.TrimSpace(entry.Updated),
		"authors":         authors,
		"categories":      categories,
		"primaryCategory": primaryCategory,
		"abstractUrl":     abstractURL,
		"pdfUrl":          pdfURL,
		"doi":             arxivEmptyToNull(strings.TrimSpace(entry.DOI)),
		"journalRef":      arxivEmptyToNull(strings.TrimSpace(entry.JournalRef)),
		"comment":         arxivEmptyToNull(strings.TrimSpace(entry.Comment)),
	}
}

// arxivExtractID splits an arXiv identifier into its versioned id, base id and
// numeric version.
func arxivExtractID(source string) (string, string, any) {
	pathOnly := arxivStripQueryAndFragment(strings.TrimSpace(source))
	rawID := arxivLastPathSegment(pathOnly)
	if index := strings.Index(pathOnly, "/abs/"); index >= 0 {
		rawID = pathOnly[index+len("/abs/"):]
	} else if index := strings.Index(pathOnly, "arXiv.org:"); index >= 0 {
		rawID = pathOnly[index+len("arXiv.org:"):]
	}

	versionIndex := strings.LastIndex(rawID, "v")
	if versionIndex > 0 {
		if value, err := strconv.ParseFloat(rawID[versionIndex+1:], 64); err == nil && value == math.Trunc(value) && !math.IsInf(value, 0) {
			return rawID, rawID[:versionIndex], int(value)
		}
	}

	return rawID, rawID, nil
}

func arxivStripQueryAndFragment(value string) string {
	endIndex := len(value)
	if index := strings.Index(value, "?"); index >= 0 && index < endIndex {
		endIndex = index
	}
	if index := strings.Index(value, "#"); index >= 0 && index < endIndex {
		endIndex = index
	}

	return value[:endIndex]
}

func arxivLastPathSegment(value string) string {
	endIndex := len(value)
	for endIndex > 0 && value[endIndex-1] == '/' {
		endIndex--
	}
	if index := strings.LastIndex(value[:endIndex], "/"); index >= 0 {
		return value[index+1 : endIndex]
	}

	return value[:endIndex]
}

func arxivNormalizeWhitespace(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	previousWasWhitespace := true
	for _, character := range value {
		if unicode.IsSpace(character) {
			if !previousWasWhitespace {
				builder.WriteByte(' ')
				previousWasWhitespace = true
			}
			continue
		}
		builder.WriteRune(character)
		previousWasWhitespace = false
	}

	return strings.TrimSpace(builder.String())
}

func arxivEmptyToNull(value string) any {
	if value == "" {
		return nil
	}

	return value
}
