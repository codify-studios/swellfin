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

type AgentCredential struct {
	ent.Schema
}

func (AgentCredential) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("agent_id", uuid.UUID{}).
			Immutable(),

		field.Bytes("certificate_der").
			Sensitive().
			Immutable(),

		field.Bytes("fingerprint").
			Immutable(),

		field.Bytes("public_key_fingerprint").
			Immutable(),

		field.Bytes("issuer_fingerprint").
			Immutable(),

		field.Enum("state").
			Values(
				"pending",
				"active",
				"revoked",
			).
			Default("pending"),

		field.Time("not_before").
			Immutable(),

		field.Time("expires_at").
			Immutable(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("activated_at").
			Optional().
			Nillable(),

		field.Time("revoked_at").
			Optional().
			Nillable(),
	}
}

func (AgentCredential) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("agent", Agent.Type).
			Ref("credentials").
			Field("agent_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (AgentCredential) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("fingerprint").
			Unique(),

		index.Fields("public_key_fingerprint").
			Unique(),

		index.Fields("agent_id", "created_at"),

		index.Fields("agent_id", "state").
			Unique().
			Annotations(
				entsql.IndexWhere(
					"state IN ('pending', 'active')",
				),
			),

		index.Fields("expires_at"),
	}
}

func (AgentCredential) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		&entsql.Annotation{
			Checks: map[string]string{
				"agent_credential_certificate_size": `
					octet_length(certificate_der)
					BETWEEN 1 AND 16384
				`,

				"agent_credential_fingerprint_size": `
					octet_length(fingerprint) = 32 AND
					octet_length(public_key_fingerprint) = 32 AND
					octet_length(issuer_fingerprint) = 32
				`,

				"agent_credential_validity": `
					not_before <= created_at AND
					expires_at > created_at AND
					expires_at <= not_before + INTERVAL '24 hours'
				`,

				"agent_credential_state_consistency": `
					(
						state = 'pending' AND
						activated_at IS NULL AND
						revoked_at IS NULL
					) OR (
						state = 'active' AND
						activated_at IS NOT NULL AND
						revoked_at IS NULL
					) OR (
						state = 'revoked' AND
						revoked_at IS NOT NULL
					)
				`,

				"agent_credential_activation_time": `
					activated_at IS NULL OR (
						activated_at >= created_at AND
						activated_at < expires_at
					)
				`,

				"agent_credential_revocation_time": `
					revoked_at IS NULL OR (
						revoked_at >= created_at AND (
							activated_at IS NULL OR
							revoked_at >= activated_at
						)
					)
				`,
			},
		},
	}
}
