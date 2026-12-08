package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/knowledge"
	"aranea-agents/pkg/loggateway"
)

const (
	defaultEvalSearchMaxBytes       int64 = 28 << 20 // safety margin under 30 MiB platform limit
	defaultEvalReturnMaxImages            = 4
	defaultEvalCrossModalCacheUser        = 512
	defaultEvalCrossModalMaxUsers         = 1024
	defaultEvalMediaSHAMaxEntries         = 8192
)

// sha256Hex computes the lowercase hex SHA-256 digest of raw image bytes.
func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// evalMediaSHAIndex maps (userID, sha256) -> saved evidence file path without
// writing any extra files or subdirectories inside EVAL_MEDIA_DIR. On cache
// miss (e.g. after server restart), it scans <dir>/<sanitizedUser>/ at most
// once per user (negative-caching misses to prevent repeated O(N) disk scans).
type evalMediaSHAIndex struct {
	mu           sync.RWMutex
	paths        map[string]string // userID + "|" + sha256 -> file path
	scannedUsers map[string]bool   // userID -> true once directory has been indexed
	scanMu       sync.Mutex        // serializes cold-start directory scans
}

func newEvalMediaSHAIndex() *evalMediaSHAIndex {
	return &evalMediaSHAIndex{
		paths:        map[string]string{},
		scannedUsers: map[string]bool{},
	}
}

func (idx *evalMediaSHAIndex) Record(userID, shaHex, path string) {
	if idx == nil || strings.TrimSpace(userID) == "" || len(shaHex) != 64 || strings.TrimSpace(path) == "" {
		return
	}
	idx.mu.Lock()
	if len(idx.paths) >= defaultEvalMediaSHAMaxEntries {
		idx.paths = map[string]string{}
		idx.scannedUsers = map[string]bool{}
	}
	idx.paths[userID+"|"+strings.ToLower(shaHex)] = path
	idx.mu.Unlock()
}

func (idx *evalMediaSHAIndex) Load(dir, userID, shaHex, mime string, maxBytes int64) ([]byte, string, error) {
	shaHex = strings.ToLower(strings.TrimSpace(shaHex))
	if dir == "" || len(shaHex) != 64 {
		return nil, "", os.ErrNotExist
	}
	for _, r := range shaHex {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return nil, "", os.ErrInvalid
		}
	}
	readChecked := func(p string) ([]byte, string, error) {
		info, err := os.Stat(p)
		if err != nil {
			return nil, "", err
		}
		if maxBytes > 0 && info.Size() > maxBytes {
			return nil, mime, errEvalImageTooLarge
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, "", err
		}
		m := mime
		if m == "" {
			m = mimeFromExt(filepath.Ext(p))
		}
		return raw, m, nil
	}
	key := userID + "|" + shaHex
	if idx != nil {
		idx.mu.RLock()
		cached := idx.paths[key]
		alreadyScanned := idx.scannedUsers[userID]
		idx.mu.RUnlock()
		if cached != "" {
			if raw, m, err := readChecked(cached); err == nil {
				return raw, m, nil
			}
		} else if alreadyScanned {
			return nil, "", os.ErrNotExist
		}
	}

	// Cold-start fallback: scan the user's sanitized evidence directory at most
	// once and index every file so subsequent misses return O(1) without I/O.
	if idx != nil {
		idx.scanMu.Lock()
		defer idx.scanMu.Unlock()
		idx.mu.RLock()
		cached := idx.paths[key]
		alreadyScanned := idx.scannedUsers[userID]
		idx.mu.RUnlock()
		if cached != "" {
			if raw, m, err := readChecked(cached); err == nil {
				return raw, m, nil
			}
		} else if alreadyScanned {
			return nil, "", os.ErrNotExist
		}
	}

	sub := filepath.Join(dir, sanitizeFileToken(userID))
	entries, err := os.ReadDir(sub)
	if err != nil {
		if idx != nil && os.IsNotExist(err) {
			idx.mu.Lock()
			idx.scannedUsers[userID] = true
			idx.mu.Unlock()
		}
		return nil, "", err
	}
	var foundRaw []byte
	var foundMime string
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		p := filepath.Join(sub, ent.Name())
		raw, m, rerr := readChecked(p)
		if rerr != nil {
			continue
		}
		got := sha256Hex(raw)
		if idx != nil {
			idx.Record(userID, got, p)
		}
		if got == shaHex && foundRaw == nil {
			foundRaw = raw
			foundMime = m
		}
	}
	if idx != nil {
		idx.mu.Lock()
		idx.scannedUsers[userID] = true
		idx.mu.Unlock()
	}
	if foundRaw != nil {
		return foundRaw, foundMime, nil
	}
	return nil, "", os.ErrNotExist
}

func mimeFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}

// multimodalSearchItem mirrors biz.EvalMemoryItem on the wire, except Content
// can be either a plain string or an AML Cycle-2 ContentPart array containing
// both text evidence and inline original image_url parts.
type multimodalSearchItem struct {
	ID        string  `json:"id"`
	Content   any     `json:"content"`
	Score     float64 `json:"score"`
	Timestamp string  `json:"timestamp"`
	CreatedAt string  `json:"created_at"`
}

type multimodalSearchResponse struct {
	Data  []multimodalSearchItem `json:"data"`
	Error string                 `json:"error,omitempty"`
}

type wireContentPart struct {
	Type     string       `json:"type"`
	Text     string       `json:"text,omitempty"`
	ImageURL *wireImgPart `json:"image_url,omitempty"`
}

type wireImgPart struct {
	URL string `json:"url"`
}

// buildMultimodalSearchItems upgrades items carrying content-addressed Media
// into dual-track ContentPart[] (text + inline base64 original image) while
// enforcing both the total response byte budget (<=28 MiB safety margin under
// the 30 MiB AML contract limit) and the max returned image count.
func buildMultimodalSearchItems(
	shaIdx *evalMediaSHAIndex,
	mediaDir, userID string,
	items []biz.EvalMemoryItem,
	maxRespBytes int64,
	maxImages int,
	maxSingleImageBytes int64,
) []multimodalSearchItem {
	if maxRespBytes <= 0 {
		maxRespBytes = defaultEvalSearchMaxBytes
	}
	if maxImages <= 0 {
		maxImages = defaultEvalReturnMaxImages
	}
	var usedBytes int64
	for _, it := range items {
		usedBytes += int64(len(it.Content)) + 160
	}
	imagesAttached := 0
	seenSHA := map[string]bool{}
	out := make([]multimodalSearchItem, 0, len(items))
	for _, it := range items {
		wireItem := multimodalSearchItem{
			ID:        it.ID,
			Content:   it.Content,
			Score:     it.Score,
			Timestamp: it.Timestamp,
			CreatedAt: it.CreatedAt,
		}
		if mediaDir != "" && len(it.Media) > 0 && imagesAttached < maxImages {
			parts := make([]wireContentPart, 0, 1+len(it.Media))
			if strings.TrimSpace(it.Content) != "" {
				parts = append(parts, wireContentPart{Type: "text", Text: it.Content})
			}
			addedImg := false
			for _, m := range it.Media {
				if imagesAttached >= maxImages {
					break
				}
				if m.Type != "image_url" && m.Type != "image" {
					continue
				}
				sha := strings.ToLower(strings.TrimSpace(m.SHA256))
				if sha == "" || seenSHA[sha] {
					continue
				}
				raw, mime, err := shaIdx.Load(mediaDir, userID, sha, m.Mime, maxSingleImageBytes)
				if err != nil || len(raw) == 0 {
					continue
				}
				encodedLen := int64(base64.StdEncoding.EncodedLen(len(raw)) + len("data:;base64,") + len(mime) + 64)
				if usedBytes+encodedLen > maxRespBytes {
					continue
				}
				usedBytes += encodedLen
				seenSHA[sha] = true
				imagesAttached++
				addedImg = true
				dataURI := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
				parts = append(parts, wireContentPart{
					Type:     "image_url",
					ImageURL: &wireImgPart{URL: dataURI},
				})
			}
			if addedImg {
				wireItem.Content = parts
			}
		}
		out = append(out, wireItem)
	}
	return out
}

// ---------- Cross-Modal Visual Index (SigLIP2 / VL) for cmd/memoryeval ----------

type evalVisualEntry struct {
	ID        string
	UserID    string
	SHA256    string
	Mime      string
	Bytes     int
	Content   string
	Timestamp string
	Vec       []float32
}

// evalCrossModalIndex provides user-isolated SigLIP2/VL text-to-image and
// image-to-image retrieval inside cmd/memoryeval when EVAL_CROSSMODAL_EMBED_URL
// (or ARANEA_CROSSMODAL_EMBED_URL) is configured. Both total users and entries
// per user are strictly bounded, and duplicate (user, sha256) images skip
// redundant remote embedding calls.
type evalCrossModalIndex struct {
	embedder biz.CrossModalEmbedder
	lg       loggateway.Logger
	maxUsers int

	mu        sync.RWMutex
	byUser    map[string]map[string]evalVisualEntry // user_id -> sha256 -> entry
	userOrder []string                              // FIFO/LRU eviction queue for total-user cap
}

