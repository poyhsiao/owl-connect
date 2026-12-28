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

const tianyanchaBaseURL = "https://open.api.tianyancha.com"

var tianyanchaPaths = map[string]string{
	"tianyancha.search_companies":                     "/services/open/search/2.0",
	"tianyancha.search_companies_advanced":            "/services/open/searchx",
	"tianyancha.get_company_basic_info":               "/services/open/ic/baseinfo/normal",
	"tianyancha.verify_company_identity":              "/services/open/ic/verify/2.0",
	"tianyancha.get_company_contact_info":             "/services/open/ic/contact",
	"tianyancha.list_company_key_personnel":           "/services/open/ic/staff/2.0",
	"tianyancha.list_company_shareholders":            "/services/open/ic/holder/2.0",
	"tianyancha.list_company_investments":             "/services/open/ic/inverst/2.0",
	"tianyancha.list_company_equity_changes":          "/services/open/ic/holderChange/2.0",
	"tianyancha.list_company_historical_shareholders": "/services/open/hi/holder/2.0",
	"tianyancha.list_company_historical_investments":  "/services/open/hi/invest/2.0",
	"tianyancha.list_company_branches":                "/services/open/ic/branch/2.0",
	"tianyancha.list_company_changes":                 "/services/open/ic/changeinfo/2.0",
	"tianyancha.get_company_annual_reports":           "/services/open/ic/annualreport/2.0",
	"tianyancha.get_company_risk":                     "/services/open/risk/riskInfo/2.0",
	"tianyancha.get_company_risk_detail":              "/services/v4/open/riskDetail",
	"tianyancha.get_company_judicial_risk":            "/services/open/cb/judicial/2.0",
	"tianyancha.get_company_development_info":         "/services/open/cb/development/2.0",
	"tianyancha.get_company_intellectual_property":    "/services/open/cb/ipr/3.0",
	"tianyancha.list_company_ultimate_beneficiaries":  "/services/open/ic/humanholding/2.0",
	"tianyancha.get_company_actual_control":           "/services/open/ic/actualControl/3.0",
	"tianyancha.find_company_relationship_paths":      "/services/open/rela/shortPath/2.0",
	"tianyancha.search_tenders":                       "/services/open/m/bids/search",
	"tianyancha.list_company_news":                    "/services/open/ps/news/2.0",
}

var tianyanchaRelationshipTypes = map[string]string{
	"legal_representative":            "OWN",
	"employment":                      "SERVE_ALL",
	"investment":                      "INVEST",
	"branch":                          "BRANCH",
	"legal":                           "LAW",
	"pledge_and_mortgage":             "EQ",
	"business_cooperation":            "CAC",
	"shared_contact":                  "CI",
	"historical_shareholder":          "HISTORICAL_SHAREHOLDER",
	"historical_employment":           "HISTORICAL_SERVE_ALL",
	"historical_legal_representative": "HISTORICAL_OWN",
	"all":                             "ALL",
}

var tianyanchaTenderSearchTypes = map[string]string{"title": "1", "purchaser": "2", "supplier": "3"}
var tianyanchaTenderNoticeTypes = map[string]string{"forecast": "1", "announcement": "2", "result": "4"}

var tianyanchaPagedKeys = map[string]string{
	"tianyancha.search_companies":                     "companies",
	"tianyancha.search_companies_advanced":            "companies",
	"tianyancha.list_company_key_personnel":           "personnel",
	"tianyancha.list_company_shareholders":            "shareholders",
	"tianyancha.list_company_investments":             "investments",
	"tianyancha.list_company_equity_changes":          "equityChanges",
	"tianyancha.list_company_historical_shareholders": "historicalShareholders",
	"tianyancha.list_company_historical_investments":  "historicalInvestments",
	"tianyancha.list_company_branches":                "branches",
	"tianyancha.list_company_changes":                 "changes",
	"tianyancha.list_company_ultimate_beneficiaries":  "beneficiaries",
	"tianyancha.search_tenders":                       "tenders",
	"tianyancha.list_company_news":                    "news",
}

type tianyanchaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTianyanchaExecutor() *tianyanchaExecutor {
	return &tianyanchaExecutor{client: http.DefaultClient, baseURL: tianyanchaBaseURL}
}

func (e *tianyanchaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := tianyanchaPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tianyancha", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query, err := tianyanchaQuery(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Tianyancha", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: providers.ProviderURL(e.baseURL, path, query),
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tianyancha returned an invalid response.")
	}
	code, ok, err := providers.ProviderOptionalInt(record, "error_code")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tianyancha returned an invalid response.")
	}
	if code != 0 {
		message := tianyanchaErrorMessage(record)
		if code == 300000 {
			return tianyanchaNormalize(req.ActionID, input, nil)
		}
		return nil, providers.ProviderRedactError(tianyanchaStatusError(0, code, message), secret)
	}

	return tianyanchaNormalize(req.ActionID, input, record["result"])
}

func tianyanchaErrorMessage(record map[string]any) string {
	if message := strings.TrimSpace(providers.ProviderOptionalString(record, "reason")); message != "" {
		return message
	}
	if message := strings.TrimSpace(providers.ProviderOptionalString(record, "message")); message != "" {
		return message
	}

	return "Tianyancha request failed"
}

func tianyanchaStatusError(status, code int, message string) error {
	switch code {
	case 300004, 300006, 300007:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case 300002, 300003, 300009:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case 300005, 300011:
		return providers.ProviderStatusError(http.StatusForbidden, message)
	case 300008:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(http.StatusBadGateway, message)
}

func tianyanchaQuery(action string, input map[string]any) (url.Values, error) {
	query := url.Values{}
	setString := func(param, field string) {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			query.Set(param, value)
		}
	}
	setInt := func(param, field string) error {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
			return err
		} else if ok {
			query.Set(param, strconv.Itoa(value))
		}
		return nil
	}
	setPage := func() error {
		if err := setInt("pageNum", "pageNum"); err != nil {
			return err
		}
		return setInt("pageSize", "pageSize")
	}
	switch action {
	case "tianyancha.search_companies":
		setString("word", "keyword")
		return query, setPage()
	case "tianyancha.search_companies_advanced":
		setString("word", "keyword")
		setString("categoryGuobiao", "industryCode")
		setString("areaCode", "areaCode")
		return query, setPage()
	case "tianyancha.get_company_basic_info", "tianyancha.get_company_contact_info",
		"tianyancha.get_company_risk", "tianyancha.get_company_judicial_risk",
		"tianyancha.get_company_development_info", "tianyancha.get_company_intellectual_property",
		"tianyancha.get_company_actual_control":
		setString("keyword", "keyword")
	case "tianyancha.verify_company_identity":
		setString("name", "companyName")
		setString("legalPersonName", "legalPersonName")
		setString("code", "registrationCode")
	case "tianyancha.list_company_shareholders":
		setString("keyword", "keyword")
		if err := setPage(); err != nil {
			return nil, err
		}
		return query, setInt("source", "source")
	case "tianyancha.list_company_investments", "tianyancha.list_company_key_personnel",
		"tianyancha.list_company_branches", "tianyancha.list_company_changes",
		"tianyancha.list_company_ultimate_beneficiaries",
		"tianyancha.list_company_equity_changes", "tianyancha.list_company_historical_shareholders",
		"tianyancha.list_company_historical_investments":
		setString("keyword", "keyword")
		return query, setPage()
	case "tianyancha.get_company_annual_reports":
		setString("keyword", "keyword")
		setString("year", "year")
	case "tianyancha.get_company_risk_detail":
		if err := setInt("id", "riskId"); err != nil {
			return nil, err
		}
		if err := setInt("type", "riskType"); err != nil {
			return nil, err
		}
		return query, setPage()
	case "tianyancha.find_company_relationship_paths":
		if input["sourceCompanyName"] == nil && input["sourceCompanyId"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sourceCompanyName or sourceCompanyId is required.")
		}
		if input["targetCompanyName"] == nil && input["targetCompanyId"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "targetCompanyName or targetCompanyId is required.")
		}
		setString("nameFrom", "sourceCompanyName")
		if err := setInt("idFrom", "sourceCompanyId"); err != nil {
			return nil, err
		}
		setString("nameTo", "targetCompanyName")
		if err := setInt("idTo", "targetCompanyId"); err != nil {
			return nil, err
		}
		values, ok, err := providers.ProviderOptionalStrings(input, "relationshipTypes")
		if err != nil {
			return nil, err
		}
		if ok {
			types := make([]string, 0, len(values))
			for _, value := range values {
				code, exists := tianyanchaRelationshipTypes[value]
				if !exists {
					return nil, contract.Errorf(contract.ErrInvalidInput, "relationshipTypes contains unsupported value %q.", value)
				}
				types = append(types, code)
			}
			query.Set("types", strings.Join(types, ","))
		}
		return query, setInt("depth", "maxDepth")
	case "tianyancha.search_tenders":
		setString("keyword", "keyword")
		values, ok, err := providers.ProviderOptionalStrings(input, "searchTypes")
		if err != nil {
			return nil, err
		}
		if ok {
			codes := make([]string, 0, len(values))
			for _, value := range values {
				code, exists := tianyanchaTenderSearchTypes[value]
				if !exists {
					return nil, contract.Errorf(contract.ErrInvalidInput, "searchTypes contains unsupported value %q.", value)
				}
				codes = append(codes, code)
			}
			query.Set("searchType", strings.Join(codes, ","))
		}
		if notice := strings.TrimSpace(providers.ProviderOptionalString(input, "noticeType")); notice != "" {
			code, exists := tianyanchaTenderNoticeTypes[notice]
			if !exists {
				return nil, contract.Errorf(contract.ErrInvalidInput, "noticeType must be forecast, announcement or result.")
			}
			query.Set("type", code)
		}
		setString("province", "province")
		setString("publishStartTime", "publishStartDate")
		setString("publishEndTime", "publishEndDate")
		return query, setPage()
	case "tianyancha.list_company_news":
		if input["companyName"] == nil && input["companyId"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "companyName or companyId is required.")
		}
		setString("name", "companyName")
		if err := setInt("id", "companyId"); err != nil {
			return nil, err
		}
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, "startDate")); value != "" {
			query.Set("startTime", strings.ReplaceAll(value, "-", ""))
		}
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, "endDate")); value != "" {
			query.Set("endTime", strings.ReplaceAll(value, "-", ""))
		}
		if values, ok, err := providers.ProviderOptionalStrings(input, "tags"); err != nil {
			return nil, err
		} else if ok {
			query.Set("tags", strings.Join(values, ","))
		}
		return query, setPage()
	}

	return query, nil
}

