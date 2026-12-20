package services

import (
	"os"
	"testing"
)

// Every published provider keeps its executor tests in its own
// provider_<service>_test.go, so parallel provider tickets never conflict on a
// shared append-only test file. example and mail are covered elsewhere
// (services/runtime_policy_test.go, services/mail/, tests/feature).
func TestEveryProviderHasItsOwnTestFile(t *testing.T) {
	shared := map[string]bool{"example": true, "mail": true}

	for _, provider := range DefaultCatalog().Providers() {
		if shared[provider.Service] {
			continue
		}

		file := "provider_" + provider.Service + "_test.go"
		if _, err := os.Stat(file); err != nil {
			t.Errorf("provider %s has no %s", provider.Service, file)
		}
	}
}
