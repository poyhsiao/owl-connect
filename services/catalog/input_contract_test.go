package catalog

import "testing"

func TestCatalogActionInputSchemasResolve(t *testing.T) {
	for _, action := range DefaultCatalog().Actions() {
		if _, err := CompileActionInputSchema(action.InputSchema); err != nil {
			t.Errorf("action %s inputSchema cannot be resolved: %v", action.ID, err)
		}
	}
}
