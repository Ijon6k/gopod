package projects

import (
	"context"

	"github.com/ijon6k/gopod/internal/services"
)

// Repository defines data access contract for projects.
type Repository interface {
	List(ctx context.Context) ([]Project, error)
	Get(ctx context.Context, id string) (*Project, error)
	Create(ctx context.Context, p Project) error
	Update(ctx context.Context, p Project) error
	Delete(ctx context.Context, id string) error
	GetEnv(ctx context.Context, id string) ([]services.EnvVar, string, error)
	UpdateEnv(ctx context.Context, id string, vars []services.EnvVar, envRaw string) error
}
