package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const webOfScienceExpandedDefaultBaseURL = "https://wos-api.clarivate.com/api/wos"

type webOfScienceExpandedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebOfScienceExpandedExecutor() *webOfScienceExpandedExecutor {
	return &webOfScienceExpandedExecutor{client: http.DefaultClient, baseURL: webOfScienceExpandedDefaultBaseURL}
}

var wosExpandedActions = map[string]bool{
	"web_of_science_expanded.search_documents":       true,
	"web_of_science_expanded.get_documents":          true,
	"web_of_science_expanded.list_citing_documents":  true,
	"web_of_science_expanded.list_cited_references":  true,
	"web_of_science_expanded.list_related_documents": true,
	"web_of_science_expanded.get_citation_report":    true,
}

func (e *webOfScienceExpandedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !wosExpandedActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Web of Science Expanded", providers.APIKeyHeader("X-ApiKey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if err := wosExpandedValidateInput(req.ActionID, input); err != nil {
		return nil, err
	}

	path, query, err := wosExpandedRequestSpec(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := e.get(ctx, path, query, auth, secret)
	if err != nil {
		return nil, err
	}

	if req.ActionID == "web_of_science_expanded.get_citation_report" {
		response := wosExpandedRecord(payload)
		queryResult := wosExpandedRecord(response["QueryResult"])
		queryID := providers.ProviderStringValue(queryResult["QueryID"])
		if queryID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science citation report query did not return QueryID.")
		}
		reportLevels := wosExpandedStringList(input["reportLevels"])
		if len(reportLevels) == 0 {
			reportLevels = []string{"WOS"}
		}
		reportQuery := url.Values{}
		reportQuery.Set("reportLevel", strings.Join(reportLevels, ","))
		if startYear, ok, err := providers.ProviderOptionalInt(input, "startYear"); err == nil && ok {
			reportQuery.Set("startYear", strconv.Itoa(startYear))
		}
		if endYear, ok, err := providers.ProviderOptionalInt(input, "endYear"); err == nil && ok {
			reportQuery.Set("endYear", strconv.Itoa(endYear))
		}
		reportPayload, err := e.get(ctx, "/citation-report/"+providers.JSEncode(queryID), reportQuery, auth, secret)
		if err != nil {
			return nil, err
		}
		reportRecord := wosExpandedRecord(reportPayload)
		if reportRecord == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science returned an invalid citation report.")
		}
		reports, err := wosExpandedReports(reportRecord)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"queryMetadata": map[string]any{
				"queryId":         queryID,
				"recordsSearched": wosExpandedNullableInt(queryResult["RecordsSearched"]),
				"recordsFound":    wosExpandedNullableInt(queryResult["RecordsFound"]),
			},
			"reports": reports,
			"raw":     map[string]any{"search": response, "report": reportRecord},
		}, nil
	}

	firstRecord, limit := wosExpandedPaging(input)
	response := wosExpandedRecord(payload)
	if response == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science Expanded returned an invalid payload.")
	}
	if req.ActionID == "web_of_science_expanded.list_cited_references" {
		references, err := wosExpandedReferences(response)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"metadata":   wosExpandedMetadata(response["QueryResult"], firstRecord, limit, len(references)),
			"references": references,
			"raw":        response,
		}, nil
	}
	documents, err := wosExpandedDocuments(response)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"metadata":  wosExpandedMetadata(response["QueryResult"], firstRecord, limit, len(documents)),
		"documents": documents,
		"raw":       response,
	}, nil
}

func (e *webOfScienceExpandedExecutor) get(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := wosExpandedErrorMessage(value)
		if message == "" {
			message = "Web of Science Expanded request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil || value == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Web of Science Expanded returned invalid JSON."), secret)
	}
	return value, nil
}

