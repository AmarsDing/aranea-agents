package data

import (
	"context"
	"strings"
	"time"

	"aranea-agents/internal/biz"
)

// MediaCaptionCacheRepo persists SHA-256-keyed multimodal captions/OCR in
// memory_media_caption_cache (migration 20261346) so repeated attachments never
// incur duplicate VLM calls across restarts.
type MediaCaptionCacheRepo struct {
	data *Data
}

var _ biz.MediaCaptionCache = (*MediaCaptionCacheRepo)(nil)

// NewMediaCaptionCacheRepo returns a PG-backed MediaCaptionCache, or nil when d is nil.
func NewMediaCaptionCacheRepo(d *Data) *MediaCaptionCacheRepo {
	if d == nil {
		return nil
	}
	return &MediaCaptionCacheRepo{data: d}
}

func (r *MediaCaptionCacheRepo) GetMediaCaption(ctx context.Context, sha256Hex string) (biz.MediaCaptionResult, bool, error) {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return biz.MediaCaptionResult{}, false, nil
	}
	key := strings.ToLower(strings.TrimSpace(sha256Hex))
	if key == "" {
		return biz.MediaCaptionResult{}, false, nil
	}
	rows, err := r.data.RWDB().ReadDB(ctx).QueryContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`SELECT caption, ocr_text, model, version FROM memory_media_caption_cache WHERE sha256 = ?`),
		key,
	)
	if err != nil {
		return biz.MediaCaptionResult{}, false, entErrToBizErr(err, "MEMORY_MULTIMODAL")
	}
	defer rows.Close()
	if !rows.Next() {
		if rerr := rows.Err(); rerr != nil {
			return biz.MediaCaptionResult{}, false, entErrToBizErr(rerr, "MEMORY_MULTIMODAL")
		}
		return biz.MediaCaptionResult{}, false, nil
	}
	var out biz.MediaCaptionResult
	if err := rows.Scan(&out.Caption, &out.OCRText, &out.Model, &out.Version); err != nil {
		return biz.MediaCaptionResult{}, false, entErrToBizErr(err, "MEMORY_MULTIMODAL")
	}
	return out, true, nil
}

func (r *MediaCaptionCacheRepo) PutMediaCaption(ctx context.Context, sha256Hex string, res biz.MediaCaptionResult) error {
	if r == nil || r.data == nil || r.data.RWDB() == nil {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(sha256Hex))
	if key == "" {
		return nil
	}
	ver := res.Version
	if ver <= 0 {
		ver = 1
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := r.data.RWDB().WriteDB(ctx).ExecContext(ctx,
		r.data.Dialect().RenumberPlaceholders(`INSERT INTO memory_media_caption_cache (sha256, caption, ocr_text, model, version, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(sha256) DO UPDATE SET
  caption = excluded.caption,
  ocr_text = excluded.ocr_text,
  model = excluded.model,
  version = CASE WHEN excluded.version > memory_media_caption_cache.version THEN excluded.version ELSE memory_media_caption_cache.version END,
  updated_at = excluded.updated_at`),
		key, strings.TrimSpace(res.Caption), strings.TrimSpace(res.OCRText), strings.TrimSpace(res.Model), ver, now,
	)
	return entErrToBizErr(err, "MEMORY_MULTIMODAL")
}
