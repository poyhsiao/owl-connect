package feature_test

import (
	"context"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

// fakeSaasRemote is the managed SaaS boundary in tests: it answers from memory
// and records every account it was asked to release, so the hosted flows run
// without a network.
type fakeSaasRemote struct {
	request *services.SaasRemoteRequest
	account *services.SaasRemoteAccount
	deleted []string
}

func (f *fakeSaasRemote) CreateLink(_ context.Context, project *models.ManagedProject, providerConfigID, externalUserID, alias, _ string) (*services.SaasRemoteRequest, error) {
	f.request.ID = "remote_1"
	f.request.ProjectID = project.ProjectID
	f.request.ProviderConfigID = providerConfigID
	f.request.ExternalUserID = externalUserID
	f.request.Service = "example"
	f.request.Alias = &alias
	f.request.AuthorizationURL = project.BaseURL + "/oauth/authorize?state=x"

	return f.request, nil
}

func (f *fakeSaasRemote) GetRequest(_ context.Context, project *models.ManagedProject, remoteID string) (*services.SaasRemoteRequest, error) {
	f.request.ID = remoteID
	f.request.ProjectID = project.ProjectID

	return f.request, nil
}

func (f *fakeSaasRemote) GetAccount(_ context.Context, _ *models.ManagedProject, providerConfigID, externalUserID, accountID, service string) (*services.SaasRemoteAccount, error) {
	f.account.ProviderConfigID = providerConfigID
	f.account.ExternalUserID = externalUserID
	f.account.ConnectedAccountID = accountID
	f.account.Service = service
	f.account.Alias = f.request.Alias

	return f.account, nil
}

func (f *fakeSaasRemote) DeleteAccount(_ context.Context, _ *models.ManagedProject, _, _, accountID string) error {
	f.deleted = append(f.deleted, accountID)

	return nil
}

func newFakeSaasRemote() *fakeSaasRemote {
	return &fakeSaasRemote{
		request: &services.SaasRemoteRequest{
			Status:    "initiated",
			ExpiresAt: "2999-01-01T00:00:00Z",
		},
		account: &services.SaasRemoteAccount{
			Status:            "active",
			ProviderAccountID: new("provider-account-1"),
		},
	}
}

// startHosted runs one hosted authorization through the fake adapter and
// returns the service, the fake and the pending request.
func startHosted(t *testing.T, remote *fakeSaasRemote) (*laraveltest.Client, *services.SaasService, *models.ConnectionRequest) {
	t.Helper()
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	createOAuthSource(t, client, "example", "pc_1")
	if err := model.Create(ctx, &models.InstanceIdentity{ID: 1, InstanceID: "instance_1"}); err != nil {
		t.Fatalf("create instance identity: %v", err)
	}
	httpclienttest.New(client).PreventStrayRequests()
	workspace := client.Create(factories.Workspace)
	service := &services.SaasService{Remote: remote}
	start, err := service.StartRequest(ctx, services.SaasRequestInput{
		WorkspaceID: workspace.ID,
		Provider:    "example",
		Name:        "hosted",
	})
	if err != nil {
		t.Fatalf("start saas request: %v", err)
	}
	if start == nil || start.Request == nil {
		t.Fatal("hosted source configured but no SaaS request was started")
	}

	return client, service, start.Request
}

// The whole hosted lifecycle - start, poll to completion, retire and cleanup -
// runs against the fake remote adapter.
func TestSaasHostedLifecycleThroughFakeRemote(t *testing.T) {
	remote := newFakeSaasRemote()
	client, service, request := startHosted(t, remote)
	ctx := client.Context()

	if request.Status != models.ConnectionRequestInitiated || request.RemoteRequestID == nil || *request.RemoteRequestID != "remote_1" {
		t.Fatalf("started request = %+v, want pending for remote_1", request)
	}

	remote.request.Status = "connected"
	remote.request.ConnectedAccountID = new("account_1")
	completed, err := service.CompleteByState(ctx, request.State)
	if err != nil {
		t.Fatalf("complete request: %v", err)
	}
	if completed.Status != models.ConnectionRequestConnected || completed.ConnectionID == nil {
		t.Fatalf("completed request = %+v, want connected", completed)
	}

	workspace := request.WorkspaceID
	user := client.Create(factories.User)
	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).RetireConnection(ctx, workspace, *completed.ConnectionID, user.ID, "retired"); err != nil {
		t.Fatalf("retire connection: %v", err)
	}
	if err := service.RunCleanup(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	if len(remote.deleted) != 1 || remote.deleted[0] != "account_1" {
		t.Fatalf("released accounts = %v, want [account_1]", remote.deleted)
	}
	if _, err := model.Query[models.SaasCleanup]().WhereEq("id", "account:mp_1:account_1").First(ctx); err == nil {
		t.Fatal("cleanup row still exists after the remote account was released")
	}
}

// Expiry settles the request through the shared transition, which queues the
// remote resources for the same fake-driven cleanup.
func TestSaasExpiredRequestCleanupThroughFakeRemote(t *testing.T) {
	remote := newFakeSaasRemote()
	client, service, request := startHosted(t, remote)
	ctx := client.Context()

	if _, err := db.From(ctx).Exec(ctx, "update connection_requests set expires_at = ? where id = ?", time.Now().Add(-time.Minute), request.ID); err != nil {
		t.Fatalf("expire request: %v", err)
	}
	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).ExpireRequests(ctx, time.Now()); err != nil {
		t.Fatalf("expire requests: %v", err)
	}

	remote.request.Status = "connected"
	remote.request.ConnectedAccountID = new("account_2")
	if err := service.RunCleanup(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	if len(remote.deleted) != 1 || remote.deleted[0] != "account_2" {
		t.Fatalf("released accounts = %v, want [account_2]", remote.deleted)
	}
}
