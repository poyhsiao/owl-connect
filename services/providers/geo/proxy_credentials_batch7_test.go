package geo

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBatchProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	_, err := NewBigDataCloudProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/v1", Credentials: ""})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
