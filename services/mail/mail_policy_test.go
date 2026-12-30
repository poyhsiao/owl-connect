package mail

import (
	"context"
	"errors"
	"testing"
	"time"

	"app/services/contract"
)

// BDD provider-egress.feature scenario 5
func TestMailDialAppliesHostNetworkPolicy(t *testing.T) {
	t.Parallel()

	protocol := &imapSMTPProtocol{Timeout: time.Second, enforceHostNetworkPolicy: true}
	for _, host := range []string{"10.0.0.5", "127.0.0.1", "::1", "fd00:ec2::254", "metadata.google.internal", "router.internal"} {
		err := protocol.ValidateIMAP(context.Background(), Credential{
			Email: "agent@example.com", AuthorizationCode: "secret", IMAPHost: host,
		})
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != contract.ErrCredentialInvalid.Code {
			t.Fatalf("ValidateIMAP(%q) error = %v, want blocked host", host, err)
		}
	}
}
