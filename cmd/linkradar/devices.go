package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/devin740/LinkRadar/internal/clientapi"
	"github.com/devin740/LinkRadar/internal/config"
)

// Device administration requires server console access. Only a digest is persisted.
func devices(ctx context.Context, cfg *config.Config, args []string) error {
	pool, e := connect(ctx, cfg)
	if e != nil {
		return e
	}
	defer pool.Close()
	switch {
	case len(args) == 1 && (args[0] == "pair" || args[0] == "pair-admin"):
		code, e := clientapi.Issue(ctx, pool, args[0] == "pair-admin")
		if e != nil {
			return e
		}
		var instance string
		if e = pool.QueryRow(ctx, "SELECT id::text FROM client_instance").Scan(&instance); e != nil {
			return e
		}
		fmt.Println(instance, code)
		return nil
	case len(args) == 1 && args[0] == "list":
		rows, e := pool.Query(ctx, "SELECT id::text,created_at::text,permissions::text FROM client_devices WHERE NOT is_local AND revoked_at IS NULL")
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id, at, perm string
			if e = rows.Scan(&id, &at, &perm); e != nil {
				return e
			}
			fmt.Println(id, at, perm)
		}
		return rows.Err()
	case len(args) == 2 && args[0] == "revoke":
		tag, e := pool.Exec(ctx, "UPDATE client_devices SET revoked_at=now() WHERE id=$1 AND NOT is_local AND revoked_at IS NULL", args[1])
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return errors.New("device not found")
		}
		return nil
	}
	return errors.New("usage: linkradar devices pair|pair-admin|list|revoke <id>")
}
