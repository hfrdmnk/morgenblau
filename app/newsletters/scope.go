package newsletters

import (
	"context"
	"strings"

	"go.laravel.com/db"
)

func owned(table string, userID int64) *db.Query {
	return db.Table(table).WhereEq(ownerColumn(table), userID)
}

func sameOwner(table, outer string) *db.Query {
	return db.Table(table).WhereColumn(ownerColumn(table), "=", outer+".user_id")
}

func joinSameOwner(q *db.Query, table, outer string, on func(*db.Query) *db.Query) *db.Query {
	return q.JoinOn(table, func(j *db.Query) *db.Query {
		return on(j.WhereColumn(ownerColumn(table), "=", outer+".user_id"))
	})
}

func leftJoinSameOwner(q *db.Query, table, outer string, on func(*db.Query) *db.Query) *db.Query {
	return q.LeftJoinOn(table, func(j *db.Query) *db.Query {
		return on(j.WhereColumn(ownerColumn(table), "=", outer+".user_id"))
	})
}

func insertOwned(ctx context.Context, table string, userID int64, rows ...db.Values) (int64, error) {
	for _, row := range rows {
		row["user_id"] = userID
	}
	return db.Table(table).InsertOrIgnore(ctx, rows...)
}

func ownerColumn(table string) string {
	if _, alias, ok := strings.Cut(table, " as "); ok {
		return alias + ".user_id"
	}
	return table + ".user_id"
}
