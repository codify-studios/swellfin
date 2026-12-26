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

type AgentEnrollmentToken struct {
	ent.Schema
}

func (AgentEnrollmentToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("target_id", uuid.UUID{}).
			Immutable(),

		field.UUID("created_by", uuid.UUID{}).
			Immutable(),

		field.Bytes("token_hash").
			Sensitive().
			Immutable(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("expires_at").
			Immutable(),

		field.Time("consumed_at").
			Optional().
			Nillable(),

		field.Time("revoked_at").
			Optional().
			Nillable(),
	}
}

func (AgentEnrollmentToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("target", DeploymentTarget.Type).
			Ref("agent_enrollment_tokens").
			Field("target_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (AgentEnrollmentToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token_hash").
			Unique(),

		index.Fields("target_id", "created_at"),

		index.Fields("target_id").
			Unique().
			Annotations(
				entsql.IndexWhere(
					"consumed_at IS NULL AND revoked_at IS NULL",
				),
			),

		index.Fields("expires_at"),
	}
}

func (AgentEnrollmentToken) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		&entsql.Annotation{
			Checks: map[string]string{
				"agent_enrollment_token_hash_length": `
					octet_length(token_hash) = 32
				`,

				"agent_enrollment_token_expiration": `
					expires_at > created_at AND
					expires_at <= created_at + INTERVAL '15 minutes'
				`,

				"agent_enrollment_token_terminal_state": `
					consumed_at IS NULL OR
					revoked_at IS NULL
				`,

				"agent_enrollment_token_consumed_at": `
					consumed_at IS NULL OR (
						consumed_at >= created_at AND
						consumed_at < expires_at
					)
				`,

				"agent_enrollment_token_revoked_at": `
					revoked_at IS NULL OR
					revoked_at >= created_at
				`,
			},
		},
	}
}