func wosExpandedErrorMessage(value any) string {
	record := wosExpandedRecord(value)
	if record == nil {
		return ""
	}
	if errorRecord := wosExpandedRecord(record["error"]); errorRecord != nil {
		for _, key := range []string{"details", "message", "title"} {
			if text, ok := errorRecord[key].(string); ok && text != "" {
				return text
			}
		}
	}
	for _, key := range []string{"error_description", "message", "error"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}

func wosExpandedValidateInput(action string, input map[string]any) error {
	timeFields := []string{"publishTimeSpan", "loadTimeSpan", "createdTimeSpan", "modifiedTimeSpan", "timesCitedModifiedTimeSpan"}
	selected := 0
	for _, field := range timeFields {
		if providers.ProviderOptionalString(input, field) != "" {
			selected++
		}
	}
	if selected > 1 {
		return contract.Errorf(contract.ErrInvalidInput, "Only one publication, load, creation, modification, or times-cited time span may be used.")
	}
	database := providers.ProviderOptionalString(input, "database")
	if database == "" {
		database = "WOS"
	}
	if database == "WOK" && (providers.ProviderOptionalString(input, "modifiedTimeSpan") != "" ||
		providers.ProviderOptionalString(input, "timesCitedModifiedTimeSpan") != "") {
		return contract.Errorf(contract.ErrInvalidInput, "database WOK cannot be combined with modification time spans.")
	}
	if language := strings.ToLower(providers.ProviderOptionalString(input, "language")); language != "" && database == "WOS" && language != "en" {
		return contract.Errorf(contract.ErrInvalidInput, "database WOS only supports language en.")
	}
	if len(wosExpandedStringList(input["fields"])) > 0 && providers.ProviderOptionalString(input, "recordDetail") != "" {
		return contract.Errorf(contract.ErrInvalidInput, "recordDetail cannot be combined with fields because fields enable custom selection.")
	}
	if action == "web_of_science_expanded.get_citation_report" {
		startYear, _, err := providers.ProviderOptionalInt(input, "startYear")
		if err != nil {
			return err
		}
		endYear, _, err := providers.ProviderOptionalInt(input, "endYear")
		if err != nil {
			return err
		}
		if startYear > 0 && endYear > 0 && startYear > endYear {
			return contract.Errorf(contract.ErrInvalidInput, "endYear must be greater than or equal to startYear.")
		}
	}
	return nil
}

func wosExpandedPaging(input map[string]any) (int, int) {
	limit := 10
	firstRecord := 1
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		limit = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "firstRecord"); err == nil && ok {
		firstRecord = value
	}
	return firstRecord, limit
}

func wosExpandedRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	database := providers.ProviderOptionalString(input, "database")
	if database == "" {
		database = "WOS"
	}
	firstRecord, limit := wosExpandedPaging(input)
	query := url.Values{}
	query.Set("databaseId", database)
	if language := providers.ProviderOptionalString(input, "language"); language != "" {
		query.Set("lang", strings.ToLower(language))
	}
	wosExpandedSetQuery(query, input, "edition", "publishTimeSpan", "loadTimeSpan", "createdTimeSpan", "modifiedTimeSpan", "timesCitedModifiedTimeSpan", "sortField")
	switch action {
	case "web_of_science_expanded.search_documents":
		queryString := providers.ProviderOptionalString(input, "query")
		if queryString == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "query is required.")
		}
		query.Set("usrQuery", queryString)
		query.Set("count", strconv.Itoa(limit))
		query.Set("firstRecord", strconv.Itoa(firstRecord))
		wosExpandedSetView(query, input, database, false)
		return "/", query, nil
	case "web_of_science_expanded.get_documents":
		uids := wosExpandedStringList(input["uids"])
		if len(uids) == 0 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "uids is required.")
		}
		escaped := make([]string, 0, len(uids))
		for _, uid := range uids {
			escaped = append(escaped, providers.JSEncode(uid))
		}
		wosExpandedSetView(query, input, database, false)
		return "/id/" + strings.Join(escaped, ","), query, nil
	case "web_of_science_expanded.list_citing_documents":
		uid := providers.ProviderOptionalString(input, "uid")
		if uid == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "uid is required.")
		}
		wosExpandedSetQuery(query, input, "edition", "publishTimeSpan", "modifiedTimeSpan", "timesCitedModifiedTimeSpan")
		query.Set("uniqueId", uid)
		query.Set("count", strconv.Itoa(limit))
		query.Set("firstRecord", strconv.Itoa(firstRecord))
		wosExpandedSetView(query, input, database, false)
		return "/citing", query, nil
	case "web_of_science_expanded.list_related_documents":
		uid := providers.ProviderOptionalString(input, "uid")
		if uid == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "uid is required.")
		}
		wosExpandedSetQuery(query, input, "edition", "publishTimeSpan", "modifiedTimeSpan", "timesCitedModifiedTimeSpan")
		query.Set("uniqueId", uid)
		query.Set("count", strconv.Itoa(limit))
		query.Set("firstRecord", strconv.Itoa(firstRecord))
		wosExpandedSetView(query, input, database, false)
		return "/related", query, nil
	case "web_of_science_expanded.list_cited_references":
		uid := providers.ProviderOptionalString(input, "uid")
		if uid == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "uid is required.")
		}
		query.Set("uniqueId", uid)
		query.Set("count", strconv.Itoa(limit))
		query.Set("firstRecord", strconv.Itoa(firstRecord))
		if highlight, ok, err := providers.OptionalBool(input, "highlight"); err == nil && ok && highlight {
			query.Set("optionOther", "HL+On")
		}
		return "/references", query, nil
	default:
		queryString := providers.ProviderOptionalString(input, "query")
		if queryString == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "query is required.")
		}
		query.Set("usrQuery", queryString)
		query.Set("count", "0")
		query.Set("firstRecord", "1")
		wosExpandedSetView(query, input, database, true)
		return "/", query, nil
	}
}

func wosExpandedSetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			if key == "timesCitedModifiedTimeSpan" {
				query.Set("tcModifiedTimeSpan", value)
				continue
			}
			query.Set(key, value)
		}
	}
}

func wosExpandedSetView(query url.Values, input map[string]any, database string, forceShort bool) {
	fields := wosExpandedStringList(input["fields"])
	switch {
	case forceShort:
		query.Set("optionView", "SR")
	case len(fields) > 0:
		query.Set("optionView", "FS")
		query.Set("viewField", database+"+"+strings.Join(fields, "+"))
	case providers.ProviderOptionalString(input, "recordDetail") == "full":
		query.Set("optionView", "FR")
	default:
		query.Set("optionView", "SR")
	}
	if highlight, ok, err := providers.OptionalBool(input, "highlight"); err == nil && ok && highlight {
		query.Set("optionOther", "HL+On")
	}
	if links, ok, err := providers.OptionalBool(input, "includeLinks"); err == nil && ok {
		query.Set("links", strconv.FormatBool(links))
	}
}

func wosExpandedRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func wosExpandedRecordArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	records := []map[string]any{}
	for _, item := range items {
		if record := wosExpandedRecord(item); record != nil {
			records = append(records, record)
		}
	}
	return records
}

func wosExpandedStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := []string{}
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			result = append(result, text)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func wosExpandedStringOrArray(value any) []any {
	if text, ok := value.(string); ok {
		return []any{text}
	}
	result := []any{}
	for _, text := range wosExpandedStringList(value) {
		result = append(result, text)
	}
	return result
}

func wosExpandedNullableInt(value any) any {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return nil
}

func wosExpandedNullableFloat(value any) any {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case string:
		if typed == "" {
			return nil
		}
		if number, err := strconv.ParseFloat(typed, 64); err == nil {
			return number
		}
	}
	return nil
}

func wosExpandedMetadata(value any, firstRecord, limit, returned int) map[string]any {
	queryResult := wosExpandedRecord(value)
	recordsFound := wosExpandedNullableInt(queryResult["RecordsFound"])
	nextFirstRecord := any(nil)
	if found, ok := recordsFound.(int); ok && returned > 0 && firstRecord+returned <= found {
		nextFirstRecord = firstRecord + returned
	} else if recordsFound == nil && returned > 0 {
		nextFirstRecord = firstRecord + returned
	}
	return map[string]any{
		"queryId":         providers.ProviderNullableString(queryResult["QueryID"]),
		"recordsSearched": wosExpandedNullableInt(queryResult["RecordsSearched"]),
		"recordsFound":    recordsFound,
		"firstRecord":     firstRecord,
		"limit":           limit,
		"nextFirstRecord": nextFirstRecord,
	}
}

