package devtools

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	ossinsightDefaultFrom = "2000-01-01"
	ossinsightDefaultTo   = "2099-01-01"
)

// ossinsightExecutor implements the OSS Insight SQL endpoint API.
//
// Every action is one entry in ossinsightActionTable: a path builder, the
// output key for the normalized rows and a row normalizer. Execute only
// performs the shared request, SQL metadata handling and normalization loop.
type ossinsightExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOssinsightExecutor() *ossinsightExecutor {
	return &ossinsightExecutor{client: http.DefaultClient, baseURL: "https://api.ossinsight.io/v1"}
}

// ossinsightActionSpec describes one OSS Insight action.
type ossinsightActionSpec struct {
	path      func(input map[string]any) (string, url.Values, error)
	rowsKey   string
	normalize func(row map[string]any) (map[string]any, error)
}

// ossinsightActionTable is the single source of truth for the 18 OSS Insight
// actions; the catalog metadata and this table must list the same action IDs.
var ossinsightActionTable = map[string]ossinsightActionSpec{
	"ossinsight.list_collections": {
		path:      ossinsightStaticPath("/collections/"),
		rowsKey:   "collections",
		normalize: ossinsightCollectionRow,
	},
	"ossinsight.list_hot_collections": {
		path:      ossinsightStaticPath("/collections/hot/"),
		rowsKey:   "collections",
		normalize: ossinsightHotCollectionRow,
	},
	"ossinsight.list_collection_repos": {
		path:      ossinsightCollectionPath("repos", ossinsightNoQuery),
		rowsKey:   "repositories",
		normalize: ossinsightCollectionRepositoryRow,
	},
	"ossinsight.rank_collection_repos_by_stars": {
		path:      ossinsightCollectionPath("ranking_by_stars", ossinsightRankingQuery),
		rowsKey:   "rankings",
		normalize: ossinsightCollectionRankingRow,
	},
	"ossinsight.rank_collection_repos_by_pull_requests": {
		path:      ossinsightCollectionPath("ranking_by_prs", ossinsightRankingQuery),
		rowsKey:   "rankings",
		normalize: ossinsightCollectionRankingRow,
	},
	"ossinsight.rank_collection_repos_by_issues": {
		path:      ossinsightCollectionPath("ranking_by_issues", ossinsightRankingQuery),
		rowsKey:   "rankings",
		normalize: ossinsightCollectionRankingRow,
	},
	"ossinsight.list_trending_repos": {
		path:      ossinsightStaticQueryPath("/trends/repos/", ossinsightTrendingQuery),
		rowsKey:   "repositories",
		normalize: ossinsightTrendingRepositoryRow,
	},
	"ossinsight.list_issue_creators": {
		path:      ossinsightRepoPath("issue_creators", ossinsightCreatorQuery("issues-desc")),
		rowsKey:   "creators",
		normalize: ossinsightIssueCreatorRow,
	},
	"ossinsight.list_issue_creator_countries": {
		path:      ossinsightRepoPath("issue_creators/countries", ossinsightAnalysisQuery),
		rowsKey:   "countries",
		normalize: ossinsightIssueCreatorCountryRow,
	},
	"ossinsight.list_issue_creator_organizations": {
		path:      ossinsightRepoPath("issue_creators/organizations", ossinsightAnalysisQuery),
		rowsKey:   "organizations",
		normalize: ossinsightIssueCreatorOrganizationRow,
	},
	"ossinsight.get_issue_creators_history": {
		path:      ossinsightRepoPath("issue_creators/history", ossinsightHistoryQuery),
		rowsKey:   "history",
		normalize: ossinsightIssueCreatorHistoryRow,
	},
	"ossinsight.list_pull_request_creators": {
		path:      ossinsightRepoPath("pull_request_creators", ossinsightCreatorQuery("prs-desc")),
		rowsKey:   "creators",
		normalize: ossinsightPullRequestCreatorRow,
	},
	"ossinsight.list_pull_request_creator_countries": {
		path:      ossinsightRepoPath("pull_request_creators/countries", ossinsightAnalysisQuery),
		rowsKey:   "countries",
		normalize: ossinsightPullRequestCreatorCountryRow,
	},
	"ossinsight.list_pull_request_creator_organizations": {
		path:      ossinsightRepoPath("pull_request_creators/organizations", ossinsightAnalysisQuery),
		rowsKey:   "organizations",
		normalize: ossinsightPullRequestCreatorOrganizationRow,
	},
	"ossinsight.get_pull_request_creators_history": {
		path:      ossinsightRepoPath("pull_request_creators/history", ossinsightHistoryQuery),
		rowsKey:   "history",
		normalize: ossinsightPullRequestCreatorHistoryRow,
	},
	"ossinsight.list_stargazer_countries": {
		path:      ossinsightRepoPath("stargazers/countries", ossinsightAnalysisQuery),
		rowsKey:   "countries",
		normalize: ossinsightStargazerCountryRow,
	},
	"ossinsight.list_stargazer_organizations": {
		path:      ossinsightRepoPath("stargazers/organizations", ossinsightAnalysisQuery),
		rowsKey:   "organizations",
		normalize: ossinsightStargazerOrganizationRow,
	},
	"ossinsight.get_stargazers_history": {
		path:      ossinsightRepoPath("stargazers/history", ossinsightHistoryQuery),
		rowsKey:   "history",
		normalize: ossinsightStargazerHistoryRow,
	},
}

