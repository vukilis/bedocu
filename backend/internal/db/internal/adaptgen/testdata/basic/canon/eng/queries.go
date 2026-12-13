package eng

import (
	"context"
	dbsql "database/sql"
)

func (q *Queries) CountUsers(ctx context.Context) (int64, error)      { return 0, nil }
func (q *Queries) DeleteUser(ctx context.Context, userID int64) error { return nil }
func (q *Queries) FindUser(ctx context.Context, arg *FindUserParams) (*User, error) {
	return nil, nil
}
func (q *Queries) GetNote(ctx context.Context, id int64) (dbsql.NullString, error) {
	return dbsql.NullString{}, nil
}
func (q *Queries) GetOrder(ctx context.Context, id int64) (GetOrderRow, error) {
	return GetOrderRow{}, nil
}
func (q *Queries) GetStats(ctx context.Context) (GetStatsRow, error)   { return GetStatsRow{}, nil }
func (q *Queries) GetUser(ctx context.Context, id int64) (User, error) { return User{}, nil }

// HandMade differs, but the adapter writes it by hand.
func (q *Queries) HandMade(ctx context.Context) (string, error) { return "", nil }
func (q *Queries) ListAccess(ctx context.Context) ([]ListAccessRow, error) {
	return []ListAccessRow{}, nil
}
func (q *Queries) ListNames(ctx context.Context, ids []int64) ([]string, error) { return nil, nil }
func (q *Queries) ListUsers(ctx context.Context) ([]User, error)                { return []User{}, nil }
func (q *Queries) SetFlag(ctx context.Context, flag int64) error                { return nil }
func (q *Queries) SetRole(ctx context.Context, role Role) error                 { return nil }
func (q *Queries) UpdateUsers(ctx context.Context, users []User) error          { return nil }
