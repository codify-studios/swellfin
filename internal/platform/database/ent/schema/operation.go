package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

type Operation struct {
	ent.Schema
}

func (Operation) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("workspace_id", uuid.UUID{}).
			Immutable(),

		field.UUID("requested_by", uuid.UUID{}).
			Optional().
			Nillable().
			Immutable(),

		field.String("kind").
			NotEmpty().
			MaxLen(80).
			Immutable(),

		field.String("idempotency_key").
			NotEmpty().
			MaxLen(128).
			Immutable().
			Sensitive(),

		field.Enum("status").
			Values(
				"queued",
				"running",
				"retrying",
				"cancel_requested",
				"succeeded",
				"failed",
				"canceled",
			).
			Default("queued"),

		field.Int64("river_job_id").
			Positive().
			Unique(),

		field.Int("attempt_count").
			NonNegative().
			Default(0),

		field.Int("max_attempts").
			Positive().
			Immutable(),

		field.Int("timeout_seconds").
			Positive().
			Immutable(),

		field.UUID("run_token", uuid.UUID{}).
			Optional().
			Nillable(),

		field.String("error_code").
			MaxLen(80).
			Default(""),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),

		field.Time("started_at").
			Optional().
			Nillable(),

		field.Time("finished_at").
			Optional().
			Nillable(),

		field.Time("cancel_requested_at").
			Optional().
			Nillable(),
	}
}

func (Operation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("workspace", Workspace.Type).
			Ref("operations").
			Field("workspace_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (Operation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields(
			"workspace_id",
			"kind",
			"idempotency_key",
		).
			Unique(),

		index.Fields(
			"workspace_id",
			"created_at",
		),

		index.Fields(
			"status",
			"updated_at",
		),
	}
}

func (Operation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Checks(map[string]string{
			"operation_job_id_positive": `
				river_job_id > 0
			`,

			"operation_attempt_bounds": `
				max_attempts BETWEEN 1 AND 10
				AND attempt_count BETWEEN 0 AND max_attempts
			`,

			"operation_timeout_bounds": `
				timeout_seconds BETWEEN 1 AND 86400
			`,

			"operation_status_valid": `
				status IN (
					'queued',
					'running',
					'retrying',
					'cancel_requested',
					'succeeded',
					'failed',
					'canceled'
				)
			`,

			"operation_finished_at_consistency": `
				(
					status IN ('succeeded', 'failed', 'canceled')
					AND finished_at IS NOT NULL
				)
				OR
				(
					status NOT IN ('succeeded', 'failed', 'canceled')
					AND finished_at IS NULL
				)
			`,
		}),
	}
}
