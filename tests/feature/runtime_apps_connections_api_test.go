package feature_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/model"
)

func TestRuntimeAppsEndpointsArePolicyAwareAndIsolated(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	other := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:               "agent",
		AllowedConnections: []string{"allowed"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "trello"
		c.Name = "allowed"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"k","apiToken":"t"}`)
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "abuseipdb"
		c.Name = "blocked"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"secret"}`)
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = other.ID
		c.Provider = "trello"
		c.Name = "foreign"
		c.AuthType = models.AuthCustomCredential
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"foreign-key"}`)
	})

	auth := client.WithToken(plain)
	list := auth.GetJSON("/v1/apps")
	list.AssertStatus(200)
	var apps []map[string]any
	if err := json.Unmarshal([]byte(list.Body), &apps); err != nil {
		t.Fatalf("decode apps: %v", err)
	}
	storedApps, virtualApps := 0, 0
	for _, app := range apps {
		if app["virtual"] == true {
			virtualApps++
			continue
		}
		storedApps++
	}
	if storedApps != 2 || virtualApps == 0 {
		t.Fatalf("apps = %s, want the two stored apps plus virtual no_auth connections", list.Body)
	}
	if strings.Contains(list.Body, "secret") || strings.Contains(list.Body, "foreign-key") || strings.Contains(list.Body, "foreign") {
		t.Fatalf("apps leaked credentials or foreign workspace: %s", list.Body)
	}

	authenticated := auth.GetJSON("/v1/apps/authenticated?service=trello&service=abuseipdb&service=example")
	authenticated.AssertStatus(200)
	var servicesList []string
	if err := json.Unmarshal([]byte(authenticated.Body), &servicesList); err != nil {
		t.Fatalf("decode authenticated: %v", err)
	}
	if len(servicesList) != 1 || servicesList[0] != "trello" {
		t.Fatalf("authenticated = %v, want [trello]", servicesList)
	}

	byService := auth.GetJSON("/v1/apps/services/abuseipdb")
	byService.AssertStatus(200)
	var blocked []map[string]any
	if err := json.Unmarshal([]byte(byService.Body), &blocked); err != nil {
		t.Fatalf("decode byService: %v", err)
	}
	if len(blocked) != 0 {
		t.Fatalf("blocked service = %s, want empty", byService.Body)
	}
	auth.GetJSON("/v1/apps/services/trello").AssertStatus(200)
	client.GetJSON("/v1/apps").AssertStatus(401)
}

// BDD runtime-access.feature scenarios 6
func TestRuntimeByIDConnectEnforcesConnectionScope(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:               "agent",
		AllowedConnections: []string{"allowed"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	blocked := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "abuseipdb"
		c.Name = "blocked"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"original"}`)
	})

	resp := client.WithToken(plain).PostJSON(
		"/v1/connections/by-id/"+strconv.FormatInt(blocked.ID, 10)+"/connect/api-key",
		map[string]any{"apiKey": "rotated"},
	)
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "policy_denied") {
		t.Fatalf("reconnect = %s, want policy_denied", resp.Body)
	}
	stored, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("id", blocked.ID).
		First(client.Context())
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if strings.Contains(stored.CredentialJSON(), "rotated") {
		t.Fatalf("credentials changed for an out-of-scope connection")
	}
}

