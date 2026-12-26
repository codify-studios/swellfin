package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type Workspace struct {
	ent.Schema
}

func (Workspace) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.String("name").
			NotEmpty().
			MaxLen(120),

		field.String("slug").
			NotEmpty().
			MaxLen(63).
			Unique(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
	}
}

func (Workspace) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("memberships", WorkspaceMembership.Type),

		edge.To("projects", Project.Type),

		edge.To("deployment_targets", DeploymentTarget.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),

		edge.To("secrets", Secret.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),
		edge.To("operations", Operation.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),
	}
}
