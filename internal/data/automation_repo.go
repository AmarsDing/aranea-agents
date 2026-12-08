package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"aranea-agents/internal/biz/automation"
	"aranea-agents/pkg/apierror"
)

type automationRepo struct {
	data *Data
}

var _ automation.DeviceRepo = (*automationRepo)(nil)

func NewAutomationRepoFromData(data *Data) automation.DeviceRepo {
	if data == nil || data.RWDB() == nil {
		return nil
	}
	return &automationRepo{data: data}
}

const automationDeviceColumns = `id, workspace_id, name, created_by, token_hash, scopes_json,
	token_version, status, created_at, expires_at, activated_at, revoked_at, revoked_by`

func (r *automationRepo) CreateDevice(ctx context.Context, device automation.Device, pairing automation.PairingCode) error {
	db, err := r.writeDB()
	if err != nil {
		return err
	}
	scopes, err := json.Marshal(device.Scopes)
	if err != nil {
		return entErrToBizErr(err, "AUTOMATION")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return entErrToBizErr(err, "AUTOMATION")
	}
	defer func() { _ = tx.Rollback() }()
	d := r.data.Dialect()
	q := d.RenumberPlaceholders(`INSERT INTO automation_device
		(id, workspace_id, name, created_by, scopes_json, token_version, status, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pairing', ?, ?)`)
	if _, err := tx.ExecContext(ctx, q, device.ID, device.WorkspaceID, device.Name, device.CreatedBy,
		string(scopes), device.TokenVersion, device.CreatedAt, device.ExpiresAt); err != nil {
		return entErrToBizErr(err, "AUTOMATION")
	}
	q = d.RenumberPlaceholders(`INSERT INTO automation_pairing_code
		(code_hash, device_id, workspace_id, created_by, expires_at) VALUES (?, ?, ?, ?, ?)`)
	if _, err := tx.ExecContext(ctx, q, pairing.CodeHash, pairing.DeviceID, pairing.WorkspaceID,
		pairing.CreatedBy, pairing.ExpiresAt); err != nil {
		return entErrToBizErr(err, "AUTOMATION")
	}
	if err := tx.Commit(); err != nil {
		return entErrToBizErr(err, "AUTOMATION")
	}
	return nil
}

func (r *automationRepo) GetDevice(ctx context.Context, id string) (automation.Device, error) {
	if _, err := r.writeDB(); err != nil {
		return automation.Device{}, err
	}
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+automationDeviceColumns+` FROM automation_device WHERE id=?`), id)
	if err != nil {
		return automation.Device{}, entErrToBizErr(err, "AUTOMATION")
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return automation.Device{}, entErrToBizErr(err, "AUTOMATION")
		}
		return automation.Device{}, automation.ErrNotFound
	}
	return scanAutomationDevice(rows)
}

func (r *automationRepo) ListDevices(ctx context.Context, workspaceID string, limit int) ([]automation.Device, error) {
	if _, err := r.writeDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+automationDeviceColumns+` FROM automation_device WHERE workspace_id=? ORDER BY created_at DESC LIMIT ?`), workspaceID, limit)
	if err != nil {
		return nil, entErrToBizErr(err, "AUTOMATION")
	}
	defer func() { _ = rows.Close() }()
	out := make([]automation.Device, 0)
	for rows.Next() {
		device, err := scanAutomationDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, device)
	}
	return out, entErrToBizErr(rows.Err(), "AUTOMATION")
}

func (r *automationRepo) ActivateDevice(ctx context.Context, deviceID string, tokenHash []byte, expiresAt time.Time) (bool, error) {
	db, err := r.writeDB()
	if err != nil {
		return false, err
	}
	res, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(`UPDATE automation_device
		SET token_hash=?, status='active', activated_at=clock_timestamp(), expires_at=?
		WHERE id=? AND status='pairing' AND expires_at>clock_timestamp()`), tokenHash, expiresAt, deviceID)
	if err != nil {
		return false, entErrToBizErr(err, "AUTOMATION")
	}
	n, err := res.RowsAffected()
	return n == 1, entErrToBizErr(err, "AUTOMATION")
}

func (r *automationRepo) GetActiveByTokenHash(ctx context.Context, tokenHash []byte) (automation.Device, error) {
	if _, err := r.writeDB(); err != nil {
		return automation.Device{}, err
	}
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`SELECT `+automationDeviceColumns+` FROM automation_device
		WHERE token_hash=? AND status='active' AND expires_at>clock_timestamp()`), tokenHash)
	if err != nil {
		return automation.Device{}, entErrToBizErr(err, "AUTOMATION")
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return automation.Device{}, entErrToBizErr(err, "AUTOMATION")
		}
		return automation.Device{}, automation.ErrNotFound
	}
	return scanAutomationDevice(rows)
}