func TestRuntimeConnectionsAndConnectionRequestsAPI(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	other := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	auth := client.WithToken(plain)

	foreign := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = other.ID
		c.Provider = "abuseipdb"
		c.Name = "default"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"foreign"}`)
	})

	// Connect via API key: validates, creates a connection and settles the request.
	connect := auth.PostJSON("/v1/connections/abuseipdb/connect/api-key", map[string]any{
		"apiKey": "local-key-123",
	})
	connect.AssertStatus(200)
	var created map[string]any
	if err := json.Unmarshal([]byte(connect.Body), &created); err != nil {
		t.Fatalf("decode connect: %v", err)
	}
	if created["service"] != "abuseipdb" || created["status"] != "active" {
		t.Fatalf("created = %s", connect.Body)
	}
	if strings.Contains(connect.Body, "local-key-123") {
		t.Fatalf("connect response leaked credential: %s", connect.Body)
	}
	id := created["id"].(string)

	list := auth.GetJSON("/v1/connections")
	list.AssertStatus(200)
	if !strings.Contains(list.Body, `"service":"abuseipdb"`) || strings.Contains(list.Body, "local-key-123") || strings.Contains(list.Body, "foreign") {
		t.Fatalf("connections = %s", list.Body)
	}
	auth.GetJSON("/v1/connections?status=active").AssertStatus(200)
	auth.GetJSON("/v1/connections?status=invalid").AssertStatus(400)
	auth.GetJSON("/v1/connections?status=error").AssertStatus(400)
	auth.GetJSON("/v1/connections/by-id/" + id).AssertStatus(200)
	auth.GetJSON("/v1/connections/by-id/" + strconv.FormatInt(foreign.ID, 10)).AssertStatus(404)

	// Connection request status lookup by opaque state handle, isolated per workspace.
	request := &models.ConnectionRequest{
		WorkspaceID: ws.ID,
		Provider:    "abuseipdb",
		Name:        "pending",
		Kind:        models.ConnectionRequestLocal,
		AuthType:    models.AuthAPIKey,
		State:       "req-local-state",
		Status:      models.ConnectionRequestInitiated,
		ExpiresAt:   time.Now().Add(time.Hour),
	}
	if err := model.Create(client.Context(), request); err != nil {
		t.Fatalf("create request: %v", err)
	}
	foreignRequest := &models.ConnectionRequest{
		WorkspaceID: other.ID,
		Provider:    "abuseipdb",
		Name:        "foreign-pending",
		Kind:        models.ConnectionRequestLocal,
		AuthType:    models.AuthAPIKey,
		State:       "req-foreign-state",
		Status:      models.ConnectionRequestInitiated,
		ExpiresAt:   time.Now().Add(time.Hour),
	}
	if err := model.Create(client.Context(), foreignRequest); err != nil {
		t.Fatalf("create foreign request: %v", err)
	}
	status := auth.GetJSON("/v1/connection-requests/" + request.State)
	status.AssertStatus(200)
	if !strings.Contains(status.Body, `"status":"initiated"`) || !strings.Contains(status.Body, `"service":"abuseipdb"`) {
		t.Fatalf("request status = %s", status.Body)
	}
	auth.GetJSON("/v1/connection-requests/" + foreignRequest.State).AssertStatus(404)
	auth.GetJSON("/v1/connection-requests/missing-state").AssertStatus(404)

	// Custom credential connection creation and reconnect by stable app id.
	createdCustom := auth.PostJSON("/v1/connections/trello/connect/custom-credential", map[string]any{
		"values": map[string]string{"apiKey": "k1", "apiToken": "t1"},
	})
	createdCustom.AssertStatus(200)
	if strings.Contains(createdCustom.Body, "k1") || !strings.Contains(createdCustom.Body, `"service":"trello"`) {
		t.Fatalf("custom credential connect = %s", createdCustom.Body)
	}
	var custom map[string]any
	if err := json.Unmarshal([]byte(createdCustom.Body), &custom); err != nil {
		t.Fatalf("decode custom: %v", err)
	}
	reconnect := auth.PostJSON("/v1/connections/by-id/"+custom["id"].(string)+"/connect/custom-credential", map[string]any{
		"values": map[string]string{"apiKey": "k2", "apiToken": "t2"},
	})
	if reconnect.Status != 200 {
		detail := auth.GetJSON("/v1/connections/by-id/" + custom["id"].(string))
		t.Fatalf("reconnect = %s, target = %s", reconnect.Body, detail.Body)
	}
	if !strings.Contains(reconnect.Body, `"alias":"`+custom["alias"].(string)+`"`) {
		t.Fatalf("reconnect = %s, want same connection name", reconnect.Body)
	}
	auth.PostJSON("/v1/connections/by-id/"+strconv.FormatInt(foreign.ID, 10)+"/connect/api-key", map[string]any{
		"apiKey": "foreign",
	}).AssertStatus(404)
}

func TestRuntimeConnectionsEndpointsEnforceConnectionScope(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:               "agent",
		AllowedConnections: []string{"allowed"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	allowed := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "abuseipdb"
		c.Name = "allowed"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"original"}`)
	})
	blocked := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "abuseipdb"
		c.Name = "blocked"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"apiKey":"secret"}`)
	})
	blockedRequest := &models.ConnectionRequest{
		WorkspaceID: ws.ID, Provider: "abuseipdb", Name: "blocked",
		Kind: models.ConnectionRequestLocal, AuthType: models.AuthAPIKey,
		State: "req-blocked", Status: models.ConnectionRequestInitiated,
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := model.Create(client.Context(), blockedRequest); err != nil {
		t.Fatalf("create request: %v", err)
	}

	auth := client.WithToken(plain)
	list := auth.GetJSON("/v1/connections")
	list.AssertStatus(200)
	if !strings.Contains(list.Body, `"alias":"allowed"`) || strings.Contains(list.Body, "blocked") {
		t.Fatalf("connections = %s, want allowed only", list.Body)
	}
	detail := auth.GetJSON("/v1/connections/by-id/" + strconv.FormatInt(blocked.ID, 10))
	detail.AssertStatus(403)
	if !strings.Contains(detail.Body, "policy_denied") {
		t.Fatalf("by-id = %s, want policy_denied", detail.Body)
	}
	request := auth.GetJSON("/v1/connection-requests/req-blocked")
	request.AssertStatus(403)
	if !strings.Contains(request.Body, "policy_denied") {
		t.Fatalf("connection request = %s, want policy_denied", request.Body)
	}

	connect := auth.PostJSON("/v1/connections/abuseipdb/connect/api-key", map[string]any{"apiKey": "new-key"})
	connect.AssertStatus(403)
	if !strings.Contains(connect.Body, "policy_denied") {
		t.Fatalf("connect = %s, want policy_denied", connect.Body)
	}
	custom := auth.PostJSON("/v1/connections/trello/connect/custom-credential", map[string]any{
		"values": map[string]string{"apiKey": "k1", "apiToken": "t1"},
	})
	custom.AssertStatus(403)

	// Rotating an in-scope connection by id still works.
	rotated := auth.PostJSON("/v1/connections/by-id/"+strconv.FormatInt(allowed.ID, 10)+"/connect/api-key", map[string]any{
		"apiKey": "rotated",
	})
	rotated.AssertStatus(200)
	stored, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(ws.ID)).
		WhereEq("id", blocked.ID).
		First(client.Context())
	if err != nil {
		t.Fatalf("reload blocked: %v", err)
	}
	if !strings.Contains(stored.CredentialJSON(), "secret") {
		t.Fatalf("out-of-scope credentials changed")
	}
}
