package fleet

import (
	"context"
	"strings"

	"aranea-agents/pkg/apierror"
)

// codingReviewDiff exposes a snapshot only when both reads agree. The diff remains
// available during an active run or when the worktree cannot provide review evidence.
func (u *Usecase) codingReviewDiff(ctx context.Context, w Workspace, base string) (DiffResult, error) {
	before, _ := u.codingEvidence(ctx, w.CodingTaskID, w.ProjectID, false)
	diff, err := gitDiff(ctx, w.Path, base)
	if err != nil || before == "" {
		return diff, err
	}
	if after, err := u.codingEvidence(ctx, w.CodingTaskID, w.ProjectID, false); err == nil && before == after {
		diff.EvidenceID = after
	}
	return diff, nil
}

func (u *Usecase) reanchorReviewNote(ctx context.Context, workspace Workspace, note Note, expected string) (Note, error) {
	if workspace.CodingTaskID == "" || expected == "" {
		return Note{}, apierror.BadRequest(domain, "current review evidence is required")
	}
	diff, err := u.codingReviewDiff(ctx, workspace, workspace.BaseRef)
	if err != nil {
		return Note{}, err
	}
	if diff.EvidenceID != expected {
		return Note{}, apierror.Conflict(domain, "工作树已变化，请刷新 Diff 后再定位批注")
	}
	if note.EvidenceID == expected {
		return note, nil
	}
	path, line, ok := findReviewAnchor(diff, note)
	if !ok {
		return Note{}, apierror.Conflict(domain, "当前 Diff 没有唯一对应位置，原批注已保留")
	}
	note.Path, note.Line, note.EvidenceID = path, line, expected
	note.UsedInReview = note.UsedInReview || note.SentAt != ""
	note.SentAt = ""
	return note, putDoc(ctx, u.store, kindNote, note.ID, note)
}

func findReviewAnchor(diff DiffResult, note Note) (string, int, bool) {
	if strings.TrimSpace(note.LineText) == "" {
		return "", 0, false
	}
	var path string
	var number int
	for _, file := range diff.Files {
		if file.Binary || file.Truncated || (file.Path != note.Path && file.OldPath != note.Path) {
			continue
		}
		for _, hunk := range file.Hunks {
			for _, line := range hunk.Lines {
				candidate := line.NewNo
				if note.Side == "old" {
					candidate = 0
					if line.Kind == "del" {
						candidate = line.OldNo
					}
				}
				if candidate == 0 || line.Text != note.LineText {
					continue
				}
				if number != 0 {
					return "", 0, false
				}
				path, number = file.Path, candidate
			}
		}
	}
	return path, number, number > 0
}
