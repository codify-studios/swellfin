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

type Environment struct {
	ent.Schema
}

func (Environment) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("project_id", uuid.UUID{}).
			Immutable(),

		field.UUID("deployment_target_id", uuid.UUID{}).
			Optional().
			Nillable(),

		field.String("name").
			NotEmpty().
			MaxLen(120),

		field.String("slug").
			NotEmpty().
			MaxLen(63),

		field.String("description").
			MaxLen(1000).
			Default(""),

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

func (Environment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("project", Project.Type).
			Ref("environments").
			Field("project_id").
			Unique().
			Required().
			Immutable(),

		edge.From("deployment_target", DeploymentTarget.Type).
			Ref("environments").
			Field("deployment_target_id").
			Unique(),

		edge.To("secrets", Secret.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),
	}
}

func (Environment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("project_id", "slug").
			Unique(),

		index.Fields("deployment_target_id"),
	}
}