func (e *ossinsightExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := ossinsightActionTable[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	path, query, err := spec.path(req.Input)
	if err != nil {
		return nil, err
	}
	response, err := e.query(ctx, ossinsightURL(e.baseURL, path, query))
	if err != nil {
		return nil, err
	}

	rows := make([]any, 0, len(response.rows))
	for _, row := range response.rows {
		normalized, err := spec.normalize(row)
		if err != nil {
			return nil, err
		}
		rows = append(rows, normalized)
	}

	return map[string]any{
		spec.rowsKey: rows,
		"metadata": map[string]any{
			"columns": response.columns,
			"result":  response.result,
		},
	}, nil
}

// ossinsightURL joins the base URL, the action path and its query parameters.
func ossinsightURL(baseURL, path string, query url.Values) string {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	return target
}

// ossinsightSQLResponse is the normalized sql_endpoint payload.
type ossinsightSQLResponse struct {
	columns []any
	rows    []map[string]any
	result  map[string]any
}

func (e *ossinsightExecutor) query(ctx context.Context, target string) (*ossinsightSQLResponse, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, ossinsightStatusError(raw, status)
	}

	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid JSON")
	}

	return ossinsightSQLResponseValue(value)
}

func ossinsightStatusError(raw []byte, status int) error {
	message := ossinsightErrorMessage(raw)
	if message == "" {
		message = fmt.Sprintf("ossinsight request failed with status %d", status)
	}

	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		status = http.StatusBadRequest
	}

	return providers.ProviderStatusError(status, message)
}

func ossinsightErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if payload, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "error", "errorMessage"} {
				if message, ok := payload[field].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}
	if len(text) > 200 {
		text = text[:200]
	}

	return text
}

func ossinsightSQLResponseValue(payload any) (*ossinsightSQLResponse, error) {
	record, ok := payload.(map[string]any)
	if !ok || record["type"] != "sql_endpoint" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an unexpected response type")
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an invalid data payload")
	}
	rawColumns, ok := data["columns"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an invalid data payload")
	}
	rawRows, ok := data["rows"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an invalid data payload")
	}
	rawResult, ok := data["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an invalid result payload")
	}

	columns := make([]any, 0, len(rawColumns))
	for _, value := range rawColumns {
		column, err := ossinsightColumn(value)
		if err != nil {
			return nil, err
		}
		columns = append(columns, column)
	}
	rows := make([]map[string]any, 0, len(rawRows))
	for _, value := range rawRows {
		row, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an invalid row")
		}
		rows = append(rows, row)
	}
	result, err := ossinsightResult(rawResult)
	if err != nil {
		return nil, err
	}

	return &ossinsightSQLResponse{columns: columns, rows: rows, result: result}, nil
}

