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

type SecretVersion struct {
	ent.Schema
}

func (SecretVersion) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("secret_id", uuid.UUID{}).
			Immutable(),

		field.Int64("version").
			Positive().
			Immutable(),

		field.Int("format_version").
			Positive().
			Immutable(),

		field.String("algorithm").
			NotEmpty().
			MaxLen(64).
			Immutable(),

		field.Bytes("ciphertext").
			Sensitive().
			Immutable(),

		field.String("key_provider").
			NotEmpty().
			MaxLen(64),

		field.String("key_id").
			NotEmpty().
			MaxLen(512),

		field.Int64("key_version").
			Positive(),

		field.Bytes("wrapped_key").
			Sensitive(),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("rewrapped_at").
			Optional().
			Nillable(),
	}
}

func (SecretVersion) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("secret", Secret.Type).
			Ref("versions").
			Field("secret_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (SecretVersion) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("secret_id", "version").
			Unique(),

		index.Fields(
			"key_provider",
			"key_id",
			"key_version",
		),
	}
}

func (SecretVersion) Annotations() []entschema.Annotation {
	return []entschema.Annotation{
		&entsql.Annotation{
			Checks: map[string]string{
				"secret_version_positive": "version > 0",

				"secret_format_version_positive": "format_version > 0",

				"secret_key_version_range": "key_version BETWEEN 1 AND 4294967295",

				"secret_ciphertext_size": "octet_length(ciphertext) BETWEEN 28 AND 65564",

				"secret_wrapped_key_size": "octet_length(wrapped_key) BETWEEN 1 AND 16384",
			},
		},
	}
}