func tianyanchaNormalize(action string, input map[string]any, result any) (any, error) {
	object, _ := result.(map[string]any)
	switch action {
	case "tianyancha.get_company_basic_info":
		if object == nil {
			return map[string]any{"company": nil}, nil
		}
		return map[string]any{"company": object}, nil
	case "tianyancha.verify_company_identity":
		if object == nil {
			return map[string]any{"matchStatus": nil, "remark": nil}, nil
		}
		status, ok, err := providers.ProviderOptionalInt(object, "result")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tianyancha returned invalid company verification data.")
		}
		return map[string]any{"matchStatus": status, "remark": providers.ProviderOptionalString(object, "remark")}, nil
	case "tianyancha.get_company_contact_info", "tianyancha.get_company_judicial_risk",
		"tianyancha.get_company_development_info", "tianyancha.get_company_intellectual_property":
		keys := map[string]string{
			"tianyancha.get_company_contact_info":          "contact",
			"tianyancha.get_company_judicial_risk":         "judicialRisk",
			"tianyancha.get_company_development_info":      "development",
			"tianyancha.get_company_intellectual_property": "intellectualProperty",
		}
		return map[string]any{keys[action]: object}, nil
	case "tianyancha.get_company_annual_reports":
		items, total := tianyanchaPageItems(object)
		return map[string]any{"annualReports": items, "total": total}, nil
	case "tianyancha.get_company_risk":
		if object == nil {
			return map[string]any{"riskLevel": nil, "risks": []any{}}, nil
		}
		risks, ok := object["riskList"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tianyancha returned invalid risk data.")
		}
		return map[string]any{"riskLevel": providers.ProviderOptionalString(object, "riskLevel"), "risks": risks}, nil
	case "tianyancha.get_company_risk_detail":
		riskType, hasType, err := providers.ProviderOptionalInt(input, "riskType")
		if err != nil || !hasType {
			return nil, contract.Errorf(contract.ErrInvalidInput, "riskType is required.")
		}
		pageNum, _, _ := providers.ProviderOptionalInt(input, "pageNum")
		if pageNum == 0 {
			pageNum = 1
		}
		pageSize, _, _ := providers.ProviderOptionalInt(input, "pageSize")
		if pageSize == 0 {
			pageSize = 20
		}
		if object == nil {
			return map[string]any{"riskType": riskType, "records": []any{}, "total": 0, "pageNum": pageNum, "pageSize": pageSize}, nil
		}
		records, ok := object["dataList"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tianyancha returned invalid risk detail data.")
		}
		if detailType, _, err := providers.ProviderOptionalInt(object, "type"); err == nil && detailType != 0 {
			riskType = detailType
		}
		if pn, _, err := providers.ProviderOptionalInt(object, "pn"); err == nil && pn != 0 {
			pageNum = pn
		}
		total, _, _ := providers.ProviderOptionalNumber(object, "count")
		return map[string]any{"riskType": riskType, "records": records, "total": total, "pageNum": pageNum, "pageSize": pageSize}, nil
	case "tianyancha.get_company_actual_control":
		if object == nil {
			return map[string]any{"controllers": []any{}, "paths": map[string]any{}}, nil
		}
		controllers, _ := object["actualControllerList"].([]any)
		if controllers == nil {
			controllers = []any{}
		}
		paths, _ := object["pathMap"].(map[string]any)
		if paths == nil {
			paths = map[string]any{}
		}
		return map[string]any{"controllers": controllers, "paths": paths}, nil
	case "tianyancha.find_company_relationship_paths":
		if object == nil {
			return map[string]any{"hasRelationship": false, "paths": []any{}}, nil
		}
		paths := make([]any, 0)
		for name, value := range object {
			if strings.HasPrefix(name, "p_") {
				if record, ok := value.(map[string]any); ok {
					paths = append(paths, record)
				}
			}
		}
		return map[string]any{"hasRelationship": len(paths) > 0, "paths": paths}, nil
	}

	items, total := tianyanchaPageItems(object)
	pageNum, _, _ := providers.ProviderOptionalInt(input, "pageNum")
	if pageNum == 0 {
		pageNum = 1
	}
	pageSize, _, _ := providers.ProviderOptionalInt(input, "pageSize")
	if pageSize == 0 {
		pageSize = 20
	}

	return map[string]any{tianyanchaPagedKeys[action]: items, "total": total, "pageNum": pageNum, "pageSize": pageSize}, nil
}

func tianyanchaPageItems(object map[string]any) ([]any, float64) {
	if object == nil {
		return []any{}, 0
	}
	items, ok := object["items"].([]any)
	if !ok {
		items = []any{}
	}
	total, _, _ := providers.ProviderOptionalNumber(object, "total")

	return items, total
}