func ossinsightColumn(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned an invalid column")
	}
	col, err := ossinsightRequiredString(record["col"], "column col")
	if err != nil {
		return nil, err
	}
	dataType, err := ossinsightRequiredString(record["data_type"], "column data_type")
	if err != nil {
		return nil, err
	}
	nullable, err := ossinsightBoolean(record["nullable"], "column nullable")
	if err != nil {
		return nil, err
	}

	return map[string]any{"col": col, "data_type": dataType, "nullable": nullable}, nil
}

func ossinsightResult(value map[string]any) (map[string]any, error) {
	code, err := ossinsightRequiredNumber(value["code"], "result code")
	if err != nil {
		return nil, err
	}
	message, err := ossinsightRequiredString(value["message"], "result message")
	if err != nil {
		return nil, err
	}
	startMS, err := ossinsightRequiredNumber(value["start_ms"], "result start_ms")
	if err != nil {
		return nil, err
	}
	endMS, err := ossinsightRequiredNumber(value["end_ms"], "result end_ms")
	if err != nil {
		return nil, err
	}
	latency, err := ossinsightRequiredString(value["latency"], "result latency")
	if err != nil {
		return nil, err
	}
	rowCount, err := ossinsightRequiredInt(value["row_count"], "result row_count")
	if err != nil {
		return nil, err
	}
	rowAffect, err := ossinsightRequiredInt(value["row_affect"], "result row_affect")
	if err != nil {
		return nil, err
	}
	limit, err := ossinsightRequiredInt(value["limit"], "result limit")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"code":       code,
		"message":    message,
		"start_ms":   startMS,
		"end_ms":     endMS,
		"latency":    latency,
		"row_count":  rowCount,
		"row_affect": rowAffect,
		"limit":      limit,
	}, nil
}

func ossinsightStaticPath(path string) func(map[string]any) (string, url.Values, error) {
	return func(map[string]any) (string, url.Values, error) {
		return path, url.Values{}, nil
	}
}

func ossinsightStaticQueryPath(path string, query func(map[string]any) (url.Values, error)) func(map[string]any) (string, url.Values, error) {
	return func(input map[string]any) (string, url.Values, error) {
		parameters, err := query(input)
		if err != nil {
			return "", nil, err
		}

		return path, parameters, nil
	}
}

func ossinsightCollectionPath(metric string, query func(map[string]any) (url.Values, error)) func(map[string]any) (string, url.Values, error) {
	return func(input map[string]any) (string, url.Values, error) {
		id, err := ossinsightCollectionID(input)
		if err != nil {
			return "", nil, err
		}
		parameters, err := query(input)
		if err != nil {
			return "", nil, err
		}

		return "/collections/" + url.PathEscape(id) + "/" + metric + "/", parameters, nil
	}
}

func ossinsightRepoPath(family string, query func(map[string]any) (url.Values, error)) func(map[string]any) (string, url.Values, error) {
	return func(input map[string]any) (string, url.Values, error) {
		owner, err := ossinsightRequiredInput(input, "owner")
		if err != nil {
			return "", nil, err
		}
		repo, err := ossinsightRequiredInput(input, "repo")
		if err != nil {
			return "", nil, err
		}
		parameters, err := query(input)
		if err != nil {
			return "", nil, err
		}

		return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/" + family + "/", parameters, nil
	}
}

func ossinsightRequiredInput(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(value), nil
}

