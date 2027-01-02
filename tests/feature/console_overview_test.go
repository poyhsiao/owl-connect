package feature_test

import (
	"fmt"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// BDD console-i18n.feature scenarios 18-19
func TestConsoleOverviewBuildsCallTrendAndRecentCalls(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if err := model.Update(client.Context(), ws, db.Values{"timezone": "Asia/Taipei"}); err != nil {
		t.Fatalf("timezone: %v", err)
	}

	now := time.Now().UTC()
	year, month, day := now.Date()
	at := func(dayOffset, hour int) time.Time {
		return time.Date(year, month, day+dayOffset, hour, 30, 0, 0, time.UTC)
	}
	createRun := func(workspaceID int64, service, action string, status models.RunStatus, created time.Time) {
		run := &models.Run{
			WorkspaceID: workspaceID,
			Provider:    service,
			Service:     service,
			Action:      action,
			Kind:        models.RunKindAction,
			Caller:      models.CallerHTTP,
			Status:      status,
			CreatedAt:   created,
			UpdatedAt:   created,
		}
		if err := model.Create(client.Context(), run); err != nil {
			t.Fatalf("create run: %v", err)
		}
	}

	createRun(ws.ID, "alpha", "alpha.first", models.RunSuccess, at(-3, 16))
	createRun(ws.ID, "alpha", "alpha.second", models.RunSuccess, at(-2, 16))
	createRun(ws.ID, "alpha", "alpha.third", models.RunSuccess, at(-2, 17))
	createRun(ws.ID, "beta", "beta.first", models.RunFailed, at(-1, 3))
	for index := range 8 {
		service := fmt.Sprintf("svc-%02d", index)
		createRun(ws.ID, service, service+".action", models.RunSuccess, at(0, 4+index))
	}

	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "alpha"
		c.AuthType = models.AuthNoAuth
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "beta"
	})

	other := client.Create(factories.Workspace)
	createRun(other.ID, "foreign", "foreign.action", models.RunFailed, at(0, 4))

	page := client.ActingAs(&user).Get("/console/overview").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.overview.connectedCount", 1)
	page.AssertProp("data.overview.failedRunCount", 1)
	page.AssertProp("data.overview.recentCalls.0.service", "svc-07")
	page.AssertProp("data.overview.recentCalls.0.count", 1)
	page.AssertProp("data.overview.recentCalls.6.service", "svc-01")
	page.AssertPropMissing("data.overview.recentCalls.7")
	page.AssertProp("data.overview.callTrend.series.0.service", "alpha")
	page.AssertProp("data.overview.callTrend.series.0.total", 3)
	page.AssertProp("data.overview.callTrend.series.0.name", "alpha")
	page.AssertProp("data.overview.callTrend.series.1.service", "beta")
	page.AssertPropMissing("data.overview.callTrend.series.4")

	// Verify the 30-day window and local-day bucketing of the 16:30 UTC run.
	days := page.Prop[[]any]("data.overview.callTrend.days")
	if len(days) != 30 {
		t.Fatalf("expected 30 trend days, got %d", len(days))
	}
	taipei := mustLoadLocation(t, "Asia/Taipei")
	localKey := func(value time.Time) string { return value.In(taipei).Format("2006-01-02") }
	last := days[len(days)-1].(map[string]any)
	if last["dateKey"] != localKey(now) {
		t.Fatalf("expected last trend day %s, got %v", localKey(now), last["dateKey"])
	}
	counts := map[string]any{}
	for _, item := range days {
		row := item.(map[string]any)
		counts[row["dateKey"].(string)] = row["series1"]
	}
	if counts[localKey(at(-2, 16))] != float64(2) || counts[localKey(at(-3, 16))] != float64(1) {
		t.Fatalf("alpha calls are not bucketed by workspace timezone: %v", counts)
	}
}

