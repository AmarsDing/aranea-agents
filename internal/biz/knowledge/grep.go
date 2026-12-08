package knowledge

import (
	"context"
	"strings"

	"aranea-agents/pkg/apierror"
)

// DocumentGrepQuery 是 knowledge_find 的文档级预筛条件（C1，2605.15184 / 2605.05242）。
// 在数据库里先找出「正文含关键词且调用方可见」的文档，再由工具逐行取命中行，
// 避免逐篇拉取正文（原实现每库只扫最新 500 篇，大库覆盖不全）。
type DocumentGrepQuery struct {
	CollectionIDs []string
	PathPrefix    string
	Needle        string
	CaseSensitive bool
	Limit         int
}

// DocumentGrepRepo 文档正文预筛端口（可选能力：未实现时 GrepDocuments 返回 Unavailable，调用方回退逐篇扫描）。
// Stability:evolving
type DocumentGrepRepo interface {
	GrepDocuments(ctx context.Context, q DocumentGrepQuery) ([]Document, error)
}

const (
	grepDefaultLimit = 200
	grepMaxLimit     = 500
)

// GrepDocuments 返回正文包含 Needle 的可见文档（按更新时间倒序）。
// 权限：数据层按调用方工作区与文档可见性过滤；调用方仍须先确认库在授权范围内。
func (u *Usecase) GrepDocuments(ctx context.Context, q DocumentGrepQuery) ([]Document, error) {
	if err := u.requireRepo(); err != nil {
		return nil, err
	}
	g, ok := u.documents.(DocumentGrepRepo)
	if !ok {
		return nil, apierror.Unavailable(apierror.DomainKnowledge, "document grep not supported by repo")
	}
	q.Needle = strings.TrimSpace(q.Needle)
	if q.Needle == "" {
		return nil, apierror.BadRequest(apierror.DomainKnowledge, "grep needle is required")
	}
	if len(q.CollectionIDs) == 0 {
		return nil, nil
	}
	if q.Limit <= 0 {
		q.Limit = grepDefaultLimit
	}
	if q.Limit > grepMaxLimit {
		q.Limit = grepMaxLimit
	}
	q.PathPrefix = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(q.PathPrefix), "\\", "/"), "/")
	return g.GrepDocuments(ctx, q)
}