func ossinsightCollectionID(input map[string]any) (string, error) {
	switch value := input["collection_id"].(type) {
	case string:
		if id := strings.TrimSpace(value); id != "" {
			return id, nil
		}
	case int:
		return strconv.Itoa(value), nil
	case float64:
		if !math.IsNaN(value) && !math.IsInf(value, 0) && value == math.Trunc(value) {
			return strconv.FormatInt(int64(value), 10), nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "collection_id must be a non-empty string or an integer.")
}

func ossinsightNoQuery(map[string]any) (url.Values, error) {
	return url.Values{}, nil
}

func ossinsightRankingQuery(input map[string]any) (url.Values, error) {
	parameters := url.Values{}
	parameters.Set("period", ossinsightString(input, "period", "past_28_days"))

	return parameters, nil
}

func ossinsightTrendingQuery(input map[string]any) (url.Values, error) {
	parameters := url.Values{}
	parameters.Set("period", ossinsightString(input, "period", "past_24_hours"))
	parameters.Set("language", ossinsightString(input, "language", "All"))

	return parameters, nil
}

func ossinsightCreatorQuery(defaultSort string) func(map[string]any) (url.Values, error) {
	return func(input map[string]any) (url.Values, error) {
		excludeBots, err := ossinsightOptionalBool(input, "exclude_bots", true)
		if err != nil {
			return nil, err
		}
		page, err := ossinsightPositiveInt(input, "page", 1)
		if err != nil {
			return nil, err
		}
		pageSize, err := ossinsightPositiveInt(input, "page_size", 30)
		if err != nil {
			return nil, err
		}

		parameters := url.Values{}
		parameters.Set("sort", ossinsightString(input, "sort", defaultSort))
		parameters.Set("exclude_bots", strconv.FormatBool(excludeBots))
		parameters.Set("page", strconv.Itoa(page))
		parameters.Set("page_size", strconv.Itoa(pageSize))

		return parameters, nil
	}
}

func ossinsightAnalysisQuery(input map[string]any) (url.Values, error) {
	excludeUnknown, err := ossinsightOptionalBool(input, "exclude_unknown", true)
	if err != nil {
		return nil, err
	}

	parameters := url.Values{}
	parameters.Set("exclude_unknown", strconv.FormatBool(excludeUnknown))
	parameters.Set("from", ossinsightString(input, "from", ossinsightDefaultFrom))
	parameters.Set("to", ossinsightString(input, "to", ossinsightDefaultTo))

	return parameters, nil
}

func ossinsightHistoryQuery(input map[string]any) (url.Values, error) {
	parameters := url.Values{}
	parameters.Set("per", ossinsightString(input, "per", "month"))
	parameters.Set("from", ossinsightString(input, "from", ossinsightDefaultFrom))
	parameters.Set("to", ossinsightString(input, "to", ossinsightDefaultTo))

	return parameters, nil
}

func ossinsightString(input map[string]any, name, fallback string) string {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
		return value
	}

	return fallback
}

func ossinsightOptionalBool(input map[string]any, name string, fallback bool) (bool, error) {
	switch value := input[name].(type) {
	case nil:
		return fallback, nil
	case bool:
		return value, nil
	default:
		return false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func ossinsightPositiveInt(input map[string]any, name string, fallback int) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return fallback, nil
	}
	if value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func ossinsightRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid %s", field)
	}

	return strings.TrimSpace(text), nil
}

func ossinsightNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		if !math.IsNaN(number) && !math.IsInf(number, 0) {
			return number, true
		}
	case int:
		return float64(number), true
	case string:
		if strings.TrimSpace(number) == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		if err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			return parsed, true
		}
	}

	return 0, false
}

func ossinsightRequiredNumber(value any, field string) (float64, error) {
	number, ok := ossinsightNumber(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid %s", field)
	}

	return number, nil
}

func ossinsightRequiredInt(value any, field string) (int, error) {
	number, err := ossinsightRequiredNumber(value, field)
	if err != nil {
		return 0, err
	}
	if number != math.Trunc(number) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid %s", field)
	}

	return int(number), nil
}

func ossinsightNullableString(value any) (any, error) {
	if value == nil || value == "" {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid string field")
	}

	return text, nil
}

func ossinsightNullableNumber(value any) (any, error) {
	if value == nil || value == "" {
		return nil, nil
	}
	number, ok := ossinsightNumber(value)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid number field")
	}

	return number, nil
}

