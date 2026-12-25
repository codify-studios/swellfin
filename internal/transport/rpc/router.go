package rpc

import (
	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/secrets"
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

type secretEventPublisher interface {
	PublishSecretChanged(
		workspaceID uuid.UUID,
	) error
}

type Router struct {
	authService        *auth.Service
	sessions           *scs.SessionManager
	workspaceService   *workspaces.Service
	projectService     *projects.Service
	environmentService *environments.Service
	targetService      *targets.Service
	secretService      *secrets.Service
	publisher          workspaceEventPublisher
	secretPublisher    secretEventPublisher
}

type RouterOption func(*Router)

func WithSecretService(
	service *secrets.Service,
) RouterOption {
	return func(router *Router) {
		router.secretService = service
	}
}

func NewRouter(
	authService *auth.Service,
	sessions *scs.SessionManager,
	workspaceService *workspaces.Service,
	projectService *projects.Service,
	environmentService *environments.Service,
	targetService *targets.Service,
	options ...RouterOption,
) *Router {
	router := &Router{
		authService:        authService,
		sessions:           sessions,
		workspaceService:   workspaceService,
		projectService:     projectService,
		environmentService: environmentService,
		targetService:      targetService,
	}

	for _, option := range options {
		option(router)
	}

	return router
}
