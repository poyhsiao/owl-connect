package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const semrushAPIBaseURL = "https://api.semrush.com"

const (
	semrushDomainRanksColumns        = "Dn,Rk,Or,Ot,Oc,Ad,At,Ac"
	semrushDomainOrganicColumns      = "Ph,Po,Pp,Pd,Nq,Cp,Ur,Tr,Tc,Co,Nr,Td"
	semrushOrganicCompetitorsColumns = "Dn,Cr,Np,Or,Ot,Oc,Ad,At,Ac"
)

type semrushExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSemrushExecutor() *semrushExecutor {
	return &semrushExecutor{client: http.DefaultClient, baseURL: semrushAPIBaseURL}
}

func (e *semrushExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "semrush.")
	secret, err := providers.ProviderAPIKey(req.Credentials, "Semrush", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	query.Set("key", secret)
	switch action {
	case "get_domain_overview":
		query.Set("type", "domain_ranks")
		query.Set("export_columns", semrushDomainRanksColumns)
	case "list_domain_organic_keywords":
		query.Set("type", "domain_organic")
		query.Set("export_columns", semrushDomainOrganicColumns)
		semrushSetReportExtras(query, input)
	case "list_organic_competitors":
		query.Set("type", "domain_organic_organic")
		query.Set("export_columns", semrushOrganicCompetitorsColumns)
		semrushSetReportExtras(query, input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	domain, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return nil, err
	}
	database, err := providers.ProviderInputString(input, "database")
	if err != nil {
		return nil, err
	}
	query.Set("domain", domain)
	query.Set("database", database)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + "/?" + query.Encode(),
		Headers: map[string]string{"accept": "text/csv, text/plain, */*"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	text := string(raw)
	if status < 200 || status >= 300 {
		message := strings.TrimSpace(text)
		if message == "" {
			message = "Semrush request failed."
		}
		return nil, providers.ProviderRedactError(semrushStatusError(status, message), secret)
	}
	report, err := semrushParseCSV(text)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return report, nil
}

func semrushSetReportExtras(query url.Values, input map[string]any) {
	if value, ok := providers.ProviderInteger(input["display_limit"]); ok {
		query.Set("display_limit", strconv.Itoa(value))
	}
	if value, ok := providers.ProviderInteger(input["display_offset"]); ok {
		query.Set("display_offset", strconv.Itoa(value))
	}
	if value := providers.ProviderOptionalString(input, "display_date"); value != "" {
		query.Set("display_date", value)
	}
}

func semrushParseCSV(text string) (map[string]any, error) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "ERROR 50 :: NOTHING FOUND") {
		return map[string]any{"rows": []any{}, "totalRows": 0, "rawHeader": []any{}, "rawText": text}, nil
	}
	if strings.HasPrefix(trimmed, "ERROR") {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, trimmed)
	}
	lines := make([]string, 0)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Semrush returned an empty report")
	}
	header := make([]string, 0)
	for _, column := range strings.Split(lines[0], ";") {
		header = append(header, strings.TrimSpace(column))
	}
	rows := make([]any, 0, len(lines)-1)
	for _, line := range lines[1:] {
		values := strings.Split(line, ";")
		record := make(map[string]any, len(header))
		for i, column := range header {
			value := ""
			if i < len(values) {
				value = values[i]
			}
			record[column] = semrushCSVValue(value)
		}
		rows = append(rows, record)
	}
	rawHeader := make([]any, 0, len(header))
	for _, column := range header {
		rawHeader = append(rawHeader, column)
	}
	return map[string]any{"rows": rows, "totalRows": len(rows), "rawHeader": rawHeader, "rawText": text}, nil
}

func semrushCSVValue(value string) any {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	if semrushPlainNumber(trimmed) {
		if number, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return number
		}
	}
	return trimmed
}

func semrushPlainNumber(value string) bool {
	unsigned := strings.TrimPrefix(value, "-")
	if unsigned == "" {
		return false
	}
	parts := strings.Split(unsigned, ".")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func semrushStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
