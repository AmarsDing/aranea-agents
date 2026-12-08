// Command knowledgebackfill fills missing chunk vectors of local (folder)
// knowledge vaults through the same code the server uses
// (VaultSyncApplier.BackfillDocEmbeddings): Markdown chunk shape and the
// deterministic "<doc>-ch-<n>" ids of the sync path, vectors only — chunks,
// block refs and links are left untouched.
//
// It never binds a collection's semantic layer (embedding_model/dim); that
// stays the server's job (EnableCollectionSemantic). Vectors written while a
// collection is still lexical are ignored by retrieval until it is bound, so
// the tool can pre-fill a large vault before the bind and the server's own
// enable step then only has the remainder left.
//
//	go run -tags pgvector ./cmd/knowledgebackfill -dsn "$DSN" -collections <id>,<id> -workers 4
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aranea-agents/internal/biz"
	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/data"
	"aranea-agents/internal/knowledge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	_ "github.com/lib/pq"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("ARANEA_KNOWLEDGE_BACKFILL_DSN"), "PostgreSQL DSN")
	collections := flag.String("collections", "", "comma list of local vault collection ids")
	embedURL := flag.String("embed-url", "http://192.168.1.79:8101", "OpenAI-compatible embedding base URL")
	embedModel := flag.String("embed-model", "BAAI/bge-m3", "embedding model (must match the server's embedder)")
	embedKey := flag.String("embed-key", "offline-spark", "embedding API key")
	dim := flag.Int("dim", 1024, "embedding dimension")
	workers := flag.Int("workers", 4, "documents embedded in parallel")
	dryRun := flag.Bool("dry-run", false, "only count what is missing")
	limit := flag.Int("limit", 0, "at most this many documents per collection (0 = all); for trial runs")
	flag.Parse()
	if *dsn == "" || *collections == "" {
		fmt.Fprintln(os.Stderr, "knowledgebackfill: -dsn and -collections are required")
		os.Exit(2)
	}
	ctx := workspace.WithSystemWorkspace(context.Background())
	if err := run(ctx, *dsn, strings.Split(*collections, ","), *embedURL, *embedModel, *embedKey, *dim, *workers, *limit, *dryRun); err != nil {
		fmt.Fprintln(os.Stderr, "knowledgebackfill:", err)
		os.Exit(1)
	}
}

// missingDocsSQL 有块、且至少一个子块缺当前维度向量的已索引文档（与服务端
// ListDocumentsPendingReembed 的缺维判定同口径，但不要求集合已绑定语义层）。
const missingDocsSQL = `
SELECT d.id FROM knowledge_documents d
WHERE d.collection_id = $1 AND d.status = 'indexed' AND d.chunk_count > 0
  AND COALESCE(NULLIF(d.index_tier, ''), 'alpha') = 'alpha'
  AND EXISTS (
    SELECT 1 FROM knowledge_chunks c
    WHERE c.doc_id = d.id AND c.chunk_role = 'child'
      AND NOT EXISTS (SELECT 1 FROM chunk_embeddings ce WHERE ce.chunk_id = c.id AND ce.dim = $2))
ORDER BY d.rel_path`

func run(ctx context.Context, dsn string, ids []string, embedURL, embedModel, embedKey string, dim, workers, limit int, dryRun bool) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	lg := loggateway.NewNoop()
	d, err := data.NewDataForMemoryTool(db, 0, lg)
	if err != nil {
		return err
	}
	repo := data.NewKnowledgeRepo(d, lg)
	uc := biz.NewKnowledgeUsecase(repo, repo, repo)
	embedder := knowledge.NewMultiProviderEmbedder("openai", embedURL, embedKey, embedModel, dim, lg)
	if got, err := embedder.ProbeDim(ctx); err != nil || got != dim {
		return fmt.Errorf("embedder probe: dim=%d err=%v (want %d)", got, err, dim)
	}
	applier := knowledge.NewVaultSyncApplier(uc, nil, embedder, lg)

	for _, id := range ids {
		id = strings.TrimSpace(id)
		col, err := uc.GetCollection(ctx, id)
		if err != nil {
			return fmt.Errorf("collection %s: %w", id, err)
		}
		if col.VaultBackend == bizknowledge.VaultBackendTeam || strings.TrimSpace(col.RootPath) == "" {
			fmt.Printf("%s (%s): not a local vault, skipped\n", col.Name, id)
			continue
		}
		if col.EmbeddingModel != "" && col.EmbeddingModel != embedModel {
			return fmt.Errorf("collection %s is bound to %q, not %q", id, col.EmbeddingModel, embedModel)
		}
		semantic := col
		semantic.EmbeddingModel, semantic.Dim = embedModel, dim

		var docIDs []string
		rows, err := db.QueryContext(ctx, missingDocsSQL, id, dim)
		if err != nil {
			return err
		}
		for rows.Next() {
			var docID string
			if err := rows.Scan(&docID); err != nil {
				rows.Close()
				return err
			}
			docIDs = append(docIDs, docID)
		}
		rows.Close()
		fmt.Printf("%s (%s): %d documents missing %d-dim vectors\n", col.Name, id, len(docIDs), dim)
		if limit > 0 && len(docIDs) > limit {
			docIDs = docIDs[:limit]
			fmt.Printf("  limited to %d: %s\n", limit, strings.Join(docIDs, ","))
		}
		if dryRun || len(docIDs) == 0 {
			continue
		}

		start := time.Now()
		var done, drift, failed, chunks atomic.Int64
		jobs := make(chan string)
		var wg sync.WaitGroup
		var errMu sync.Mutex
		var firstErrs []string
		for w := 0; w < max(1, workers); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for docID := range jobs {
					doc, err := uc.GetDocument(ctx, docID)
					if err == nil {
						err = applier.BackfillDocEmbeddings(ctx, semantic, doc)
					}
					switch {
					case err == nil:
						done.Add(1)
						chunks.Add(int64(doc.ChunkCount))
					case errors.Is(err, knowledge.ErrVaultChunkShapeDrift):
						drift.Add(1)
					default:
						failed.Add(1)
						errMu.Lock()
						if len(firstErrs) < 5 {
							firstErrs = append(firstErrs, docID+": "+err.Error())
						}
						errMu.Unlock()
					}
					if n := done.Load() + drift.Load() + failed.Load(); n%100 == 0 {
						fmt.Printf("  %d/%d docs, %d chunks, %s\n", n, len(docIDs), chunks.Load(), time.Since(start).Round(time.Second))
					}
				}
			}()
		}
		for _, docID := range docIDs {
			jobs <- docID
		}
		close(jobs)
		wg.Wait()
		el := time.Since(start)
		fmt.Printf("%s: done=%d drift=%d failed=%d chunks=%d in %s (%.0f chunks/s)\n",
			col.Name, done.Load(), drift.Load(), failed.Load(), chunks.Load(), el.Round(time.Second),
			float64(chunks.Load())/el.Seconds())
		for _, e := range firstErrs {
			fmt.Println("  error:", e)
		}
	}
	return nil
}