func newEvalCrossModalIndexFromEnv(lg loggateway.Logger) *evalCrossModalIndex {
	ep := strings.TrimSpace(os.Getenv("EVAL_CROSSMODAL_EMBED_URL"))
	if ep == "" {
		ep = strings.TrimSpace(os.Getenv("ARANEA_CROSSMODAL_EMBED_URL"))
	}
	if ep == "" {
		return nil
	}
	model := strings.TrimSpace(os.Getenv("EVAL_CROSSMODAL_EMBED_MODEL"))
	if model == "" {
		model = strings.TrimSpace(os.Getenv("ARANEA_CROSSMODAL_EMBED_MODEL"))
	}
	emb := knowledge.NewHTTPCrossModalEmbedder(ep, model, 10*time.Second)
	if emb == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	lg.Info("eval cross-modal visual index enabled",
		loggateway.StepID("memoryeval.crossmodal"), loggateway.Str("model", emb.CrossModalModelID()))
	return newEvalCrossModalIndex(emb, lg)
}

func newEvalCrossModalIndex(emb biz.CrossModalEmbedder, lg loggateway.Logger) *evalCrossModalIndex {
	if emb == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &evalCrossModalIndex{
		embedder: emb,
		lg:       lg,
		maxUsers: defaultEvalCrossModalMaxUsers,
		byUser:   map[string]map[string]evalVisualEntry{},
	}
}

