package console

import (
	"fmt"
	"sort"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

const (
	overviewTrendDayCount     = 30
	overviewTrendServiceLimit = 4
	overviewRecentCallLimit   = 7
	overviewProviderIconLimit = 4
	overviewRunLimit          = 1000
)

type overviewSeries struct {
	Service string `json:"service"`
	DataKey string `json:"dataKey"`
	Name    string `json:"name"`
	Total   int    `json:"total"`
}

type overviewRecentCall struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
}

type overviewProviderIcon struct {
	Service     string `json:"service"`
	DisplayName string `json:"displayName"`
	IconURL     string `json:"iconUrl,omitempty"`
}

type overviewWindowCount struct {
	Service     string
	Provider    string
	DayKey      string
	CallCount   int64
	FailedCount int64
}

func overviewData(r *web.Request, workspace *models.Workspace) (inertia.Props, error) {
	workspaceID := workspace.ID
	location, err := time.LoadLocation(workspace.Timezone)
	if err != nil || location == nil {
		location = time.UTC
	}
	connections, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}

	// Pointer result lets Max return nil when the workspace has no runs.
	latest, err := model.Query[models.Run]().
		Scope(models.RunForWorkspace(workspaceID)).
		Max[*time.Time](r, "created_at")
	if err != nil {
		return nil, err
	}
	endDate := startOfLocalDay(time.Now().In(location))
	if latest != nil {
		if day := startOfLocalDay((*latest).In(location)); day.After(endDate) {
			endDate = day
		}
	}
	startDate := startOfLocalDay(endDate.AddDate(0, 0, -(overviewTrendDayCount - 1)))

	// runs.created_at is a timestamp without time zone holding UTC wall-clock
	// values, so bounds are UTC instants and day_key converts UTC to local date.
	windowCounts, err := db.Table("runs").
		Select("service", "provider").
		SelectRaw("to_char(((created_at AT TIME ZONE 'UTC') AT TIME ZONE ?)::date, 'YYYY-MM-DD') as day_key", location.String()).
		SelectRaw("count(*) as call_count").
		SelectRaw("count(*) filter (where status <> ?) as failed_count", string(models.RunSuccess)).
		WhereEq("workspace_id", workspaceID).
		WhereGe("created_at", startDate.UTC()).
		WhereLt("created_at", endDate.AddDate(0, 0, 1).UTC()).
		GroupBy("service", "provider", "day_key").
		Get[overviewWindowCount](r)
	if err != nil {
		return nil, err
	}
	recentRuns, err := model.Query[models.Run]().
		Scope(models.RunForWorkspace(workspaceID)).
		OrderByDesc("created_at").OrderByDesc("id").Limit(overviewRunLimit).Get(r)
	if err != nil {
		return nil, err
	}

	connected, connectedCount := map[string]bool{}, 0
	for _, connection := range connections {
		if connection.Status == models.ConnectionActive && connection.AuthType != models.AuthNoAuth {
			connectedCount++
			connected[connection.Provider] = true
		}
	}

	cat := services.From(r).Catalog
	executableActions := 0
	displayNames := map[string]string{}
	providerIcons := []overviewProviderIcon{}
	if cat != nil {
		enabled := cat.EnabledProviders(r, workspaceID)
		for _, provider := range cat.Providers() {
			if !enabled[provider.Service] {
				continue
			}
			displayNames[provider.Service] = provider.DisplayName
			for range provider.Actions {
				if provider.Executor != nil {
					executableActions++
				}
			}
			providerIcons = append(providerIcons, overviewProviderIcon{
				Service:     provider.Service,
				DisplayName: provider.DisplayName,
				IconURL:     provider.IconURL,
			})
		}
		sort.SliceStable(providerIcons, func(i, j int) bool {
			if connected[providerIcons[i].Service] != connected[providerIcons[j].Service] {
				return connected[providerIcons[i].Service]
			}
			return providerIcons[i].DisplayName < providerIcons[j].DisplayName
		})
		if len(providerIcons) > overviewProviderIconLimit {
			providerIcons = providerIcons[:overviewProviderIconLimit]
		}
	}

	return inertia.Props{
		"overview": overviewSummary(windowCounts, recentRuns, displayNames, providerIcons, startDate, endDate, connectedCount, executableActions),
	}, nil
}

func overviewSummary(
	windowCounts []overviewWindowCount,
	recentRuns []models.Run,
	displayNames map[string]string,
	providerIcons []overviewProviderIcon,
	startDate, endDate time.Time,
	connectedCount, executableActions int,
) inertia.Props {
	days := make([]inertia.Props, 0, overviewTrendDayCount)
	dayIndex := map[string]int{}
	for day := startDate; !day.After(endDate); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		dayIndex[key] = len(days)
		days = append(days, inertia.Props{
			"dateKey": key,
			"tick":    day.Format("01/02"),
		})
	}

	nameOf := func(service string) string {
		if name := displayNames[service]; name != "" {
			return name
		}
		return service
	}
	failedRuns, windowTotals, dayCounts := 0, map[string]int{}, map[string]map[string]int{}
	for _, row := range windowCounts {
		failedRuns += int(row.FailedCount)
		service := row.Service
		if service == "" {
			service = row.Provider
		}
		if service == "" {
			continue
		}
		windowTotals[service] += int(row.CallCount)
		if dayCounts[service] == nil {
			dayCounts[service] = map[string]int{}
		}
		dayCounts[service][row.DayKey] += int(row.CallCount)
	}
	recentCalls := []overviewRecentCall{}
	recentIndex := map[string]int{}
	for _, run := range recentRuns {
		service := run.Service
		if service == "" {
			service = run.Provider
		}
		if service == "" {
			continue
		}
		if index, ok := recentIndex[service]; ok {
			recentCalls[index].Count++
		} else if len(recentCalls) < overviewRecentCallLimit {
			recentIndex[service] = len(recentCalls)
			recentCalls = append(recentCalls, overviewRecentCall{Service: service, Name: nameOf(service), Count: 1})
		}
	}

	ranked := func(totals map[string]int) []string {
		services := make([]string, 0, len(totals))
		for service := range totals {
			services = append(services, service)
		}
		sort.Slice(services, func(i, j int) bool {
			if totals[services[i]] != totals[services[j]] {
				return totals[services[i]] > totals[services[j]]
			}
			return nameOf(services[i]) < nameOf(services[j])
		})
		return services
	}

	series := []overviewSeries{}
	for _, service := range ranked(windowTotals) {
		if len(series) >= overviewTrendServiceLimit {
			break
		}
		series = append(series, overviewSeries{
			Service: service,
			DataKey: fmt.Sprintf("series%d", len(series)+1),
			Name:    nameOf(service),
			Total:   windowTotals[service],
		})
	}
	for _, item := range series {
		for key, index := range dayIndex {
			days[index][item.DataKey] = dayCounts[item.Service][key]
		}
	}

	return inertia.Props{
		"providerCount":                len(displayNames),
		"locallyExecutableActionCount": executableActions,
		"connectedCount":               connectedCount,
		"failedRunCount":               failedRuns,
		"providerIcons":                providerIcons,
		"recentCalls":                  recentCalls,
		"callTrend": inertia.Props{
			"days":   days,
			"series": series,
		},
	}
}

func startOfLocalDay(value time.Time) time.Time {
	year, month, day := value.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, value.Location())
}
