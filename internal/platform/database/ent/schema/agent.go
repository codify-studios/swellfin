package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	entschema "entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

type Agent struct {
	ent.Schema
}

func (Agent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("target_id", uuid.UUID{}).
			Immutable(),

		field.UUID("session_id", uuid.UUID{}).
			Optional().
			Nillable(),

		field.Int("protocol_version").
			Min(1).
			Max(65535).
			Optional().
			Nillable(),

		field.String("agent_version").
			MaxLen(64).
			Default(""),

		field.Time("session_started_at").
			Optional().
			Nillable(),

		field.Time("last_seen_at").
			Optional().
			Nillable(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),

		field.Time("revoked_at").
			Optional().
			Nillable(),
	}
}

func (Agent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("target", DeploymentTarget.Type).
			Ref("agents").
			Field("target_id").
			Unique().
			Required().
			Immutable(),

		edge.To("credentials", AgentCredential.Type).
			Annotations(
				entsql.OnDelete(entsql.Restrict),
			),
	}
}

func (Agent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("target_id", "created_at"),

		index.Fields("target_id").
			Unique().
			Annotations(
				entsql.IndexWhere(
					"revoked_at IS NULL",
				),
			),

		index.Fields("last_seen_at"),
	}
}

func (Agent) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		&entsql.Annotation{
			Checks: map[string]string{
				"agent_protocol_version_range": `
					protocol_version IS NULL OR
					protocol_version BETWEEN 1 AND 65535
				`,

				"agent_session_consistency": `
					(
						session_id IS NULL AND
						protocol_version IS NULL AND
						session_started_at IS NULL
					) OR (
						session_id IS NOT NULL AND
						protocol_version IS NOT NULL AND
						session_started_at IS NOT NULL AND
						last_seen_at IS NOT NULL
					)
				`,

				"agent_revoked_session": `
					revoked_at IS NULL OR
					session_id IS NULL
				`,
			},
		},
	}
}
