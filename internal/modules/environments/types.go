package environments

import "time"

type Summary struct {
	ID                 string     `json:"id"`
	WorkspaceID        string     `json:"workspaceId"`
	ProjectID          string     `json:"projectId"`
	DeploymentTargetID *string    `json:"deploymentTargetId"`
	Name               string     `json:"name"`
	Slug               string     `json:"slug"`
	Description        string     `json:"description"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	ArchivedAt         *time.Time `json:"archivedAt"`
}

type CreateInput struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

type UpdateInput struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

type DeleteInput struct {
	ConfirmationSlug string `json:"confirmationSlug"`
}

type UpdateResult struct {
	Environment Summary
	Changed     bool
}

type LifecycleResult struct {
	Environment Summary
	Changed     bool
}

type BindingResult struct {
	Environment Summary
	Changed     bool
}

type DeleteResult struct {
	WorkspaceID   string `json:"workspaceId"`
	ProjectID     string `json:"projectId"`
	EnvironmentID string `json:"environmentId"`
}

type ListResponse struct {
	Environments []Summary `json:"environments"`
}
