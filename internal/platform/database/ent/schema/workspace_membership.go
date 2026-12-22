package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

type WorkspaceMembership struct {
	ent.Schema
}

func (WorkspaceMembership) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).
			Default(uuid.New).
			Immutable(),

		field.UUID("user_id", uuid.UUID{}).
			Immutable(),

		field.UUID("workspace_id", uuid.UUID{}).
			Immutable(),

		field.Enum("role").
			Values("owner", "admin", "member", "viewer").
			Default("member"),

		field.Time("created_at").
			Default(time.Now).
			Immutable(),

		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now),
	}
}

func (WorkspaceMembership) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("memberships").
			Field("user_id").
			Unique().
			Required().
			Immutable(),

		edge.From("workspace", Workspace.Type).
			Ref("memberships").
			Field("workspace_id").
			Unique().
			Required().
			Immutable(),
	}
}

func (WorkspaceMembership) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "user_id").
			Unique(),

		index.Fields("user_id"),
	}
}
