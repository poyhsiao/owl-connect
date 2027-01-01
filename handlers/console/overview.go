package console

import (
	"fmt"
	"sort"
	"time"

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

func overviewData(r *web.Request, workspace *models.Workspace) (inertia.Props, error) {
	workspaceID := workspace.ID
	connections, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		OrderBy("id").Get(r)
	if err != nil {
		return nil, err
	}
	count, err := model.Query[models.Run]().Scope(models.RunForWorkspace(workspaceID)).Count(r)
	if err != nil {
		return nil, err
	}
	members, err := model.Query[models.WorkspaceMember]().Scope(models.WorkspaceMemberForWorkspace(workspaceID)).Count(r)
	if err != nil {
		return nil, err
	}
	runs, err := model.Query[models.Run]().
		Scope(models.RunForWorkspace(workspaceID)).
		OrderByDesc("id").Limit(overviewRunLimit).Get(r)
	if err != nil {
		return nil, err
	}

	connected, connectedCount := map[string]bool{}, 0
	for _, connection := range connections {
		if connection.Status == models.ConnectionActive {
			connectedCount++
			connected[connection.Provider] = true
		}
	}

	cat := services.From(r).Catalog
	providerCount, executableActions := 0, 0
	displayNames := map[string]string{}
	providerIcons := []overviewProviderIcon{}
	if cat != nil {
		providers := cat.Providers()
		providerCount = len(providers)
		for _, provider := range providers {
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
		"counts": inertia.Props{
			"connections": connectedCount,
			"runs":        count,
			"members":     members,
			"providers":   providerCount,
			"actions":     executableActions,
		},
		"overview": overviewSummary(runs, displayNames, providerIcons, workspace.Timezone, connectedCount, executableActions),
	}, nil
}

func overviewSummary(
	runs []models.Run,
	displayNames map[string]string,
	providerIcons []overviewProviderIcon,
	timezone string,
	connectedCount, executableActions int,
) inertia.Props {
	location, err := time.LoadLocation(timezone)
	if err != nil || location == nil {
		location = time.UTC
	}
	endDate := startOfLocalDay(time.Now().In(location))
	for _, run := range runs {
		day := startOfLocalDay(run.CreatedAt.In(location))
		if day.After(endDate) {
			endDate = day
		}
	}
	startDate := endDate.AddDate(0, 0, -(overviewTrendDayCount - 1))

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

	failedRuns, allTotals, windowTotals, dayCounts := 0, map[string]int{}, map[string]int{}, map[string]map[string]int{}
	for _, run := range runs {
		if run.Status != models.RunSuccess {
			failedRuns++
		}
		service := run.Service
		if service == "" {
			service = run.Provider
		}
		if service == "" {
			continue
		}
		allTotals[service]++
		key := startOfLocalDay(run.CreatedAt.In(location)).Format("2006-01-02")
		if _, ok := dayIndex[key]; !ok {
			continue
		}
		windowTotals[service]++
		if dayCounts[service] == nil {
			dayCounts[service] = map[string]int{}
		}
		dayCounts[service][key]++
	}

	nameOf := func(service string) string {
		if name := displayNames[service]; name != "" {
			return name
		}
		return service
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

	recentCalls := []overviewRecentCall{}
	for _, service := range ranked(allTotals) {
		if len(recentCalls) >= overviewRecentCallLimit {
			break
		}
		recentCalls = append(recentCalls, overviewRecentCall{
			Service: service,
			Name:    nameOf(service),
			Count:   allTotals[service],
		})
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
