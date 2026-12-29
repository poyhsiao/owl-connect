package knowledge

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const qichachaAPIHost = "https://api.qichacha.com"

var qichachaPaths = map[string]string{
	"qichacha.list_company_shareholders":           "/ECIPartner/GetList",
	"qichacha.list_company_historical_investments": "/HistoryInvestmentCheck/GetList",
}

type qichachaCredential struct {
	AppKey    string `json:"appKey"`
	SecretKey string `json:"secretKey"`
}

type qichachaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQichachaExecutor() *qichachaExecutor {
	return &qichachaExecutor{client: http.DefaultClient, baseURL: qichachaAPIHost}
}

func (e *qichachaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := qichachaPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential qichachaCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qichacha Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qichacha Connection credential must be a JSON object.")
	}
	credential.AppKey = strings.TrimSpace(credential.AppKey)
	credential.SecretKey = strings.TrimSpace(credential.SecretKey)
	if credential.AppKey == "" || credential.SecretKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "appKey and secretKey are required.")
	}
	searchKey, err := providers.ProviderInputString(req.Input, "searchKey")
	if err != nil {
		return nil, err
	}
	pageIndex := 1
	if value, present, err := providers.ProviderOptionalInt(req.Input, "pageIndex"); err != nil {
		return nil, err
	} else if present {
		pageIndex = value
	}
	pageSize := 10
	if value, present, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
		return nil, err
	} else if present {
		pageSize = value
	}

	timespan := strconv.FormatInt(time.Now().Unix(), 10)
	sum := md5.Sum([]byte(credential.AppKey + timespan + credential.SecretKey))
	token := strings.ToUpper(hex.EncodeToString(sum[:]))
	query := url.Values{}
	query.Set("key", credential.AppKey)
	query.Set("searchKey", searchKey)
	query.Set("pageIndex", strconv.Itoa(pageIndex))
	query.Set("pageSize", strconv.Itoa(pageSize))
	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = qichachaAPIHost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    base + path + "?" + query.Encode(),
		Headers: map[string]string{
			"accept":   "application/json",
			"Timespan": timespan,
			"Token":    token,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.SecretKey, token)
	}
	payload, err := providers.ProviderJSONObject(raw, "Qichacha")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.SecretKey, token)
	}
	if status < 200 || status >= 300 || qichachaString(payload, "Status") != "200" {
		message := qichachaString(payload, "Message")
		if message == "" {
			message = fmt.Sprintf("Qichacha request failed with HTTP %d", status)
		}
		lower := strings.ToLower(message)
		if status == http.StatusTooManyRequests || strings.Contains(lower, "频率") || strings.Contains(lower, "限流") || strings.Contains(lower, "too many") {
			status = http.StatusTooManyRequests
		}

		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), credential.SecretKey, token)
	}

	records := qichachaRecords(payload)
	paging, _ := payload["Paging"].(map[string]any)
	common := map[string]any{
		"pageIndex":    qichachaInt(paging, "PageIndex", pageIndex),
		"pageSize":     qichachaInt(paging, "PageSize", pageSize),
		"totalRecords": qichachaInt(paging, "TotalRecords", len(records)),
		"verifyResult": providers.ProviderNullableNumber(qichachaField(payload["Result"], "VerifyResult")),
		"orderNumber":  providers.ProviderNullableString(qichachaField(payload, "OrderNumber")),
	}
	entries := make([]any, 0, len(records))
	for _, record := range records {
		if req.ActionID == "qichacha.list_company_shareholders" {
			entries = append(entries, normalizeQichachaShareholder(record))
		} else {
			entries = append(entries, normalizeQichachaHistoricalInvestment(record))
		}
	}
	if req.ActionID == "qichacha.list_company_shareholders" {
		common["shareholders"] = entries
	} else {
		common["historicalInvestments"] = entries
	}

	return common, nil
}

func qichachaString(record map[string]any, key string) string {
	text, _ := record[key].(string)

	return text
}

func qichachaField(value any, key string) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return record[key]
}

func qichachaInt(record map[string]any, key string, fallback int) int {
	if value, ok := providers.ProviderInteger(record[key]); ok {
		return value
	}

	return fallback
}

func qichachaRecords(payload map[string]any) []map[string]any {
	var items []any
	switch result := payload["Result"].(type) {
	case []any:
		items = result
	case map[string]any:
		items, _ = result["Data"].([]any)
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func qichachaNullableString(record map[string]any, key string) any {
	value, _ := record[key].(string)

	return providers.ProviderNullableString(value)
}

func normalizeQichachaShareholder(record map[string]any) map[string]any {
	subscribed := make([]any, 0)
	if list, ok := record["SubscribedList"].([]any); ok {
		for _, item := range list {
			if part, ok := item.(map[string]any); ok {
				subscribed = append(subscribed, map[string]any{
					"contributionType": qichachaNullableString(part, "ContributionType"),
					"capital":          qichachaNullableString(part, "Capital"),
					"date":             qichachaNullableString(part, "Date"),
				})
			}
		}
	}

	return map[string]any{
		"keyNo":                     qichachaNullableString(record, "KeyNo"),
		"name":                      qichachaNullableString(record, "StockName"),
		"type":                      qichachaNullableString(record, "StockType"),
		"stockPercent":              qichachaNullableString(record, "StockPercent"),
		"subscribedAmount":          qichachaNullableString(record, "ShouldCapi"),
		"subscribedCapital":         qichachaNullableString(record, "SubscribedCapital"),
		"subscribedCapitalUnit":     qichachaNullableString(record, "SubscribedCapitalUnit"),
		"subscribedCapitalCurrency": qichachaNullableString(record, "SubscribedCapitalCCY"),
		"subscribedDate":            qichachaNullableString(record, "ShoudDate"),
		"stakeDate":                 qichachaNullableString(record, "StakeDate"),
		"creditCode":                qichachaNullableString(record, "CreditCode"),
		"area":                      qichachaNullableString(record, "Area"),
		"subscriptions":             subscribed,
	}
}

func normalizeQichachaHistoricalInvestment(record map[string]any) map[string]any {
	representative, _ := record["OperInfo"].(map[string]any)
	var legal any
	if representative != nil {
		legal = map[string]any{
			"keyNo": qichachaNullableString(representative, "KeyNo"),
			"name":  qichachaNullableString(representative, "Name"),
		}
	}

	return map[string]any{
		"keyNo":                     qichachaNullableString(record, "KeyNo"),
		"companyName":               qichachaNullableString(record, "CompanyName"),
		"legalRepresentative":       providers.ProviderNullableObject(legal),
		"registeredCapital":         qichachaNullableString(record, "RegistCapi"),
		"registeredCapitalValue":    qichachaNullableString(record, "RegisteredCapital"),
		"registeredCapitalUnit":     qichachaNullableString(record, "RegisteredCapitalUnit"),
		"registeredCapitalCurrency": qichachaNullableString(record, "RegisteredCapitalCCY"),
		"fundedRatio":               qichachaNullableString(record, "FundedRatio"),
		"status":                    qichachaNullableString(record, "Status"),
		"startDate":                 qichachaNullableString(record, "StartDate"),
		"subscribedAmount":          qichachaNullableString(record, "ShouldCapi"),
		"subscribedCapital":         qichachaNullableString(record, "SubscribedCapital"),
		"subscribedCapitalUnit":     qichachaNullableString(record, "SubscribedCapitalUnit"),
		"subscribedCapitalCurrency": qichachaNullableString(record, "SubscribedCapitalCCY"),
		"exitDate":                  qichachaNullableString(record, "ExitDate"),
	}
}
