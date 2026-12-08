package data

import (
	"context"
	"fmt"

	"aranea-agents/internal/conf"
	"aranea-agents/internal/data/ent"
	"aranea-agents/pkg/loggateway"
)

func ensureInitialAdminFromConfig(ctx context.Context, client *ent.Client, d *conf.Data, lg loggateway.Logger) error {
	if client == nil || d == nil {
		return nil
	}
	ia := d.GetInitialAdmin()
	if ia == nil {
		return nil
	}
	name := ia.GetName()
	pwd := ia.GetPassword()
	if name == "" || pwd == "" {
		return nil
	}
	count, err := client.Admin.Query().Count(ctx)
	if err != nil {
		lg.Warn("seed step failed", loggateway.StepID("data.seed.admin_count"), loggateway.Err(err))
		return fmt.Errorf("initial admin count: %w", err)
	}
	if count > 0 {
		lg.Info("initial admin skipped: admins already exist",
			loggateway.StepID("admin.seed"), loggateway.Int("count", count))
		return nil
	}
	hashed, err := hashAdminPassword(pwd)
	if err != nil {
		lg.Warn("seed step failed", loggateway.StepID("data.seed.admin_hash"), loggateway.Err(err))
		return fmt.Errorf("hash initial admin password: %w", err)
	}
	_, err = client.Admin.Create().
		SetName(name).
		SetEmail(ia.GetEmail()).
		SetAccess(ia.GetAccess()).
		SetAvatar("").
		SetPassword(hashed).
		Save(ctx)
	if err != nil {
		lg.Warn("seed step failed", loggateway.StepID("data.seed.admin_create"), loggateway.Err(err))
		return fmt.Errorf("seed initial admin: %w", err)
	}
	lg.Info("initial admin seeded from config",
		loggateway.StepID("admin.seed"), loggateway.Str("admin_name", name))
	return nil
}
