package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const yuandianAPIBaseURL = "https://open.chineselaw.com/open"

type yuandianRoute struct {
	Method   string
	Path     string
	Query    []string
	QueryMap map[string]string
	Body     []string
	BodyMap  map[string]string
}

var yuandianRequired = map[string][]string{
	"yuandian.check_legal_hallucinations":         {"text"},
	"yuandian.get_enterprise_annual_report":       {"year"},
	"yuandian.list_enterprise_business_records":   {"recordType"},
	"yuandian.list_enterprise_compliance_records": {"recordType"},
	"yuandian.list_enterprise_court_notices":      {"noticeType"},
	"yuandian.list_enterprise_execution_risks":    {"recordType"},
	"yuandian.list_enterprise_ip_assets":          {"assetType"},
	"yuandian.search_clauses":                     {"keyword"},
	"yuandian.search_enterprise_profiles":         {"name"},
	"yuandian.search_enterprises":                 {"name"},
	"yuandian.semantic_search_cases":              {"query"},
	"yuandian.semantic_search_regulations":        {"query"},
}

var yuandianRoutes = map[string]yuandianRoute{
	"yuandian.search_regulations": {Method: "POST", Path: "/rh_fg_search",
		Body: []string{"keyword"}, BodyMap: map[string]string{"search_mode": "searchMode", "fgmc": "regulationName", "sxx": "validityStatus", "dy": "region", "xljb_1": "effectLevel", "fbbm": "issuingAuthority", "fbrq_start": "publishStartDate", "fbrq_end": "publishEndDate", "ssrq_start": "effectiveStartDate", "ssrq_end": "effectiveEndDate", "top_k": "topK"}},
	"yuandian.search_clauses": {Method: "POST", Path: "/rh_ft_search",
		Body: []string{"keyword"}, BodyMap: map[string]string{"search_mode": "searchMode", "fgmc": "regulationName", "sxx": "validityStatus", "dy": "region", "xljb_1": "effectLevel", "fbbm": "issuingAuthority", "fbrq_start": "publishStartDate", "fbrq_end": "publishEndDate", "ssrq_start": "effectiveStartDate", "ssrq_end": "effectiveEndDate", "top_k": "topK"}},
	"yuandian.get_regulation_detail": {Method: "POST", Path: "/rh_fg_detail",
		Body: []string{"regulationName"}, BodyMap: map[string]string{"id": "regulationId", "refer_date": "referenceDate"}},
	"yuandian.get_clause_detail": {Method: "POST", Path: "/rh_ft_detail",
		Body: []string{"regulationName"}, BodyMap: map[string]string{"id": "clauseId", "ftnum": "clauseNumber", "refer_date": "referenceDate"}},
	"yuandian.semantic_search_regulations": {Method: "POST", Path: "/law_vector_search",
		Body: []string{"query", "filter"}, BodyMap: map[string]string{"rewrite_flag": "rewriteQuery", "return_num": "returnCount"}},
	"yuandian.search_ordinary_cases": {Method: "POST", Path: "/rh_ptal_search",
		Body: []string{"title"}, BodyMap: map[string]string{"ah": "caseNumber", "ay": "causes", "jbdw": "courts", "xzqh_p": "provinces", "wszl": "documentTypes", "ajlb": "caseCategory", "ja_start": "judgmentStartDate", "ja_end": "judgmentEndDate", "qw": "fullTextKeyword", "fxgc": "analysisKeyword", "search_mode": "searchMode", "yyft": "citedClauses", "ft_search_mode": "citedClauseSearchMode", "top_k": "topK"}},
	"yuandian.search_authoritative_cases": {Method: "POST", Path: "/rh_qwal_search",
		Body: []string{"title"}, BodyMap: map[string]string{"ah": "caseNumber", "ay": "causes", "jbdw": "courts", "source": "sources", "xzqh_p": "provinces", "wszl": "documentTypes", "ajlb": "caseCategory", "ja_start": "judgmentStartDate", "ja_end": "judgmentEndDate", "qw": "fullTextKeyword", "search_mode": "searchMode", "top_k": "topK"}},
	"yuandian.get_case_details": {Path: "/rh_case_details", Query: []string{"type"}, QueryMap: map[string]string{"id": "caseId", "ah": "caseNumber"}},
	"yuandian.semantic_search_cases": {Method: "POST", Path: "/case_vector_search",
		Body: []string{"query", "filter"}, BodyMap: map[string]string{"rewrite_flag": "rewriteQuery", "return_num": "returnCount"}},
	"yuandian.search_enterprises":                   {Path: "/rh_enterpriseSearch", Query: []string{"name"}, QueryMap: map[string]string{"top_k": "topK"}},
	"yuandian.search_enterprise_profiles":           {Path: "/rh_company_info", QueryMap: map[string]string{"name": "name", "num": "count"}},
	"yuandian.get_enterprise_detail":                {Path: "/rh_company_detail", QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.get_enterprise_base_info":             {Path: "/rh_enterpriseBaseInfo", QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.get_enterprise_aggregation_summary":   {Path: "/rh_enterpriseAggregationSummary", QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.get_enterprise_litigation_statistics": {Path: "/rh_enterpriseWritAgg", QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.list_enterprise_writs":                {Path: "/rh_enterpriseWritList", Query: []string{"pageNo"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.list_enterprise_execution_risks":      {Path: "", Query: []string{"pageNo"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.list_enterprise_court_notices":        {Path: "", Query: []string{"pageNo"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.list_enterprise_compliance_records":   {Path: "", Query: []string{"pageNo"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.list_enterprise_business_records":     {Path: "", Query: []string{"pageNo"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.list_enterprise_ip_assets":            {Path: "", Query: []string{"pageNo"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.get_enterprise_annual_report":         {Path: "/rh_enterpriseAnnualReport", Query: []string{"year"}, QueryMap: map[string]string{"id": "enterpriseId", "tyshxydm": "creditCode"}},
	"yuandian.check_legal_hallucinations":           {Method: "POST", Path: "/hall_detect", Body: []string{"text"}, QueryMap: map[string]string{"request_id": "requestId"}},
}

var yuandianDynamicPaths = map[string]struct {
	Field string
	Paths map[string]string
}{
	"yuandian.list_enterprise_execution_risks": {Field: "recordType", Paths: map[string]string{
		"executed_person": "/rh_enterpriseExecutedPerson", "dishonest_execution": "/rh_enterpriseExecutions"}},
	"yuandian.list_enterprise_court_notices": {Field: "noticeType", Paths: map[string]string{
		"court_session_notice": "/rh_enterpriseCourtSessionNotice", "court_notice": "/rh_enterpriseCourtNotice"}},
	"yuandian.list_enterprise_compliance_records": {Field: "recordType", Paths: map[string]string{
		"punishment": "/rh_enterprisePunishment", "abnormal_operation": "/rh_enterpriseAbnormalOperation",
		"serious_illegal": "/rh_enterpriseSeriousIllegal", "corporate_tax": "/rh_enterpriseCorporateTax"}},
	"yuandian.list_enterprise_business_records": {Field: "recordType", Paths: map[string]string{
		"change_info": "/rh_enterpriseChangeInfo", "out_invest": "/rh_enterpriseOutInvest",
		"guaranty": "/rh_enterpriseGuaranty", "pledge": "/rh_enterprisePledge", "frozen_equity": "/rh_enterpriseFrozenEquity"}},
	"yuandian.list_enterprise_ip_assets": {Field: "assetType", Paths: map[string]string{
		"patent": "/rh_enterprisePatent", "trademark": "/rh_enterpriseBrand",
		"software_copyright": "/rh_enterpriseSoftRight", "works_copyright": "/rh_enterpriseWorksRight", "icp": "/rh_enterpriseIcp"}},
}

type YuandianExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYuandianExecutor() *YuandianExecutor {
	return &YuandianExecutor{client: http.DefaultClient, baseURL: yuandianAPIBaseURL}
}

func (e *YuandianExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := yuandianRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Yuan Dian", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range yuandianRequired[req.ActionID] {
		if err := yuandianRequire(input, field); err != nil {
			return nil, err
		}
	}
	path := route.Path
	if dynamic, hasDynamic := yuandianDynamicPaths[req.ActionID]; hasDynamic {
		selector := providers.ProviderStringValue(input[dynamic.Field])
		path = dynamic.Paths[selector]
		if path == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be one of the supported values.", dynamic.Field)
		}
	}
	query := url.Values{}
	for key, value := range route.QueryMap {
		if v, ok := input[value]; ok && v != nil {
			query.Set(key, providers.ProviderStringValue(v))
		}
	}
	for _, key := range route.Query {
		if v, ok := input[key]; ok && v != nil {
			query.Set(key, providers.ProviderStringValue(v))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var body any
	if len(route.Body) > 0 || len(route.BodyMap) > 0 {
		payload := map[string]any{}
		for _, key := range route.Body {
			if v, ok := input[key]; ok && v != nil {
				payload[key] = v
			}
		}
		for key, field := range route.BodyMap {
			if v, ok := input[field]; ok && v != nil {
				payload[key] = v
			}
		}
		if len(payload) > 0 {
			body = payload
		}
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{"accept": "application/json", "x-api-key": secret}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Yuan Dian returned invalid JSON."), secret)
	}
	return payload, nil
}

func yuandianRequire(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	if text, isString := value.(string); isString && strings.TrimSpace(text) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	return nil
}
