package biz

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// MemoryScene represents a meso-scale thematic cluster bridging immutable raw
// L2 episodes and atomic L3 facts (inspired by EverMemOS MemScenes + ACE
// incremental playbook curation + NeurIPS 2026 anti-generational-corruption).
//
// Core invariant: every curated bullet retains explicit provenance pointers
// (SourceFactIDs / SourceEpisodeIDs), and updates are incremental (append /
// deduplicate / supersede) rather than destructive full-summary rewrites.
type MemoryScene struct {
	SceneID          string        `json:"scene_id"`
	Topic            string        `json:"topic"`
	Domain           MemoryDomain  `json:"domain"`
	SummaryBullets   []SceneBullet `json:"summary_bullets"`
	EntityIDs        []string      `json:"entity_ids,omitempty"`
	SourceFactIDs    []string      `json:"source_fact_ids,omitempty"`
	SourceEpisodeIDs []string      `json:"source_episode_ids,omitempty"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

// SceneBullet is one provenance-anchored insight inside a MemoryScene.
type SceneBullet struct {
	Text         string    `json:"text"`
	SlotKey      string    `json:"slot_key,omitempty"`
	SourceFactID string    `json:"source_fact_id"`
	Confidence   float64   `json:"confidence"`
	RecordedAt   time.Time `json:"recorded_at"`
	Superseded   bool      `json:"superseded,omitempty"`
}

// CurateSceneIncremental applies ACE-style non-destructive incremental curation
// to a MemoryScene:
//   - Never destroys provenance pointers to immutable L2/L3 traces;
//   - Deduplicates near-identical bullets (lexical Jaccard >= 0.85);
//   - When an incoming bullet updates the same governed SlotKey, marks the older
//     bullet Superseded=true rather than letting conflicting values co-exist;
//   - Caps active bullets to maxBullets (default 16) keeping highest-recency/confidence.
func CurateSceneIncremental(scene *MemoryScene, incoming []SceneBullet, maxBullets int) {
	if scene == nil || len(incoming) == 0 {
		return
	}
	if maxBullets <= 0 {
		maxBullets = 16
	}
	factSet := make(map[string]struct{}, len(scene.SourceFactIDs)+len(incoming))
	for _, id := range scene.SourceFactIDs {
		factSet[id] = struct{}{}
	}
	for _, nb := range incoming {
		txt := strings.TrimSpace(nb.Text)
		if txt == "" {
			continue
		}
		if nb.SlotKey == "" {
			nb.SlotKey = PreferenceSlotKey(txt)
		}
		if nb.RecordedAt.IsZero() {
			nb.RecordedAt = time.Now().UTC()
		}
		if nb.SourceFactID != "" {
			if _, ok := factSet[nb.SourceFactID]; !ok {
				factSet[nb.SourceFactID] = struct{}{}
				scene.SourceFactIDs = append(scene.SourceFactIDs, nb.SourceFactID)
			}
		}

		// Check dedupe or governed-slot supersession against active bullets.
		isDup := false
		for i := range scene.SummaryBullets {
			existing := &scene.SummaryBullets[i]
			if existing.Superseded {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(existing.Text), txt) ||
				JaccardWordSet(existing.Text, txt) >= 0.85 {
				// Reinforce existing bullet instead of duplicating; keep anchored to
				// the newest active SourceFactID so pruning an older superseded ID
				// never drops the bullet while the newer duplicate fact is alive.
				if nb.Confidence > existing.Confidence {
					existing.Confidence = nb.Confidence
				}
				if nb.RecordedAt.After(existing.RecordedAt) || existing.SourceFactID == "" {
					existing.RecordedAt = nb.RecordedAt
					if nb.SourceFactID != "" {
						existing.SourceFactID = nb.SourceFactID
					}
					existing.Text = txt
				}
				isDup = true
				break
			}
			if nb.SlotKey != "" && existing.SlotKey == nb.SlotKey {
				// Newer governed-slot value supersedes older bullet cleanly.
				existing.Superseded = true
			}
		}
		if !isDup {
			nb.Text = txt
			scene.SummaryBullets = append(scene.SummaryBullets, nb)
		}
	}

	// Keep active bullets bounded (most recent & confident first), preserving
	// superseded entries only up to maxBullets for audit trace.
	var active, archived []SceneBullet
	for _, b := range scene.SummaryBullets {
		if b.Superseded {
			archived = append(archived, b)
		} else {
			active = append(active, b)
		}
	}
	sort.SliceStable(active, func(i, j int) bool {
		if !active[i].RecordedAt.Equal(active[j].RecordedAt) {
			return active[i].RecordedAt.After(active[j].RecordedAt)
		}
		return active[i].Confidence > active[j].Confidence
	})
	if len(active) > maxBullets {
		active = active[:maxBullets]
	}
	if len(archived) > maxBullets {
		archived = archived[len(archived)-maxBullets:]
	}
	scene.SummaryBullets = append(active, archived...)
	scene.UpdatedAt = time.Now().UTC()
}

// PruneSceneByActiveFacts marks any scene bullet whose backing SourceFactID is
// no longer in activeFactIDs as Superseded=true and prunes stale SourceFactIDs.
// A nil activeFactIDs map skips pruning (caller did not supply an active set);
// an empty non-nil map prunes all fact-backed bullets.
func PruneSceneByActiveFacts(scene *MemoryScene, activeFactIDs map[string]struct{}) int {
	if scene == nil || activeFactIDs == nil {
		return 0
	}
	pruned := 0
	for i := range scene.SummaryBullets {
		b := &scene.SummaryBullets[i]
		if b.Superseded || strings.TrimSpace(b.SourceFactID) == "" {
			continue
		}
		if _, alive := activeFactIDs[strings.TrimSpace(b.SourceFactID)]; !alive {
			b.Superseded = true
			pruned++
		}
	}
	if len(scene.SourceFactIDs) > 0 {
		kept := make([]string, 0, len(scene.SourceFactIDs))
		for _, id := range scene.SourceFactIDs {
			if _, alive := activeFactIDs[strings.TrimSpace(id)]; alive {
				kept = append(kept, id)
			}
		}
		scene.SourceFactIDs = kept
	}
	if pruned > 0 {
		scene.UpdatedAt = time.Now().UTC()
	}
	return pruned
}

// FormatSceneCue renders only active, non-superseded bullets of a MemoryScene
// within maxRunes with provenance tags so downstream reasoning stays grounded.
func FormatSceneCue(scene *MemoryScene, maxRunes int) string {
	if scene == nil || len(scene.SummaryBullets) == 0 {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 1600
	}
	header := fmt.Sprintf("<memory_scene topic=%q>\n", scene.Topic)
	const footer = "</memory_scene>"
	budget := maxRunes - utf8.RuneCountInString(header) - utf8.RuneCountInString(footer)
	if budget <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for _, item := range scene.SummaryBullets {
		if item.Superseded {
			continue
		}
		line := fmt.Sprintf("- %s [src:%s]\n", item.Text, item.SourceFactID)
		n := utf8.RuneCountInString(line)
		if used+n > budget {
			break
		}
		b.WriteString(line)
		used += n
	}
	if used == 0 {
		return ""
	}
	return header + b.String() + footer
}
