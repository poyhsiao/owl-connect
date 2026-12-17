package factories

import (
	"fmt"
	"sync/atomic"

	"app/models"

	"go.laravel.com/factory"
)

var workspaceCounter atomic.Int64

var Workspace = factory.New(func(_ *factory.Faker) models.Workspace {
	n := workspaceCounter.Add(1)
	return models.Workspace{
		Name:     fmt.Sprintf("Workspace %d", n),
		Slug:     fmt.Sprintf("workspace-%d", n),
		Timezone: "UTC",
	}
})

// WithSlug sets the exact slug (for deterministic tests).
func WithSlug(slug string) func(_ *factory.Faker, w *models.Workspace) {
	return func(_ *factory.Faker, w *models.Workspace) { w.Slug = slug }
}
