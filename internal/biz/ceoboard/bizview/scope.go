package bizview

import (
	"aranea-agents/internal/data/ent"
	"aranea-agents/internal/data/ent/contentitem"
	"aranea-agents/internal/data/ent/graphdefinition"
	"aranea-agents/internal/data/ent/graphexecution"
	"aranea-agents/internal/data/ent/publishjob"
	"aranea-agents/internal/data/ent/reviewtask"
	"aranea-agents/internal/data/ent/session"
	"aranea-agents/internal/data/ent/team"
	"aranea-agents/internal/data/ent/teamrun"
	"aranea-agents/internal/workspace"

	"entgo.io/ent/dialect/sql"
)

type snapshotScope string

// ownership follows workspace.AssertWorkspace for legacy tenant-owned rows.
func (scope snapshotScope) ownership(s *sql.Selector) *sql.Predicate {
	column := s.C("workspace_id")
	if scope.isDefault() {
		return sql.In(column, string(scope), "")
	}
	return sql.EQ(column, string(scope))
}

func (scope snapshotScope) whereOwned(s *sql.Selector) {
	s.Where(scope.ownership(s))
}

func (scope snapshotScope) isDefault() bool {
	return string(scope) == workspace.DefaultWorkspaceID
}

func (scope snapshotScope) legacyRows() *sql.Predicate {
	if scope.isDefault() {
		return sql.Not(sql.False())
	}
	return sql.False()
}

// through resolves the owner through a persisted relationship. A fallback is
// only considered if the referenced row is missing, never on a scope mismatch.
func through(s *sql.Selector, column, table string, owner func(*sql.Selector) *sql.Predicate, fallback *sql.Predicate) *sql.Predicate {
	related := sql.Dialect(s.Dialect()).Select("id").From(sql.Table(table))
	owned := related.Clone()
	owned.Where(owner(owned))
	return sql.Or(sql.In(s.C(column), owned), sql.And(sql.NotIn(s.C(column), related), fallback))
}

func (scope snapshotScope) graphExecutionOwner(s *sql.Selector) *sql.Predicate {
	graph := through(s, graphexecution.FieldGraphID, graphdefinition.Table, scope.ownership, scope.legacyRows())
	return through(s, graphexecution.FieldSessionID, session.Table, scope.ownership, graph)
}

func (scope snapshotScope) reviewOwner(s *sql.Selector) *sql.Predicate {
	execution := through(s, reviewtask.FieldGraphExecutionID, graphexecution.Table, scope.graphExecutionOwner, scope.legacyRows())
	return through(s, reviewtask.FieldContentItemID, contentitem.Table, scope.ownership, execution)
}

func (scope snapshotScope) reviews(client *ent.Client) *ent.ReviewTaskQuery {
	return client.ReviewTask.Query().Where(func(s *sql.Selector) { s.Where(scope.reviewOwner(s)) })
}

func (scope snapshotScope) publishJobs(client *ent.Client) *ent.PublishJobQuery {
	return client.PublishJob.Query().Where(func(s *sql.Selector) {
		review := through(s, publishjob.FieldReviewTaskID, reviewtask.Table, scope.reviewOwner, scope.legacyRows())
		s.Where(through(s, publishjob.FieldContentItemID, contentitem.Table, scope.ownership, review))
	})
}

func (scope snapshotScope) teamRuns(client *ent.Client) *ent.TeamRunQuery {
	return client.TeamRun.Query().Where(func(s *sql.Selector) {
		owningTeam := through(s, teamrun.FieldTeamID, team.Table, scope.ownership, scope.legacyRows())
		s.Where(through(s, teamrun.FieldSessionID, session.Table, scope.ownership, owningTeam))
	})
}

// The legacy commerce tables have no workspace key. Only the default workspace
// may include them until their write paths persist an explicit owner.
func (scope snapshotScope) whereLegacyCommerce(s *sql.Selector) {
	if !scope.isDefault() {
		s.Where(sql.False())
	}
}

// Legacy screens do not yet scope their queries. Tenant snapshots can show the
// facts with known owners while leaving those links unavailable.
func applyWorkspaceDrills(snapshot *Snapshot) {
	for i := range snapshot.KPIs {
		markWorkspaceMetric(&snapshot.KPIs[i])
	}
	for i := range snapshot.Modules {
		module := &snapshot.Modules[i]
		for j := range module.Metrics {
			markWorkspaceMetric(&module.Metrics[j])
		}
		for j := range module.Entities {
			module.Entities[j].Drill = safeWorkspaceDrill(module.Entities[j].Drill)
		}
		if module.ID == "commerce" {
			module.Health = "gray"
			module.Entities = nil
		}
	}
	for i := range snapshot.Anomalies {
		snapshot.Anomalies[i].Drill = safeWorkspaceDrill(snapshot.Anomalies[i].Drill)
	}
	snapshot.Coverage = append(snapshot.Coverage, Coverage{
		ID: "workspaceCommerce", Name: "商机与供应商", Note: "当前工作区尚未接入商机与供应商的数据来源。",
	})
}

func markWorkspaceMetric(metric *Metric) {
	metric.Drill = safeWorkspaceDrill(metric.Drill)
	switch metric.ID {
	case "opportunity_open", "conversion_rate", "supply_coverage":
		metric.Pending, metric.Display, metric.Health, metric.Value = true, "—", "gray", -1
	}
}

func safeWorkspaceDrill(drill *Drill) *Drill {
	if drill == nil {
		return nil
	}
	switch drill.Path {
	case "/content-inbox", "/review-queue", "/opportunity-board", "/sourcing":
		return nil
	default:
		return drill
	}
}
