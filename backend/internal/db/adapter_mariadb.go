package db

import (
	"context"

	"github.com/vukilis/bedocu/internal/db/gen"
	"github.com/vukilis/bedocu/internal/db/gen/mariadb"
)

// Hand-written gen.Querier methods for MariaDB: queries that SQLite answers
// with INSERT/UPDATE … RETURNING, which MariaDB lacks for UPDATE and which
// sqlc can't parse for INSERT. Each runs its statements on the querier's own
// DBTX (the write connection or the caller's transaction), so the read-back
// sees the write. adaptgen skips every method declared here.

func (a mariadbQuerier) CreateUser(ctx context.Context, arg gen.CreateUserParams) (gen.User, error) {
	id, err := a.q.CreateUserExec(ctx, mariadb.CreateUserExecParams(arg))
	if err != nil {
		return gen.User{}, err
	}
	r, err := a.q.GetUserByID(ctx, id)
	return gen.User(r), err
}

func (a mariadbQuerier) CreateRole(ctx context.Context, arg gen.CreateRoleParams) (gen.Role, error) {
	id, err := a.q.CreateRoleExec(ctx, mariadb.CreateRoleExecParams(arg))
	if err != nil {
		return gen.Role{}, err
	}
	r, err := a.q.GetRole(ctx, id)
	return gen.Role(r), err
}

func (a mariadbQuerier) CreateProject(ctx context.Context, arg gen.CreateProjectParams) (gen.Project, error) {
	id, err := a.q.CreateProjectExec(ctx, mariadb.CreateProjectExecParams(arg))
	if err != nil {
		return gen.Project{}, err
	}
	r, err := a.q.GetProject(ctx, id)
	return gen.Project(r), err
}

func (a mariadbQuerier) CreateCollection(ctx context.Context, arg gen.CreateCollectionParams) (gen.Collection, error) {
	id, err := a.q.CreateCollectionExec(ctx, mariadb.CreateCollectionExecParams(arg))
	if err != nil {
		return gen.Collection{}, err
	}
	r, err := a.q.GetCollection(ctx, id)
	return gen.Collection(r), err
}

func (a mariadbQuerier) CreateAttachment(ctx context.Context, arg gen.CreateAttachmentParams) (gen.Attachment, error) {
	id, err := a.q.CreateAttachmentExec(ctx, mariadb.CreateAttachmentExecParams(arg))
	if err != nil {
		return gen.Attachment{}, err
	}
	r, err := a.q.GetAttachment(ctx, id)
	return gen.Attachment(r), err
}

func (a mariadbQuerier) CreateDocumentShare(ctx context.Context, arg gen.CreateDocumentShareParams) (gen.DocumentShare, error) {
	id, err := a.q.CreateDocumentShareExec(ctx, mariadb.CreateDocumentShareExecParams(arg))
	if err != nil {
		return gen.DocumentShare{}, err
	}
	r, err := a.q.GetDocumentShare(ctx, id)
	return gen.DocumentShare(r), err
}

func (a mariadbQuerier) CreateCustomEmoji(ctx context.Context, arg gen.CreateCustomEmojiParams) (gen.CustomEmoji, error) {
	id, err := a.q.CreateCustomEmojiExec(ctx, mariadb.CreateCustomEmojiExecParams(arg))
	if err != nil {
		return gen.CustomEmoji{}, err
	}
	r, err := a.q.GetCustomEmoji(ctx, id)
	return gen.CustomEmoji(r), err
}

// ExpireDueShares lists the due links, then revokes them with the same now.
// Writes are serialized (one write connection), so no link can become due or
// be revoked between the two statements; the rows match SQLite's RETURNING
// (ordered by id).
func (a mariadbQuerier) ExpireDueShares(ctx context.Context, now int64) ([]gen.ExpireDueSharesRow, error) {
	r, err := a.q.ListDueShares(ctx, now)
	if err != nil {
		return nil, err
	}
	if len(r) == 0 {
		return []gen.ExpireDueSharesRow{}, nil
	}
	if _, err := a.q.ExpireDueSharesExec(ctx, now); err != nil {
		return nil, err
	}
	out := make([]gen.ExpireDueSharesRow, len(r))
	for i := range r {
		out[i] = gen.ExpireDueSharesRow(r[i])
	}
	return out, nil
}

func (a mariadbQuerier) CreateAuthProvider(ctx context.Context, arg gen.CreateAuthProviderParams) (gen.AuthProvider, error) {
	id, err := a.q.CreateAuthProviderExec(ctx, mariadb.CreateAuthProviderExecParams(arg))
	if err != nil {
		return gen.AuthProvider{}, err
	}
	r, err := a.q.GetAuthProvider(ctx, id)
	return gen.AuthProvider(r), err
}
