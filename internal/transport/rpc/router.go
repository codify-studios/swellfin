package rpc

import (
	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
)

type workspaceEventPublisher interface {
	PublishWorkspaceEvent(
		workspaceID uuid.UUID,
		eventType realtime.WorkspaceEventType,
	) error
}

type Router struct {
	authService        *auth.Service
	sessions           *scs.SessionManager
	workspaceService   *workspaces.Service
	projectService     *projects.Service
	environmentService *environments.Service
	targetService      *targets.Service
	publisher          workspaceEventPublisher
}

func NewRouter(
	authService *auth.Service,
	sessions *scs.SessionManager,
	workspaceService *workspaces.Service,
	projectService *projects.Service,
	environmentService *environments.Service,
	targetService *targets.Service,
) *Router {
	return &Router{
		authService:        authService,
		sessions:           sessions,
		workspaceService:   workspaceService,
		projectService:     projectService,
		environmentService: environmentService,
		targetService:      targetService,
	}
}
