package schema

import (
	"regexp"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

type Secret struct {
	ent.Schema
}

func (Secret) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("workspace_id", uuid.UUID{}).
			Immutable(),

		field.UUID("project_id", uuid.UUID{}).
			Optional().
			Nillable().
			Immutable(),

		field.UUID("environment_id", uuid.UUID{}).
			Optional().
			Nillable().
			Immutable(),

		field.String("name").
			NotEmpty().
			MaxLen(128).
			Match(
				regexp.MustCompile(
					`^[A-Z_][A-Z0-9_]{0,127}$`,
				),
			).
			Immutable(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),

		field.Time("disabled_at").
			Optional().
			Nillable(),
	}
}

func (Secret) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("workspace", Workspace.Type).
			Ref("secrets").
			Field("workspace_id").
			Unique().
			Required().
			Immutable(),

		edge.From("project", Project.Type).
			Ref("secrets").
			Field("project_id").
			Unique().
			Immutable(),

		edge.From("environment", Environment.Type).
			Ref("secrets").
			Field("environment_id").
			Unique().
			Immutable(),

		edge.To("versions", SecretVersion.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),
	}
}

func (Secret) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "name").
			Unique().
			Annotations(
				entsql.IndexWhere(
					"project_id IS NULL AND environment_id IS NULL",
				),
			),

		index.Fields("project_id", "name").
			Unique().
			Annotations(
				entsql.IndexWhere(
					"project_id IS NOT NULL",
				),
			),

		index.Fields("environment_id", "name").
			Unique().
			Annotations(
				entsql.IndexWhere(
					"environment_id IS NOT NULL",
				),
			),

		index.Fields("workspace_id", "project_id"),
		index.Fields("workspace_id", "environment_id"),
	}
}

func (Secret) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		&entsql.Annotation{
			Checks: map[string]string{
				"secret_name_format":     "name ~ '^[A-Z_][A-Z0-9_]{0,127}$'",
				"secret_scope_exclusive": "project_id IS NULL OR environment_id IS NULL",
			},
		},
	}
}
