package triggers

import (
	"context"
	"testing"

	"app/models"
	"app/services/contract"
)

type fakeCredentialResolver struct {
	connection  *models.Connection
	credentials string
	err         error
	calls       int
}

func (f *fakeCredentialResolver) ResolveCredential(_ context.Context, _ *models.Connection, _ *contract.Provider) (*models.Connection, string, error) {
	f.calls++
	return f.connection, f.credentials, f.err
}

// BDD local-oauth.feature scenario 39: cleanup checks the subscription's
// provider account against the post-refresh Connection identity.
func TestCleanupConnectionIdentityUsesPostRefreshProviderAccount(t *testing.T) {
	stale := &models.Connection{
		ID: 7, Name: "default", Status: models.ConnectionActive, AuthType: models.AuthOAuth2,
		ProviderAccountID: new("account-old"),
	}
	stale.SetCredentials(`{"accessToken":"old-access"}`)
	refreshed := &models.Connection{
		ID: 7, Name: "default", Status: models.ConnectionActive, AuthType: models.AuthOAuth2, Revision: 2,
		ProviderAccountID: new("account-new"),
	}
	refreshed.SetCredentials(`{"accessToken":"fresh-access"}`)
	trigger := &models.Trigger{ProviderAccountID: new("account-new")}
	resolver := &fakeCredentialResolver{
		connection:  refreshed,
		credentials: `{"accessToken":"fresh-access","clientId":"client-id"}`,
	}
	service := &Service{Credentials: resolver}

	conn, credentials, err := service.cleanupConnectionIdentity(context.Background(), trigger, stale, &contract.Provider{Service: "airtable"})
	if err != nil {
		t.Fatalf("cleanupConnectionIdentity: %v", err)
	}
	if conn != refreshed {
		t.Fatalf("resolved Connection = %+v, want the post-refresh Connection", conn)
	}
	if credentials != resolver.credentials {
		t.Fatalf("credentials = %q, want the enriched post-refresh credential", credentials)
	}
	if derefString(conn.ProviderAccountID) != "account-new" || conn.Revision != 2 {
		t.Fatalf("post-refresh identity = account %q revision %d, want account-new revision 2", derefString(conn.ProviderAccountID), conn.Revision)
	}
}

func TestCleanupConnectionIdentityRejectsPostRefreshAccountMismatch(t *testing.T) {
	stale := &models.Connection{ID: 7, Name: "default", Status: models.ConnectionActive, ProviderAccountID: new("account-old")}
	refreshed := &models.Connection{ID: 7, Name: "default", Status: models.ConnectionActive, Revision: 2, ProviderAccountID: new("account-other")}
	trigger := &models.Trigger{ProviderAccountID: new("account-old")}
	service := &Service{Credentials: &fakeCredentialResolver{connection: refreshed, credentials: refreshed.CredentialJSON()}}

	_, _, err := service.cleanupConnectionIdentity(context.Background(), trigger, stale, &contract.Provider{Service: "airtable"})
	if err == nil {
		t.Fatal("cleanupConnectionIdentity accepted a Connection whose post-refresh provider account differs from the subscription")
	}
}

func TestCleanupConnectionIdentityUsesStoredCredentialWithoutResolver(t *testing.T) {
	stored := &models.Connection{ID: 7, Name: "default", Status: models.ConnectionActive, ProviderAccountID: new("account-1")}
	stored.SetCredentials(`{"accessToken":"stored"}`)
	trigger := &models.Trigger{ProviderAccountID: new("account-1")}
	service := &Service{}

	conn, credentials, err := service.cleanupConnectionIdentity(context.Background(), trigger, stored, &contract.Provider{Service: "airtable"})
	if err != nil {
		t.Fatalf("cleanupConnectionIdentity: %v", err)
	}
	if conn != stored || credentials != `{"accessToken":"stored"}` {
		t.Fatalf("resolved = (%+v, %q), want the active stored Connection and credential", conn, credentials)
	}
}