func ossinsightNullableInt(value any) (any, error) {
	number, err := ossinsightNullableNumber(value)
	if err != nil || number == nil {
		return number, err
	}
	parsed := number.(float64)
	if parsed != math.Trunc(parsed) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid integer field")
	}

	return int(parsed), nil
}

func ossinsightBoolean(value any, field string) (bool, error) {
	switch boolean := value.(type) {
	case bool:
		return boolean, nil
	case string:
		if boolean == "true" {
			return true, nil
		}
		if boolean == "false" {
			return false, nil
		}
	}

	return false, contract.Errorf(contract.ErrProviderRequest, "ossinsight returned invalid %s", field)
}

func ossinsightSplitCSV(value any) []string {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return []string{}
	}
	items := strings.Split(text, ",")
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}

	return out
}

func ossinsightCollectionRow(row map[string]any) (map[string]any, error) {
	id, err := ossinsightRequiredString(row["id"], "collection id")
	if err != nil {
		return nil, err
	}
	name, err := ossinsightRequiredString(row["name"], "collection name")
	if err != nil {
		return nil, err
	}

	return map[string]any{"id": id, "name": name}, nil
}

func ossinsightHotCollectionRow(row map[string]any) (map[string]any, error) {
	id, err := ossinsightRequiredString(row["id"], "collection id")
	if err != nil {
		return nil, err
	}
	name, err := ossinsightRequiredString(row["name"], "collection name")
	if err != nil {
		return nil, err
	}
	repoID, err := ossinsightRequiredString(row["repo_id"], "repo_id")
	if err != nil {
		return nil, err
	}
	repoName, err := ossinsightRequiredString(row["repo_name"], "repo_name")
	if err != nil {
		return nil, err
	}
	repos, err := ossinsightNullableInt(row["repos"])
	if err != nil {
		return nil, err
	}
	currentRank, err := ossinsightNullableInt(row["repo_current_period_rank"])
	if err != nil {
		return nil, err
	}
	pastRank, err := ossinsightNullableInt(row["repo_past_period_rank"])
	if err != nil {
		return nil, err
	}
	rankChanges, err := ossinsightNullableInt(row["repo_rank_changes"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":                       id,
		"name":                     name,
		"repos":                    repos,
		"repo_id":                  repoID,
		"repo_name":                repoName,
		"repo_current_period_rank": currentRank,
		"repo_past_period_rank":    pastRank,
		"repo_rank_changes":        rankChanges,
	}, nil
}

func ossinsightCollectionRepositoryRow(row map[string]any) (map[string]any, error) {
	repoID, err := ossinsightRequiredString(row["repo_id"], "repo_id")
	if err != nil {
		return nil, err
	}
	repoName, err := ossinsightRequiredString(row["repo_name"], "repo_name")
	if err != nil {
		return nil, err
	}

	return map[string]any{"repo_id": repoID, "repo_name": repoName}, nil
}

func ossinsightCollectionRankingRow(row map[string]any) (map[string]any, error) {
	repoID, err := ossinsightRequiredString(row["repo_id"], "repo_id")
	if err != nil {
		return nil, err
	}
	repoName, err := ossinsightRequiredString(row["repo_name"], "repo_name")
	if err != nil {
		return nil, err
	}
	currentGrowth, err := ossinsightRequiredInt(row["current_period_growth"], "current_period_growth")
	if err != nil {
		return nil, err
	}
	currentRank, err := ossinsightRequiredInt(row["current_period_rank"], "current_period_rank")
	if err != nil {
		return nil, err
	}
	pastGrowth, err := ossinsightRequiredInt(row["past_period_growth"], "past_period_growth")
	if err != nil {
		return nil, err
	}
	pastRank, err := ossinsightRequiredInt(row["past_period_rank"], "past_period_rank")
	if err != nil {
		return nil, err
	}
	growthPop, err := ossinsightRequiredNumber(row["growth_pop"], "growth_pop")
	if err != nil {
		return nil, err
	}
	rankPop, err := ossinsightRequiredInt(row["rank_pop"], "rank_pop")
	if err != nil {
		return nil, err
	}
	total, err := ossinsightRequiredInt(row["total"], "total")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"repo_id":               repoID,
		"repo_name":             repoName,
		"current_period_growth": currentGrowth,
		"current_period_rank":   currentRank,
		"past_period_growth":    pastGrowth,
		"past_period_rank":      pastRank,
		"growth_pop":            growthPop,
		"rank_pop":              rankPop,
		"total":                 total,
	}, nil
}

