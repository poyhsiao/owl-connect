package runtime

import (
	"context"
	"errors"
	"testing"

	"app/models"
	"app/services/contract"
)

type postRefreshResolver struct {
	connection  *models.Connection
	credentials string
	err         error
	calls       int
}

func (r *postRefreshResolver) ResolveCredential(_ context.Context, _ *models.Connection, _ *contract.Provider) (*models.Connection, string, error) {
	r.calls++
	return r.connection, r.credentials, r.err
}

// BDD local-oauth.feature scenario 39: Runtime and Trigger callers propagate
// the post-refresh Connection identity and credential.
func TestResolveExecutionCredentialPropagatesPostRefreshIdentity(t *testing.T) {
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
	resolver := &postRefreshResolver{
		connection:  refreshed,
		credentials: `{"accessToken":"fresh-access","clientId":"client-id"}`,
	}

	conn, credentials, err := ResolveExecutionCredential(context.Background(), resolver, stale, &contract.Provider{Service: "airtable"})
	if err != nil {
		t.Fatalf("ResolveExecutionCredential: %v", err)
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
	if conn != refreshed {
		t.Fatalf("Connection = %+v, want the refreshed Connection", conn)
	}
	if credentials != resolver.credentials {
		t.Fatalf("credentials = %q, want the enriched refreshed credential", credentials)
	}
	if deref := conn.ProviderAccountID; deref == nil || *deref != "account-new" || conn.Revision != 2 {
		t.Fatalf("post-refresh identity = account %v revision %d, want account-new revision 2", deref, conn.Revision)
	}
}

func TestResolveExecutionCredentialWithoutResolverUsesActiveConnection(t *testing.T) {
	active := &models.Connection{ID: 7, Name: "default", Status: models.ConnectionActive}
	active.SetCredentials(`{"apiKey":"key"}`)

	conn, credentials, err := ResolveExecutionCredential(context.Background(), nil, active, &contract.Provider{Service: "airtable"})
	if err != nil {
		t.Fatalf("ResolveExecutionCredential: %v", err)
	}
	if conn != active || credentials != `{"apiKey":"key"}` {
		t.Fatalf("resolved = (%+v, %q), want the active Connection and its stored credential", conn, credentials)
	}
}

func TestResolveExecutionCredentialWithoutResolverRejectsReauthRequired(t *testing.T) {
	reauth := &models.Connection{ID: 7, Name: "default", Status: models.ConnectionReauthRequired, AuthType: models.AuthOAuth2, Provider: "airtable"}

	_, _, err := ResolveExecutionCredential(context.Background(), nil, reauth, &contract.Provider{Service: "airtable"})
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != contract.ErrOAuthReauthRequired.Code {
		t.Fatalf("error = %v, want %s", err, contract.ErrOAuthReauthRequired.Code)
	}
}

func TestResolveExecutionCredentialPropagatesResolverError(t *testing.T) {
	want := contract.Errorf(contract.ErrOAuthReauthRequired, "reconnect")
	resolver := &postRefreshResolver{err: want}

	_, _, err := ResolveExecutionCredential(context.Background(), resolver, &models.Connection{Status: models.ConnectionActive}, &contract.Provider{Service: "airtable"})
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}
