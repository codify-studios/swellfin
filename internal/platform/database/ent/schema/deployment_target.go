package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

type DeploymentTarget struct {
	ent.Schema
}

func (DeploymentTarget) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("workspace_id", uuid.UUID{}).
			Immutable(),

		field.String("name").
			NotEmpty().
			MaxLen(120),

		field.String("slug").
			NotEmpty().
			MaxLen(63),

		field.String("description").
			MaxLen(1000).
			Default(""),

		field.Enum("provider").
			Values(
				"docker",
				"podman",
			).
			Immutable(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),

		field.Time("archived_at").
			Optional().
			Nillable(),
	}
}

func (DeploymentTarget) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("workspace", Workspace.Type).
			Ref("deployment_targets").
			Field("workspace_id").
			Unique().
			Required().
			Immutable(),

		edge.To("environments", Environment.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),

		edge.To("agents", Agent.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),

		edge.To("agent_enrollment_tokens", AgentEnrollmentToken.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),
	}
}

func (DeploymentTarget) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "slug").
			Unique(),
	}
}
