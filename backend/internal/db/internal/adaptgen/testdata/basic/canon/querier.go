package canon

import (
	"context"
	"database/sql"
)

type Querier interface {
	CountUsers(ctx context.Context) (int64, error)
	DeleteUser(ctx context.Context, id int64) error
	FindUser(ctx context.Context, arg *FindUserParams) (*User, error)
	GetNote(ctx context.Context, id int64) (sql.NullString, error)
	GetOrder(ctx context.Context, id int64) (GetOrderRow, error)
	GetStats(ctx context.Context) (GetStatsRow, error)
	GetUser(ctx context.Context, id int64) (User, error)
	HandMade(ctx context.Context) (int64, error)
	ListAccess(ctx context.Context) ([]ListAccessRow, error)
	ListNames(ctx context.Context, ids []int64) ([]string, error)
	ListUsers(ctx context.Context) ([]User, error)
	Missing(ctx context.Context) error
	SetFlag(ctx context.Context, flag bool) error
	SetRole(ctx context.Context, role Role) error
	UpdateUsers(ctx context.Context, users []User) error
}

var _ Querier = (*Queries)(nil)
