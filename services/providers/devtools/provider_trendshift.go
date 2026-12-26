package devtools

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const trendshiftBaseURL = "https://api.trendshift.io"

type trendshiftExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTrendshiftExecutor() *trendshiftExecutor {
	return &trendshiftExecutor{client: http.DefaultClient, baseURL: trendshiftBaseURL}
}

func (e *trendshiftExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Trendshift",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"detail", "title", "message"} {
					if message, ok := record[key].(string); ok && message != "" {
						return message
					}
				}
			}
			return "Trendshift request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "trendshift.list_engagement_spikes":
				if _, err := providers.ProviderInputString(input, "metric"); err != nil {
					return err
				}
				minGain, hasMin, err := providers.ProviderOptionalInt(input, "minGain")
				if err != nil {
					return err
				}
				maxGain, hasMax, err := providers.ProviderOptionalInt(input, "maxGain")
				if err != nil {
					return err
				}
				if hasMin && hasMax && maxGain < minGain {
					return contract.Errorf(contract.ErrInvalidInput, "maxGain must be greater than or equal to minGain.")
				}
			case "trendshift.get_trending_daily_by_date", "trendshift.get_github_trending_by_date":
				if _, err := providers.ProviderInputString(input, "date"); err != nil {
					return err
				}
			case "trendshift.get_trending_weekly_by_period", "trendshift.get_trending_monthly_by_period",
				"trendshift.get_trending_yearly_by_period":
				for _, key := range []string{"year", "week", "month"} {
					if key == "week" && action != "trendshift.get_trending_weekly_by_period" {
						continue
					}
					if key == "month" && action != "trendshift.get_trending_monthly_by_period" {
						continue
					}
					if _, ok, err := providers.ProviderOptionalInt(input, key); err != nil || !ok {
						return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
					}
				}
			}
			return nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			for inputKey, queryKey := range map[string]string{
				"minGain": "min_gain", "maxGain": "max_gain",
				"startDate": "start_date", "endDate": "end_date",
			} {
				if value, ok := input[inputKey]; ok && value != nil {
					out[queryKey] = value
				}
			}
			return out, nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			switch action {
			case "trendshift.list_engagement_spikes":
				metric, err := providers.ProviderInputString(input, "metric")
				if err != nil {
					return "", err
				}
				return "/v1/engagement-spikes/" + providers.JSEncode(metric), nil
			case "trendshift.get_trending_daily_by_date", "trendshift.get_github_trending_by_date":
				date, err := providers.ProviderInputString(input, "date")
				if err != nil {
					return "", err
				}
				prefix := "/v1/trending/daily/"
				if action == "trendshift.get_github_trending_by_date" {
					prefix = "/v1/github-trending/"
				}
				return prefix + providers.JSEncode(date), nil
			case "trendshift.get_trending_weekly_by_period":
				year, _, _ := providers.ProviderOptionalInt(input, "year")
				week, _, _ := providers.ProviderOptionalInt(input, "week")
				return fmt.Sprintf("/v1/trending/weekly/%d/%d", year, week), nil
			case "trendshift.get_trending_monthly_by_period":
				year, _, _ := providers.ProviderOptionalInt(input, "year")
				month, _, _ := providers.ProviderOptionalInt(input, "month")
				return fmt.Sprintf("/v1/trending/monthly/%d/%d", year, month), nil
			case "trendshift.get_trending_yearly_by_period":
				year, _, _ := providers.ProviderOptionalInt(input, "year")
				return fmt.Sprintf("/v1/trending/yearly/%d", year), nil
			default:
				return path, nil
			}
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Trendshift returned an invalid JSON object.")
			}
			if action == "trendshift.list_github_trending" || action == "trendshift.get_github_trending_by_date" {
				return map[string]any{
					"trend_date": record["trend_date"],
					"language":   record["language"],
					"data":       record["data"],
				}, nil
			}
			return map[string]any{"data": record["data"], "next_cursor": record["next_cursor"]}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"trendshift.list_engagement_spikes": {
				Path:  "/v1/engagement-spikes/__METRIC__",
				Query: []string{"min_gain", "max_gain", "start_date", "end_date", "limit", "cursor"},
			},
			"trendshift.list_trending_daily":            {Path: "/v1/trending/daily", Query: []string{"language", "limit", "cursor"}},
			"trendshift.get_trending_daily_by_date":     {Path: "/v1/trending/daily/__DATE__", Query: []string{"language", "limit", "cursor"}},
			"trendshift.list_trending_weekly":           {Path: "/v1/trending/weekly", Query: []string{"language", "limit", "cursor"}},
			"trendshift.get_trending_weekly_by_period":  {Path: "/v1/trending/weekly/__PERIOD__", Query: []string{"language", "limit", "cursor"}},
			"trendshift.list_trending_monthly":          {Path: "/v1/trending/monthly", Query: []string{"language", "limit", "cursor"}},
			"trendshift.get_trending_monthly_by_period": {Path: "/v1/trending/monthly/__PERIOD__", Query: []string{"language", "limit", "cursor"}},
			"trendshift.list_trending_yearly":           {Path: "/v1/trending/yearly", Query: []string{"language", "limit", "cursor"}},
			"trendshift.get_trending_yearly_by_period":  {Path: "/v1/trending/yearly/__PERIOD__", Query: []string{"language", "limit", "cursor"}},
			"trendshift.list_github_trending":           {Path: "/v1/github-trending", Query: []string{"language"}},
			"trendshift.get_github_trending_by_date":    {Path: "/v1/github-trending/__DATE__", Query: []string{"language"}},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
