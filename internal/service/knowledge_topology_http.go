package service

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	bizknowledge "aranea-agents/internal/biz/knowledge"
)

// 2026-12-08 知识库界面重设计的三个只读扩展路由（custom JSON，和体检 / 目录那批同一做法）：
//   - GET  /v1/knowledge/collections/{id}/topology      分层拓扑（主题簇 / 文档 / 实体）
//   - GET  /v1/knowledge/collections/{id}/doc-stats     文档表上的入链、出链、实体数
//   - POST /v1/knowledge/collections/{id}/doc-entities  给定文档各自提到的实体
//
// 权限口径同 knowledge_governance_http.go：先过库的读权限门（无权与不存在统一 404），
// 文档级可见性在数据层按 ctx 过滤，私有文档的实体不会漏出来。

func queryInt(r *http.Request, key string) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

// ServeCollectionTopology GET /v1/knowledge/collections/{id}/topology
//
// 查询参数：path_prefix（目录范围）、docs_per_cluster（每簇取前几篇，默认 12）、
// entity_limit（实体个数，默认 60，-1 不要实体层）、expand（可重复：这些簇取全部文档）、
// include（可重复：这些文档必须在结果里，连同显式邻居和它的实体）。
func (s *KnowledgeService) ServeCollectionTopology(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, ok := s.governanceCollection(w, r, collectionID, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	topo, err := s.uc.GetCollectionTopology(r.Context(), col.ID, bizknowledge.TopologyOptions{
		PathPrefix:     q.Get("path_prefix"),
		DocsPerCluster: queryInt(r, "docs_per_cluster"),
		EntityLimit:    queryInt(r, "entity_limit"),
		Expand:         q["expand"],
		Include:        q["include"],
	})
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, topo)
}

// ServeCollectionDocStats GET /v1/knowledge/collections/{id}/doc-stats
func (s *KnowledgeService) ServeCollectionDocStats(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, ok := s.governanceCollection(w, r, collectionID, false)
	if !ok {
		return
	}
	stats, err := s.uc.ListDocumentStats(r.Context(), col.ID)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"collection_id": col.ID, "stats": stats})
}

// ServeCollectionDocEntities POST /v1/knowledge/collections/{id}/doc-entities
// 请求体 {"doc_ids": [...], "per_doc": 8}。只读；用 POST 是因为文档 id 列表可能很长。
func (s *KnowledgeService) ServeCollectionDocEntities(w http.ResponseWriter, r *http.Request, collectionID string) {
	col, ok := s.governanceCollection(w, r, collectionID, false)
	if !ok {
		return
	}
	var body struct {
		DocIDs []string `json:"doc_ids"`
		PerDoc int      `json:"per_doc"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeKnowledgeErr(w, http.StatusBadRequest, "invalid json body")
		return
	}
	ents, err := s.uc.ListDocEntities(r.Context(), col.ID, body.DocIDs, body.PerDoc)
	if err != nil {
		writeKnowledgeGovErr(w, err)
		return
	}
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{"collection_id": col.ID, "entities": ents})
}
