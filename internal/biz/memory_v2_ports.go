package biz

import "context"

// MemorySceneStore persists meso-scale MemoryScene clusters (EverMemOS MemScenes).
type MemorySceneStore interface {
	UpsertScene(ctx context.Context, scopeType, scopeID, userID, agentID string, scene MemoryScene) error
	GetSceneByTopic(ctx context.Context, scopeType, scopeID, topic string) (MemoryScene, bool, error)
	ListScenes(ctx context.Context, scopeType, scopeID string, limit int) ([]MemoryScene, error)
}

// EntityFactBridgeStore activates the L3 <-> L4 memory_entity_facts bipartite
// bridge table for HippoRAG 2 Personalized PageRank and cross-modal traversal.
type EntityFactBridgeStore interface {
	LinkEntityFact(ctx context.Context, entityID, factID, role string) error
	ListFactIDsByEntityIDs(ctx context.Context, entityIDs []string, limitPerEntity int) (map[string][]string, error)
}

// VisualPatchRecord is one binary-quantized multi-vector patch stored in
// memory_visual_patches for Postgres-native ColQwen/Jina-v4 MaxSim scoring.
type VisualPatchRecord struct {
	FactID     string
	PageNo     int
	PatchIdx   int
	ArtifactID string
	ModelID    string
	Bits       string // '0'/'1' bitstring (e.g. 128-bit binary quantized patch)
}

// VisualPatchStore persists and scores binary-quantized visual patch vectors.
type VisualPatchStore interface {
	UpsertVisualPatches(ctx context.Context, userID, factID, artifactID, modelID string, patches []VisualPatchRecord) error
	ScoreFactsMaxSim(ctx context.Context, userID, modelID string, factIDs []string, queryBitVectors []string) (map[string]float64, error)
}
