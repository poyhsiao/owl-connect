package feature_test

import (
	"flag"
	"os"
	"testing"
)

// TestMain keeps the package serial: provider e2e tests temporarily override
// shared HTTP client and catalog executor state, which t.Parallel would race.
func TestMain(m *testing.M) {
	if err := flag.Set("test.parallel", "1"); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}
