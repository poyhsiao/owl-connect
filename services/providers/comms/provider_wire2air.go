package comms

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const wire2AirDefaultBaseURL = "https://msgapi.wire2air.com/rest/v1"

type wire2AirExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWire2AirExecutor() *wire2AirExecutor {
	return &wire2AirExecutor{client: http.DefaultClient, baseURL: wire2AirDefaultBaseURL}
}

func (e *wire2AirExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Wire2Air",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("apikey", ""),
		Headers: map[string]string{"content-type": "application/json"},
		Prepare: wire2AirPrepare,
		Validate: func(action string, input map[string]any) error {
			if action == "wire2air.list_inbound_messages" {
				return wire2AirValidateDateRange(input)
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"wire2air.send_message": {
				Method:   http.MethodPost,
				Path:     "/message",
				Body:     []string{"to", "from", "text", "deliverydatetime", "replypath", "batchname"},
				Required: []string{"to", "from", "text"},
			},
			"wire2air.list_inbound_messages": {
				Method: http.MethodGet,
				Path:   "/message/inbox",
				Query:  []string{"datefrom", "dateto", "TextNumber", "PageNo", "PageSize"},
			},
		},
		Message: func(payload any, _ int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			return providers.ProviderOptionalString(record, "StatusMessage")
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
			}
			return providers.ProviderStatusError(status, message)
		},
	}, req)
}

func wire2AirPrepare(_ string, input map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(input)+5)
	for key, value := range input {
		out[key] = value
	}
	mapping := map[string]string{
		"deliveryDateTime": "deliverydatetime",
		"replyPath":        "replypath",
		"batchName":        "batchname",
		"dateFrom":         "datefrom",
		"dateTo":           "dateto",
		"page":             "PageNo",
		"pageSize":         "PageSize",
	}
	for from, to := range mapping {
		if value, ok := input[from]; ok && value != nil {
			out[to] = value
			delete(out, from)
		}
	}
	return out, nil
}

func wire2AirParseDate(value any) (int64, bool) {
	text, ok := value.(string)
	if !ok {
		return 0, false
	}
	parts := strings.Split(text, "/")
	if len(parts) != 3 {
		return 0, false
	}
	numbers := make([]int, 3)
	for i, part := range parts {
		if part == "" {
			return 0, false
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return 0, false
			}
		}
		parsed, err := strconv.Atoi(part)
		if err != nil {
			return 0, false
		}
		numbers[i] = parsed
	}
	month, day, year := numbers[0], numbers[1], numbers[2]
	if year < 1000 || year > 9999 {
		return 0, false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return 0, false
	}
	return t.UnixMilli(), true
}

func wire2AirValidateDateRange(input map[string]any) error {
	var from, to int64
	if value, ok := input["dateFrom"]; ok && value != nil {
		parsed, valid := wire2AirParseDate(value)
		if !valid {
			return contract.Errorf(contract.ErrInvalidInput, "dateFrom must use M/D/YYYY format.")
		}
		from = parsed
	}
	if value, ok := input["dateTo"]; ok && value != nil {
		parsed, valid := wire2AirParseDate(value)
		if !valid {
			return contract.Errorf(contract.ErrInvalidInput, "dateTo must use M/D/YYYY format.")
		}
		to = parsed
	}
	if from == 0 || to == 0 {
		return nil
	}
	if to < from {
		return contract.Errorf(contract.ErrInvalidInput, "dateTo must not be before dateFrom.")
	}
	if (to-from)/(24*60*60*1000) > 31 {
		return contract.Errorf(contract.ErrInvalidInput, "date range cannot exceed 31 days.")
	}
	return nil
}
