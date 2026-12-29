package feature_test

import (
	"strconv"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/webtest"
)

func TestRuntimeIdempotencyValidationDepthAndFingerprint(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	auth := client.WithToken(plain)

	blank := auth.WithHeader("Idempotency-Key", "   ").PostJSON("/v1/actions/example.echo", map[string]any{})
	blank.AssertStatus(400)
	if !strings.Contains(blank.Body, "invalid_input") {
		t.Fatalf("blank key = %s", blank.Body)
	}
	tooLong := auth.WithHeader("Idempotency-Key", strings.Repeat("k", 256)).PostJSON("/v1/actions/example.echo", map[string]any{})
	tooLong.AssertStatus(400)

	first := auth.WithHeader("Idempotency-Key", "idem-1").PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	first.AssertStatus(200)
	replay := auth.WithHeader("Idempotency-Key", "idem-1").PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	replay.AssertStatus(200)
	if first.Body != replay.Body {
		t.Fatalf("replay = %s, want %s", replay.Body, first.Body)
	}

	conflict := auth.WithHeader("Idempotency-Key", "idem-1").PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "changed"},
	})
	conflict.AssertStatus(409)
	if !strings.Contains(conflict.Body, "idempotency_key_conflict") {
		t.Fatalf("conflict = %s", conflict.Body)
	}

	// Connection identity is part of the idempotency fingerprint.
	idConn := auth.WithHeader("Idempotency-Key", "idem-2").WithHeader("x-oo-connector-app-id", "99999").PostJSON("/v1/actions/example.echo", map[string]any{})
	idConn.AssertStatus(404)
	withID := auth.WithHeader("Idempotency-Key", "idem-3").PostJSON("/v1/actions/example.echo", map[string]any{})
	withID.AssertStatus(200)
	withOtherID := auth.WithHeader("Idempotency-Key", "idem-3").WithHeader("x-oo-connector-app-id", "88888").
		PostJSON("/v1/actions/example.echo", map[string]any{})
	withOtherID.AssertStatus(409)

	// Input depth guard: nested input must be rejected before execution.
	deep := map[string]any{"leaf": true}
	for range 55 {
		deep = map[string]any{"nested": deep}
	}
	tooDeep := auth.WithHeader("Idempotency-Key", "idem-deep").PostJSON("/v1/actions/example.echo", map[string]any{"input": deep})
	tooDeep.AssertStatus(400)
	if !strings.Contains(tooDeep.Body, "invalid_input") || !strings.Contains(tooDeep.Body, "maximum nesting depth") {
		t.Fatalf("deep input = %s, want invalid_input maximum nesting depth rejection", tooDeep.Body)
	}
}

func TestRuntimeConnectionAliasAndConnectorAppID(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	other := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:               "agent",
		AllowedProxies:     []string{"example"},
		AllowedConnections: []string{"*"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	aliased := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "alias-one"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	foreign := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = other.ID
		c.Provider = "example"
		c.Name = "foreign"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	auth := client.WithToken(plain)

	for _, call := range []func() *webtest.Response{
		func() *webtest.Response {
			return auth.PostJSON("/v1/actions/example.echo", map[string]any{"alias": "alias-one"})
		},
		func() *webtest.Response {
			return auth.WithHeader("x-oo-connector-alias", "alias-one").PostJSON("/v1/actions/example.echo", map[string]any{})
		},
		func() *webtest.Response {
			return auth.WithHeader("x-oo-connector-app-id", strconv.FormatInt(aliased.ID, 10)).PostJSON("/v1/actions/example.echo", map[string]any{})
		},
	} {
		resp := call()
		resp.AssertStatus(200)
		if !strings.Contains(resp.Body, `"connection":"alias-one"`) {
			t.Fatalf("aliased execution = %s, want alias-one", resp.Body)
		}
	}

	// Unknown or foreign connection id never falls back to default.
	auth.WithHeader("x-oo-connector-app-id", strconv.FormatInt(foreign.ID, 10)).
		PostJSON("/v1/actions/example.echo", map[string]any{}).AssertStatus(404)
	auth.WithHeader("x-oo-connector-app-id", "999999").
		PostJSON("/v1/actions/example.echo", map[string]any{}).AssertStatus(404)

	// Conflicting alias and app id are rejected.
	conflict := auth.WithHeader("x-oo-connector-app-id", strconv.FormatInt(aliased.ID, 10)).
		PostJSON("/v1/actions/example.echo", map[string]any{"connectionName": "default"})
	conflict.AssertStatus(400)
	if !strings.Contains(conflict.Body, "invalid_input") {
		t.Fatalf("conflicting alias = %s", conflict.Body)
	}

	// Proxy resolves the same connector identity before calling upstream.
	proxy := auth.WithHeader("x-oo-connector-app-id", strconv.FormatInt(foreign.ID, 10)).
		PostJSON("/v1/proxy/example", map[string]any{"endpoint": "/", "method": "GET"})
	proxy.AssertStatus(404)
}