func wosExpandedDocuments(response map[string]any) ([]any, error) {
	data := wosExpandedRecord(response["Data"])
	records := wosExpandedRecord(wosExpandedRecord(data["Records"])["records"])
	documents := []any{}
	for _, item := range wosExpandedRecordArray(records["REC"]) {
		uid := providers.ProviderStringValue(item["UID"])
		if uid == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science Expanded document response is missing UID.")
		}
		summary := wosExpandedRecord(wosExpandedRecord(wosExpandedRecord(item["static_data"])["summary"]))
		titles := wosExpandedRecordArray(wosExpandedRecord(summary["titles"])["title"])
		authors := []any{}
		for _, contributor := range wosExpandedRecordArray(wosExpandedRecord(summary["names"])["name"]) {
			role := strings.ToLower(providers.ProviderStringValue(contributor["role"]))
			if role != "" && !strings.Contains(role, "author") {
				continue
			}
			authors = append(authors, map[string]any{
				"displayName":  wosExpandedDisplayName(contributor),
				"firstName":    providers.ProviderNullableString(contributor["first_name"]),
				"lastName":     providers.ProviderNullableString(contributor["last_name"]),
				"researcherId": providers.ProviderNullableString(contributor["r_id"]),
				"orcidId":      providers.ProviderNullableString(contributor["orcid_id"]),
			})
		}
		identifiers := []any{}
		cluster := wosExpandedRecord(wosExpandedRecord(wosExpandedRecord(item["dynamic_data"])["cluster_related"])["identifiers"])
		for _, identifier := range wosExpandedRecordArray(cluster["identifier"]) {
			identifiers = append(identifiers, map[string]any{
				"type":  providers.ProviderNullableString(identifier["type"]),
				"value": providers.ProviderNullableString(identifier["value"]),
			})
		}
		timesCited := any(nil)
		citationRelated := wosExpandedRecord(wosExpandedRecord(item["dynamic_data"])["citation_related"])
		for _, entry := range wosExpandedRecordArray(wosExpandedRecord(citationRelated["tc_list"])["silo_tc"]) {
			if strings.EqualFold(providers.ProviderStringValue(entry["coll_id"]), "WOS") {
				timesCited = wosExpandedNullableInt(entry["local_count"])
				break
			}
		}
		documents = append(documents, map[string]any{
			"uid":             uid,
			"title":           wosExpandedTitle(titles, "item"),
			"sourceTitle":     wosExpandedTitle(titles, "source"),
			"publicationYear": wosExpandedNullableInt(wosExpandedRecord(summary["pub_info"])["pubyear"]),
			"documentTypes":   wosExpandedStringOrArray(wosExpandedRecord(summary["doctypes"])["doctype"]),
			"authors":         authors,
			"identifiers":     identifiers,
			"timesCited":      timesCited,
			"raw":             item,
		})
	}
	return documents, nil
}

func wosExpandedDisplayName(contributor map[string]any) any {
	if value := providers.ProviderNullableString(contributor["display_name"]); value != nil {
		return value
	}
	return providers.ProviderNullableString(contributor["full_name"])
}

func wosExpandedTitle(titles []map[string]any, kind string) any {
	for _, title := range titles {
		if strings.EqualFold(providers.ProviderStringValue(title["type"]), kind) {
			return providers.ProviderNullableString(title["content"])
		}
	}
	return nil
}

func wosExpandedReferences(response map[string]any) ([]any, error) {
	references := []any{}
	for _, item := range wosExpandedRecordArray(response["Data"]) {
		references = append(references, map[string]any{
			"uid":         providers.ProviderNullableString(item["UID"]),
			"citedAuthor": providers.ProviderNullableString(item["citedAuthor"]),
			"citedTitle":  providers.ProviderNullableString(item["citedTitle"]),
			"citedWork":   providers.ProviderNullableString(item["citedWork"]),
			"year":        wosExpandedNullableInt(item["year"]),
			"page":        wosExpandedNullableInt(item["page"]),
			"doi":         providers.ProviderNullableString(item["doi"]),
			"timesCited":  wosExpandedNullableInt(item["timesCited"]),
			"raw":         item,
		})
	}
	return references, nil
}

func wosExpandedReports(response map[string]any) ([]any, error) {
	items, ok := response["Data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science returned an invalid citation report.")
	}
	reports := []any{}
	for _, item := range items {
		report := wosExpandedRecord(item)
		if report == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science returned an invalid citation report entry.")
		}
		reports = append(reports, map[string]any{
			"reportLevel":         providers.ProviderNullableString(report["ReportLevel"]),
			"timesCited":          wosExpandedNullableFloat(report["TimesCited"]),
			"timesCitedSansSelf":  wosExpandedNullableFloat(report["TimesCitedSansSelf"]),
			"citingItemsSansSelf": wosExpandedNullableFloat(report["CitingItemsSansSelf"]),
			"dedupedTimesCited":   wosExpandedNullableFloat(report["DedupedTimesCited"]),
			"averagePerItem":      wosExpandedNullableFloat(report["AveragePerItem"]),
			"averagePerYear":      wosExpandedNullableFloat(report["AveragePerYear"]),
			"hIndex":              wosExpandedNullableFloat(report["HValue"]),
			"citingYears":         providers.ProviderNullableObject(report["CitingYears"]),
			"raw":                 report,
		})
	}
	return reports, nil
}