func ossinsightTrendingRepositoryRow(row map[string]any) (map[string]any, error) {
	repoID, err := ossinsightRequiredString(row["repo_id"], "repo_id")
	if err != nil {
		return nil, err
	}
	repoName, err := ossinsightRequiredString(row["repo_name"], "repo_name")
	if err != nil {
		return nil, err
	}
	primaryLanguage, err := ossinsightNullableString(row["primary_language"])
	if err != nil {
		return nil, err
	}
	description, err := ossinsightNullableString(row["description"])
	if err != nil {
		return nil, err
	}
	stars, err := ossinsightNullableInt(row["stars"])
	if err != nil {
		return nil, err
	}
	forks, err := ossinsightNullableInt(row["forks"])
	if err != nil {
		return nil, err
	}
	pullRequests, err := ossinsightNullableInt(row["pull_requests"])
	if err != nil {
		return nil, err
	}
	pushes, err := ossinsightNullableInt(row["pushes"])
	if err != nil {
		return nil, err
	}
	totalScore, err := ossinsightNullableNumber(row["total_score"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"repo_id":            repoID,
		"repo_name":          repoName,
		"primary_language":   primaryLanguage,
		"description":        description,
		"stars":              stars,
		"forks":              forks,
		"pull_requests":      pullRequests,
		"pushes":             pushes,
		"total_score":        totalScore,
		"contributor_logins": ossinsightSplitCSV(row["contributor_logins"]),
		"collection_names":   ossinsightSplitCSV(row["collection_names"]),
	}, nil
}

func ossinsightStargazerCountryRow(row map[string]any) (map[string]any, error) {
	countryCode, err := ossinsightNullableString(row["country_code"])
	if err != nil {
		return nil, err
	}
	stargazers, err := ossinsightRequiredInt(row["stargazers"], "stargazers")
	if err != nil {
		return nil, err
	}
	percentage, err := ossinsightNullableNumber(row["percentage"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"country_code": countryCode, "stargazers": stargazers, "percentage": percentage}, nil
}

func ossinsightStargazerOrganizationRow(row map[string]any) (map[string]any, error) {
	orgName, err := ossinsightNullableString(row["org_name"])
	if err != nil {
		return nil, err
	}
	stargazers, err := ossinsightRequiredInt(row["stargazers"], "stargazers")
	if err != nil {
		return nil, err
	}
	percentage, err := ossinsightNullableNumber(row["percentage"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"org_name": orgName, "stargazers": stargazers, "percentage": percentage}, nil
}

func ossinsightStargazerHistoryRow(row map[string]any) (map[string]any, error) {
	date, err := ossinsightRequiredString(row["date"], "date")
	if err != nil {
		return nil, err
	}
	stargazers, err := ossinsightRequiredInt(row["stargazers"], "stargazers")
	if err != nil {
		return nil, err
	}

	return map[string]any{"date": date, "stargazers": stargazers}, nil
}

func ossinsightIssueCreatorRow(row map[string]any) (map[string]any, error) {
	id, err := ossinsightRequiredString(row["id"], "creator id")
	if err != nil {
		return nil, err
	}
	login, err := ossinsightRequiredString(row["login"], "creator login")
	if err != nil {
		return nil, err
	}
	name, err := ossinsightNullableString(row["name"])
	if err != nil {
		return nil, err
	}
	issues, err := ossinsightNullableInt(row["issues"])
	if err != nil {
		return nil, err
	}
	firstOpenedAt, err := ossinsightNullableString(row["first_issue_opened_at"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":                    id,
		"login":                 login,
		"name":                  name,
		"issues":                issues,
		"first_issue_opened_at": firstOpenedAt,
	}, nil
}

func ossinsightIssueCreatorCountryRow(row map[string]any) (map[string]any, error) {
	countryCode, err := ossinsightNullableString(row["country_code"])
	if err != nil {
		return nil, err
	}
	creators, err := ossinsightRequiredInt(row["issue_creators"], "issue_creators")
	if err != nil {
		return nil, err
	}
	percentage, err := ossinsightNullableNumber(row["percentage"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"country_code": countryCode, "issue_creators": creators, "percentage": percentage}, nil
}

func ossinsightIssueCreatorOrganizationRow(row map[string]any) (map[string]any, error) {
	orgName, err := ossinsightNullableString(row["org_name"])
	if err != nil {
		return nil, err
	}
	creators, err := ossinsightRequiredInt(row["issue_creators"], "issue_creators")
	if err != nil {
		return nil, err
	}
	percentage, err := ossinsightNullableNumber(row["percentage"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"org_name": orgName, "issue_creators": creators, "percentage": percentage}, nil
}

func ossinsightIssueCreatorHistoryRow(row map[string]any) (map[string]any, error) {
	date, err := ossinsightRequiredString(row["date"], "date")
	if err != nil {
		return nil, err
	}
	creators, err := ossinsightRequiredInt(row["issue_creators"], "issue_creators")
	if err != nil {
		return nil, err
	}

	return map[string]any{"date": date, "issue_creators": creators}, nil
}

func ossinsightPullRequestCreatorRow(row map[string]any) (map[string]any, error) {
	id, err := ossinsightRequiredString(row["id"], "creator id")
	if err != nil {
		return nil, err
	}
	login, err := ossinsightRequiredString(row["login"], "creator login")
	if err != nil {
		return nil, err
	}
	name, err := ossinsightNullableString(row["name"])
	if err != nil {
		return nil, err
	}
	prs, err := ossinsightNullableInt(row["prs"])
	if err != nil {
		return nil, err
	}
	firstOpenedAt, err := ossinsightNullableString(row["first_pr_opened_at"])
	if err != nil {
		return nil, err
	}
	firstMergedAt, err := ossinsightNullableString(row["first_pr_merged_at"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":                 id,
		"login":              login,
		"name":               name,
		"prs":                prs,
		"first_pr_opened_at": firstOpenedAt,
		"first_pr_merged_at": firstMergedAt,
	}, nil
}

func ossinsightPullRequestCreatorCountryRow(row map[string]any) (map[string]any, error) {
	countryCode, err := ossinsightNullableString(row["country_code"])
	if err != nil {
		return nil, err
	}
	creators, err := ossinsightRequiredInt(row["pull_request_creators"], "pull_request_creators")
	if err != nil {
		return nil, err
	}
	percentage, err := ossinsightNullableNumber(row["percentage"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"country_code":          countryCode,
		"pull_request_creators": creators,
		"percentage":            percentage,
	}, nil
}

func ossinsightPullRequestCreatorOrganizationRow(row map[string]any) (map[string]any, error) {
	orgName, err := ossinsightNullableString(row["org_name"])
	if err != nil {
		return nil, err
	}
	creators, err := ossinsightRequiredInt(row["pull_request_creators"], "pull_request_creators")
	if err != nil {
		return nil, err
	}
	percentage, err := ossinsightNullableNumber(row["percentage"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"org_name":              orgName,
		"pull_request_creators": creators,
		"percentage":            percentage,
	}, nil
}

func ossinsightPullRequestCreatorHistoryRow(row map[string]any) (map[string]any, error) {
	date, err := ossinsightRequiredString(row["date"], "date")
	if err != nil {
		return nil, err
	}
	creators, err := ossinsightRequiredInt(row["pull_request_creators"], "pull_request_creators")
	if err != nil {
		return nil, err
	}

	return map[string]any{"date": date, "pull_request_creators": creators}, nil
}
