package main

import (
	"os"
	"strings"

	"aranea-agents/internal/conf"
)

// applyEnvOverrides overlays flat production environment variables onto the
// scanned Bootstrap config. Kratos env.NewSource() cannot reliably override
// nested YAML keys (e.g. DATA__POSTGRES__SOURCE), so production secret/DSN
// injection uses explicit ARANEA_* environment variables applied here.
func applyEnvOverrides(bc *conf.Bootstrap) {
	if bc == nil {
		return
	}
	if dsn := strings.TrimSpace(os.Getenv("ARANEA_PG_DSN")); dsn != "" {
		if bc.Data == nil {
			bc.Data = &conf.Data{}
		}
		if bc.Data.Postgres == nil {
			bc.Data.Postgres = &conf.Data_Postgres{}
		}
		bc.Data.Postgres.Source = dsn
	}
	if pwd := os.Getenv("ARANEA_INITIAL_ADMIN_PASSWORD"); strings.TrimSpace(pwd) != "" {
		if bc.Data == nil {
			bc.Data = &conf.Data{}
		}
		if bc.Data.InitialAdmin == nil {
			bc.Data.InitialAdmin = &conf.Data_InitialAdmin{
				Name:   "admin",
				Access: "admin",
				Email:  "admin@local.invalid",
			}
		}
		if strings.TrimSpace(bc.Data.InitialAdmin.Name) == "" {
			bc.Data.InitialAdmin.Name = "admin"
		}
		if strings.TrimSpace(bc.Data.InitialAdmin.Access) == "" {
			bc.Data.InitialAdmin.Access = "admin"
		}
		if strings.TrimSpace(bc.Data.InitialAdmin.Email) == "" {
			bc.Data.InitialAdmin.Email = "admin@local.invalid"
		}
		bc.Data.InitialAdmin.Password = pwd
	}
}