func TestConsoleOverviewAggregatesFullWindowAndEnabledProviders(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if err := model.Update(client.Context(), ws, db.Values{"timezone": "UTC"}); err != nil {
		t.Fatalf("timezone: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	createRun := func(service string, status models.RunStatus, created time.Time) {
		run := &models.Run{
			WorkspaceID: ws.ID,
			Provider:    service,
			Service:     service,
			Action:      service + ".action",
			Kind:        models.RunKindAction,
			Caller:      models.CallerHTTP,
			Status:      status,
			CreatedAt:   created,
			UpdatedAt:   created,
		}
		if err := model.Create(client.Context(), run); err != nil {
			t.Fatalf("create run: %v", err)
		}
	}

	for index := range 1002 {
		createRun("bulk", models.RunSuccess, now.Add(-time.Duration(index)*time.Second))
	}
	createRun("older", models.RunFailed, now.AddDate(0, 0, -25))

	page := client.ActingAs(&user).Get("/console/overview").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.overview.failedRunCount", 1)
	page.AssertProp("data.overview.callTrend.series.0.service", "bulk")
	page.AssertProp("data.overview.callTrend.series.0.total", 1002)
	page.AssertProp("data.overview.callTrend.series.1.service", "older")
	page.AssertProp("data.overview.callTrend.series.1.total", 1)

	enabled := services.From(client.Context()).Catalog.EnabledProviders(client.Context(), ws.ID)
	page.AssertProp("data.overview.providerCount", len(enabled))

	if err := model.Create(client.Context(), &models.ProviderPreference{
		WorkspaceID: ws.ID,
		Service:     "mail",
		Enabled:     false,
	}); err != nil {
		t.Fatalf("disable mail: %v", err)
	}

	page = client.ActingAs(&user).Get("/console/overview").AssertOK().AssertInertia("console/Console")
	enabled = services.From(client.Context()).Catalog.EnabledProviders(client.Context(), ws.ID)
	page.AssertProp("data.overview.providerCount", len(enabled))
	icons := page.Prop[[]any]("data.overview.providerIcons")
	for _, icon := range icons {
		if icon.(map[string]any)["service"] == "mail" {
			t.Fatalf("disabled provider mail still appears in overview providerIcons: %v", icons)
		}
	}
}

func TestConsoleOverviewEmptyWorkspaceAndNonUTCLowerBoundary(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if err := model.Update(client.Context(), ws, db.Values{"timezone": "Asia/Taipei"}); err != nil {
		t.Fatalf("timezone: %v", err)
	}

	empty := client.ActingAs(&user).Get("/console/overview").AssertOK().AssertInertia("console/Console")
	if got := len(empty.Prop[[]any]("data.overview.callTrend.days")); got != 30 {
		t.Fatalf("expected 30 trend days for empty workspace, got %d", got)
	}
	if got := empty.Prop[float64]("data.overview.failedRunCount"); got != 0 {
		t.Fatalf("expected 0 failed runs for empty workspace, got %v", got)
	}

	taipei := mustLoadLocation(t, "Asia/Taipei")
	localNow := time.Now().In(taipei)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, taipei)
	windowStart := today.AddDate(0, 0, -29)

	createRun := func(service string, status models.RunStatus, created time.Time) {
		run := &models.Run{
			WorkspaceID: ws.ID,
			Provider:    service,
			Service:     service,
			Action:      service + ".action",
			Kind:        models.RunKindAction,
			Caller:      models.CallerHTTP,
			Status:      status,
			CreatedAt:   created,
			UpdatedAt:   created,
		}
		if err := model.Create(client.Context(), run); err != nil {
			t.Fatalf("create run: %v", err)
		}
	}

	// Asia/Taipei local midnight is 16:00 UTC of the previous day; the window
	// filter must compare against UTC wall-clock, not local wall-clock.
	createRun("edge-start", models.RunFailed, windowStart.UTC())
	createRun("edge-before", models.RunSuccess, windowStart.UTC().Add(-time.Second))

	page := client.ActingAs(&user).Get("/console/overview").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.overview.failedRunCount", 1)
	page.AssertProp("data.overview.callTrend.series.0.service", "edge-start")
	page.AssertProp("data.overview.callTrend.series.0.total", 1)
	page.AssertPropMissing("data.overview.callTrend.series.1")
}

func mustLoadLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	return location
}
