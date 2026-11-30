package data

import (
	"context"
	"database/sql"
)

func EnsureControlPlaneCommandReceiptSchema(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	sqlBytes, err := migrationSQLFS.ReadFile("sql/migrations/20261342_control_plane_command_receipt.sql")
	if err != nil {
		return err
	}
	for _, stmt := range splitDDLStatements(string(sqlBytes)) {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
