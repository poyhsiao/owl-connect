package devtools

import (
	"context"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestBatchProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for name, proxy := range map[string]contract.ProxyExecutor{
		"blaze_meter_functional":             NewBlazeMeterFunctionalProxy(),
		"blaze_meter_performance":            NewBlazeMeterPerformanceProxy(),
		"blaze_meter_service_virtualization": NewBlazeMeterServiceVirtualizationProxy(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Path: "/v1", Credentials: ""})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}