// IndexImage embeds raw image bytes into the cross-modal space unless already
// indexed for (userID, shaHex). Returns true when stored/present in the index.
func (idx *evalCrossModalIndex) IndexImage(ctx context.Context, userID, id, shaHex, mime, content, ts string, raw []byte) bool {
	if idx == nil || idx.embedder == nil || len(raw) == 0 || strings.TrimSpace(userID) == "" || strings.TrimSpace(shaHex) == "" {
		return false
	}
	shaHex = strings.ToLower(strings.TrimSpace(shaHex))
	contentTrim := strings.TrimSpace(content)

	// Fast-path dedup: never re-embed an image already indexed for this user
	// (prevents redundant remote HTTP calls on request_id replay or repeated uploads).
	idx.mu.RLock()
	if bucket := idx.byUser[userID]; bucket != nil {
		if existing, ok := bucket[shaHex]; ok {
			idx.mu.RUnlock()
			if existing.Content == "" && contentTrim != "" {
				idx.mu.Lock()
				if b := idx.byUser[userID]; b != nil {
					if ex, still := b[shaHex]; still && ex.Content == "" {
						ex.Content = contentTrim
						b[shaHex] = ex
					}
				}
				idx.mu.Unlock()
			}
			return true
		}
	}
	idx.mu.RUnlock()

	vec, err := idx.embedder.EmbedCrossModalImage(ctx, raw, mime)
	if err != nil || len(vec) == 0 {
		idx.lg.Warn("eval cross-modal image embed failed",
			loggateway.StepID("memoryeval.crossmodal"), loggateway.Str("user_id", userID), loggateway.Err(err))
		return false
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	bucket := idx.byUser[userID]
	if bucket == nil {
		maxU := idx.maxUsers
		if maxU <= 0 {
			maxU = defaultEvalCrossModalMaxUsers
		}
		for len(idx.byUser) >= maxU && len(idx.userOrder) > 0 {
			evict := idx.userOrder[0]
			idx.userOrder = idx.userOrder[1:]
			delete(idx.byUser, evict)
		}
		bucket = map[string]evalVisualEntry{}
		idx.byUser[userID] = bucket
		idx.userOrder = append(idx.userOrder, userID)
	}
	if len(bucket) >= defaultEvalCrossModalCacheUser {
		if _, exists := bucket[shaHex]; !exists {
			for k := range bucket {
				delete(bucket, k)
				break
			}
		}
	}
	bucket[shaHex] = evalVisualEntry{
		ID:        id,
		UserID:    userID,
		SHA256:    shaHex,
		Mime:      mime,
		Bytes:     len(raw),
		Content:   contentTrim,
		Timestamp: ts,
		Vec:       vec,
	}
	return true
}

func (idx *evalCrossModalIndex) Search(ctx context.Context, userID, queryText string, queryImages []rawImageRef, maxImageBytes int64, topK int) []biz.EvalMemoryItem {
	if idx == nil || idx.embedder == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	idx.mu.RLock()
	bucket := idx.byUser[userID]
	if len(bucket) == 0 {
		idx.mu.RUnlock()
		return nil
	}
	entries := make([]evalVisualEntry, 0, len(bucket))
	for _, e := range bucket {
		entries = append(entries, e)
	}
	idx.mu.RUnlock()

	var qVecs [][]float32
	if q := strings.TrimSpace(queryText); q != "" {
		if vec, err := idx.embedder.EmbedCrossModalText(ctx, q); err == nil && len(vec) > 0 {
			qVecs = append(qVecs, vec)
		}
	}
	for _, img := range queryImages {
		mime, payload, ok := parseEvalDataURI(img.URL)
		if !ok {
			continue
		}
		raw, err := decodeEvalImagePayload(payload, maxImageBytes)
		if err != nil || len(raw) == 0 {
			continue
		}
		if vec, err := idx.embedder.EmbedCrossModalImage(ctx, raw, mime); err == nil && len(vec) > 0 {
			qVecs = append(qVecs, vec)
		}
	}
	if len(qVecs) == 0 {
		return nil
	}
	if topK <= 0 {
		topK = 8
	}
	type scored struct {
		entry evalVisualEntry
		sim   float64
	}
	var hits []scored
	for _, e := range entries {
		best := 0.0
		for _, qv := range qVecs {
			if s := evalCosineFloat32(qv, e.Vec); s > best {
				best = s
			}
		}
		if best >= 0.15 {
			hits = append(hits, scored{entry: e, sim: best})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].sim != hits[j].sim {
			return hits[i].sim > hits[j].sim
		}
		return hits[i].entry.SHA256 < hits[j].entry.SHA256
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	out := make([]biz.EvalMemoryItem, 0, len(hits))
	for _, h := range hits {
		txt := h.entry.Content
		if txt == "" {
			txt = "[visual_memory]"
		}
		out = append(out, biz.EvalMemoryItem{
			ID:        "cm:" + h.entry.SHA256[:16],
			Content:   txt,
			Score:     h.sim,
			Timestamp: h.entry.Timestamp,
			CreatedAt: h.entry.Timestamp,
			Media: []biz.EvalContentPart{{
				Type:   "image_url",
				Index:  0,
				Mime:   h.entry.Mime,
				Bytes:  h.entry.Bytes,
				SHA256: h.entry.SHA256,
			}},
		})
	}
	return out
}

// fuseEvalSearchWithCrossModal combines textual/caption search items with
// cross-modal visual hits via Reciprocal Rank Fusion (k=60), deduplicating by
// media SHA-256 so an image retrieved by both tracks gets boosted and retains
// its original image reference.
func fuseEvalSearchWithCrossModal(base []biz.EvalMemoryItem, vis []biz.EvalMemoryItem, topK int32) []biz.EvalMemoryItem {
	if len(vis) == 0 {
		return base
	}
	if len(base) == 0 {
		if topK > 0 && len(vis) > int(topK) {
			return vis[:topK]
		}
		return vis
	}
	const rrfK = 60.0
	type acc struct {
		item  biz.EvalMemoryItem
		score float64
	}
	byKey := map[string]*acc{}
	keyOf := func(it biz.EvalMemoryItem) string {
		for _, m := range it.Media {
			if m.SHA256 != "" {
				return "sha:" + m.SHA256
			}
		}
		return "id:" + it.ID
	}
	for i, it := range base {
		k := keyOf(it)
		byKey[k] = &acc{item: it, score: 1.0 / (rrfK + float64(i+1))}
	}
	for i, it := range vis {
		k := keyOf(it)
		add := 1.15 / (rrfK + float64(i+1))
		if ex, ok := byKey[k]; ok {
			ex.score += add
			if len(ex.item.Media) == 0 && len(it.Media) > 0 {
				ex.item.Media = it.Media
			}
		} else {
			byKey[k] = &acc{item: it, score: add}
		}
	}
	list := make([]*acc, 0, len(byKey))
	for _, a := range byKey {
		list = append(list, a)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].item.ID < list[j].item.ID
	})
	lim := int(topK)
	if lim > 0 && len(list) > lim {
		list = list[:lim]
	}
	out := make([]biz.EvalMemoryItem, len(list))
	for i, a := range list {
		out[i] = a.item
		out[i].Score = a.score
	}
	return out
}

func evalCosineFloat32(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na <= 0 || nb <= 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