func (r *automationRepo) RevokeDevice(ctx context.Context, workspaceID, deviceID string, actorID int64) (bool, error) {
	db, err := r.writeDB()
	if err != nil {
		return false, err
	}
	res, err := db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(`UPDATE automation_device
		SET status='revoked', revoked_at=clock_timestamp(), revoked_by=?, token_hash=NULL
		WHERE id=? AND workspace_id=? AND status<>'revoked'`), actorID, deviceID, workspaceID)
	if err != nil {
		return false, entErrToBizErr(err, "AUTOMATION")
	}
	n, err := res.RowsAffected()
	return n == 1, entErrToBizErr(err, "AUTOMATION")
}

func (r *automationRepo) ConsumePairingCode(ctx context.Context, codeHash []byte) (string, error) {
	db, err := r.writeDB()
	if err != nil {
		return "", err
	}
	var deviceID string
	err = db.QueryRowContext(ctx, r.data.Dialect().RenumberPlaceholders(`UPDATE automation_pairing_code
		SET consumed_at=clock_timestamp()
		WHERE code_hash=? AND consumed_at IS NULL AND expires_at>clock_timestamp()
		RETURNING device_id`), codeHash).Scan(&deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", automation.ErrInvalidCode
	}
	return deviceID, entErrToBizErr(err, "AUTOMATION")
}

func (r *automationRepo) CreateAuthorizationCode(ctx context.Context, code automation.AuthorizationCode) error {
	db, err := r.writeDB()
	if err != nil {
		return err
	}
	scopes, err := json.Marshal(code.Scopes)
	if err != nil {
		return entErrToBizErr(err, "AUTOMATION")
	}
	_, err = db.ExecContext(ctx, r.data.Dialect().RenumberPlaceholders(`INSERT INTO automation_oauth_code
		(code_hash, device_id, client_id, redirect_uri, challenge, scopes_json, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`), code.CodeHash, code.DeviceID, code.ClientID,
		code.RedirectURI, code.Challenge, string(scopes), code.ExpiresAt)
	return entErrToBizErr(err, "AUTOMATION")
}

func (r *automationRepo) ConsumeAuthorizationCode(ctx context.Context, codeHash []byte) (automation.AuthorizationCode, error) {
	db, err := r.writeDB()
	if err != nil {
		return automation.AuthorizationCode{}, err
	}
	return scanAutomationAuthorizationCode(db.QueryRowContext(ctx, r.data.Dialect().RenumberPlaceholders(
		`UPDATE automation_oauth_code SET consumed_at=clock_timestamp()
		WHERE code_hash=? AND consumed_at IS NULL AND expires_at>clock_timestamp()
		RETURNING code_hash, device_id, client_id, redirect_uri, challenge, scopes_json, expires_at`), codeHash))
}

func (r *automationRepo) writeDB() (*sql.DB, error) {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return nil, apierror.Unavailable("AUTOMATION", "automation store unavailable")
	}
	return r.data.RWDB().WriteHandle(), nil
}

type automationScanner interface {
	Scan(dest ...any) error
}

func scanAutomationDevice(row automationScanner) (automation.Device, error) {
	var device automation.Device
	var scopes []byte
	var activatedAt, revokedAt sql.NullTime
	var revokedBy sql.NullInt64
	if err := row.Scan(&device.ID, &device.WorkspaceID, &device.Name, &device.CreatedBy, &device.TokenHash,
		&scopes, &device.TokenVersion, &device.Status, &device.CreatedAt, &device.ExpiresAt,
		&activatedAt, &revokedAt, &revokedBy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return automation.Device{}, automation.ErrNotFound
		}
		return automation.Device{}, entErrToBizErr(err, "AUTOMATION")
	}
	if err := json.Unmarshal(scopes, &device.Scopes); err != nil {
		return automation.Device{}, entErrToBizErr(err, "AUTOMATION")
	}
	if activatedAt.Valid {
		value := activatedAt.Time
		device.ActivatedAt = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		device.RevokedAt = &value
	}
	if revokedBy.Valid {
		value := revokedBy.Int64
		device.RevokedBy = &value
	}
	return device, nil
}

func scanAutomationAuthorizationCode(row automationScanner) (automation.AuthorizationCode, error) {
	var code automation.AuthorizationCode
	var scopes []byte
	if err := row.Scan(&code.CodeHash, &code.DeviceID, &code.ClientID, &code.RedirectURI,
		&code.Challenge, &scopes, &code.ExpiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return automation.AuthorizationCode{}, automation.ErrInvalidCode
		}
		return automation.AuthorizationCode{}, entErrToBizErr(err, "AUTOMATION")
	}
	if err := json.Unmarshal(scopes, &code.Scopes); err != nil {
		return automation.AuthorizationCode{}, entErrToBizErr(err, "AUTOMATION")
	}
	return code, nil
}
