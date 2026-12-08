package office

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type ScheduleUsecase struct {
	events EventRepo
}

func NewScheduleUsecase(events EventRepo) *ScheduleUsecase {
	return &ScheduleUsecase{events: events}
}

func validateWindow(title string, start, end time.Time) error {
	if strings.TrimSpace(title) == "" {
		return ErrTitleRequired
	}
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return ErrInvalidTimeRange
	}
	return nil
}

func normalizeEvent(ev *Event) {
	ev.Title = strings.TrimSpace(ev.Title)
	ev.Location = strings.TrimSpace(ev.Location)
	ev.URL = strings.TrimSpace(ev.URL)
	ev.Color = strings.TrimSpace(ev.Color)
	ev.RRule = strings.TrimSpace(ev.RRule)
	ev.ExDates = strings.TrimSpace(ev.ExDates)
	if ev.Timezone == "" {
		ev.Timezone = DefaultTimezone
	}
	if ev.ReminderMinutes < 0 {
		ev.ReminderMinutes = 0
	}
	if ev.Kind == "" {
		ev.Kind = KindPlan
	}
	if ev.Status == "" {
		ev.Status = StatusTodo
	}
	// 工作记录是事后留痕，不参与重复展开。
	if ev.Kind == KindLog {
		ev.RRule = ""
		ev.ExDates = ""
	}
}

func validateKindStatus(ev *Event) error {
	if !ValidKind(ev.Kind) {
		return ErrInvalidKind
	}
	if !ValidStatus(ev.Status) {
		return ErrInvalidStatus
	}
	if !ValidRRule(ev.RRule) {
		return ErrInvalidRRule
	}
	return nil
}

func occupiesTime(ev *Event) bool {
	return ev.Kind == KindPlan && ev.Status != StatusCancelled && !ev.AllDay
}

func (u *ScheduleUsecase) checkConflict(ctx context.Context, ev *Event) error {
	if !occupiesTime(ev) {
		return nil
	}
	candidate, err := newConflictEvent(ev)
	if err != nil {
		return err
	}
	if err := checkSelfConflict(ctx, candidate); err != nil {
		return err
	}
	rows, err := u.events.ListCalendarEvents(ctx, ev.UserID)
	if err != nil {
		return err
	}
	return CheckEventConflicts(ctx, ev, rows)
}

func (u *ScheduleUsecase) CreateEvent(ctx context.Context, ev *Event) (*Event, error) {
	normalizeEvent(ev)
	if err := validateWindow(ev.Title, ev.StartAt, ev.EndAt); err != nil {
		return nil, err
	}
	if err := validateKindStatus(ev); err != nil {
		return nil, err
	}
	ev.ID = "ev_" + uuid.NewString()
	if ev.Source == "" {
		ev.Source = SourceManual
	}
	err := u.events.WithCalendarTx(ctx, ev.UserID, func(txCtx context.Context) error {
		if err := u.checkConflict(txCtx, ev); err != nil {
			return err
		}
		return u.events.CreateEvent(txCtx, ev)
	})
	if err != nil {
		return nil, err
	}
	return ev, nil
}

func applyEventPatch(cur, patch *Event, extra EventPatch) (bool, error) {
	occupiedBefore := occupiesTime(cur)
	if strings.TrimSpace(patch.Title) != "" {
		cur.Title = strings.TrimSpace(patch.Title)
	}
	if extra.Note != nil {
		cur.Note = *extra.Note
	} else if patch.Note != "" {
		cur.Note = patch.Note
	}
	timeChanged := false
	if !patch.StartAt.IsZero() && !patch.StartAt.Equal(cur.StartAt) {
		cur.StartAt = patch.StartAt
		timeChanged = true
	}
	if !patch.EndAt.IsZero() && !patch.EndAt.Equal(cur.EndAt) {
		cur.EndAt = patch.EndAt
		timeChanged = true
	}
	if patch.Timezone != "" && patch.Timezone != cur.Timezone {
		timeChanged = timeChanged || cur.RRule != ""
		cur.Timezone = patch.Timezone
	}
	reminderChanged := false
	if extra.ReminderMinutes != nil {
		minutes := max(0, *extra.ReminderMinutes)
		reminderChanged = minutes != cur.ReminderMinutes
		cur.ReminderMinutes = minutes
	}
	if extra.Kind != nil {
		cur.Kind = *extra.Kind
	}
	if extra.Status != nil {
		cur.Status = *extra.Status
	}
	if extra.AllDay != nil && cur.AllDay != *extra.AllDay {
		cur.AllDay = *extra.AllDay
		timeChanged = true
	}
	if extra.Outcome != nil {
		cur.Outcome = *extra.Outcome
	}
	for _, f := range []struct {
		dst *string
		src *string
	}{{&cur.Location, extra.Location}, {&cur.URL, extra.URL}, {&cur.Color, extra.Color}} {
		if f.src != nil {
			*f.dst = strings.TrimSpace(*f.src)
		}
	}
	if extra.ExDates != nil && strings.TrimSpace(*extra.ExDates) != cur.ExDates {
		cur.ExDates = strings.TrimSpace(*extra.ExDates)
		timeChanged = true
	}
	if extra.RRule != nil && strings.TrimSpace(*extra.RRule) != cur.RRule {
		cur.RRule = strings.TrimSpace(*extra.RRule)
		timeChanged = true
	}
	normalizeEvent(cur)
	if err := validateKindStatus(cur); err != nil {
		return false, err
	}
	if err := validateWindow(cur.Title, cur.StartAt, cur.EndAt); err != nil {
		return false, err
	}
	if timeChanged || reminderChanged {
		cur.RemindedAt = nil
	}
	return timeChanged || (!occupiedBefore && occupiesTime(cur)), nil
}

func (u *ScheduleUsecase) UpdateEvent(ctx context.Context, userID string, patch *Event, extra EventPatch) (*Event, error) {
	var out *Event
	err := u.events.WithCalendarTx(ctx, userID, func(txCtx context.Context) error {
		cur, err := u.events.GetEvent(txCtx, patch.ID, userID)
		if err != nil {
			return err
		}
		check, err := applyEventPatch(cur, patch, extra)
		if err != nil {
			return err
		}
		if check {
			if err := u.checkConflict(txCtx, cur); err != nil {
				return err
			}
		}
		if err := u.events.UpdateEvent(txCtx, cur); err != nil {
			return err
		}
		out = cur
		return nil
	})
	return out, err
}

func (u *ScheduleUsecase) occurrence(ctx context.Context, userID, seriesID, day string) (*Event, *Event, error) {
	series, err := u.events.GetEvent(ctx, seriesID, userID)
	if err != nil {
		return nil, nil, err
	}
	if series.RRule == "" || series.SeriesID != "" {
		return nil, nil, ErrEventNotFound
	}
	date, err := time.ParseInLocation("2006-01-02", day, locOrUTC(series.Timezone))
	if err != nil || date.Format("2006-01-02") != day {
		return nil, nil, ErrInvalidTimeRange
	}
	original := *series
	original.ExDates = ""
	for _, ev := range ExpandRecurring([]*Event{&original}, date, date.AddDate(0, 0, 1)) {
		if ev.RecurrenceDay == day {
			return series, ev, nil
		}
	}
	return nil, nil, ErrEventNotFound
}

func skipOccurrence(exdates, day string) string {
	set := map[string]bool{day: true}
	for _, d := range strings.Split(exdates, ",") {
		if d = strings.TrimSpace(d); d != "" {
			set[d] = true
		}
	}
	days := make([]string, 0, len(set))
	for d := range set {
		days = append(days, d)
	}
	sort.Strings(days)
	return strings.Join(days, ",")
}

func (u *ScheduleUsecase) UpdateOccurrence(ctx context.Context, userID, seriesID, day string, patch *Event, extra EventPatch) (*Event, error) {
	var out *Event
	err := u.events.WithCalendarTx(ctx, userID, func(txCtx context.Context) error {
		series, original, err := u.occurrence(txCtx, userID, seriesID, day)
		if err != nil {
			return err
		}
		cur, err := u.events.GetOccurrence(txCtx, userID, seriesID, day)
		create := errors.Is(err, ErrEventNotFound)
		if err != nil && !create {
			return err
		}
		if create {
			cur = original
			cur.ID = "ev_" + uuid.NewString()
			cur.CreatedAt = time.Time{}
			if series.RemindedAt == nil || series.RemindedAt.Before(original.StartAt) {
				cur.RemindedAt = nil
			}
		}
		cur.SeriesID, cur.RecurrenceDay = seriesID, day
		cur.RRule, cur.ExDates = "", ""
		extra.RRule, extra.ExDates = nil, nil
		if _, err := applyEventPatch(cur, patch, extra); err != nil {
			return err
		}
		series.ExDates = skipOccurrence(series.ExDates, day)
		if err := u.events.UpdateEvent(txCtx, series); err != nil {
			return err
		}
		if err := u.checkConflict(txCtx, cur); err != nil {
			return err
		}
		if create {
			err = u.events.CreateEvent(txCtx, cur)
		} else {
			err = u.events.UpdateEvent(txCtx, cur)
		}
		if err == nil {
			out = cur
		}
		return err
	})
	return out, err
}

func (u *ScheduleUsecase) DeleteOccurrence(ctx context.Context, userID, seriesID, day string) error {
	return u.events.WithCalendarTx(ctx, userID, func(txCtx context.Context) error {
		series, _, err := u.occurrence(txCtx, userID, seriesID, day)
		if err != nil {
			return err
		}
		cur, err := u.events.GetOccurrence(txCtx, userID, seriesID, day)
		if err != nil && !errors.Is(err, ErrEventNotFound) {
			return err
		}
		if cur != nil {
			if err := u.events.DeleteEvent(txCtx, cur.ID, userID); err != nil {
				return err
			}
		}
		series.ExDates = skipOccurrence(series.ExDates, day)
		return u.events.UpdateEvent(txCtx, series)
	})
}

func (u *ScheduleUsecase) DeleteEvent(ctx context.Context, id, userID string) error {
	return u.events.WithCalendarTx(ctx, userID, func(txCtx context.Context) error {
		return u.events.DeleteEvent(txCtx, id, userID)
	})
}

func (u *ScheduleUsecase) GetEvent(ctx context.Context, id, userID string) (*Event, error) {
	return u.events.GetEvent(ctx, id, userID)
}

func (u *ScheduleUsecase) ListEventsRange(ctx context.Context, userID string, start, end time.Time) ([]*Event, error) {
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return nil, ErrInvalidTimeRange
	}
	rows, err := u.events.ListEventsRange(ctx, userID, start, end)
	if err != nil {
		return nil, err
	}
	return ExpandRecurring(rows, start, end), nil
}

func (u *ScheduleUsecase) SearchEvents(ctx context.Context, userID, keyword string, limit int) ([]*Event, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return []*Event{}, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len([]rune(keyword)) > 100 {
		keyword = string([]rune(keyword)[:100])
	}
	return u.events.SearchEvents(ctx, userID, keyword, limit)
}

func (u *ScheduleUsecase) ScheduleTask(ctx context.Context, workspaceID, userID, taskRef, taskTitle string, start, end time.Time, reminderMinutes int) (*Event, error) {
	if strings.TrimSpace(taskRef) == "" || strings.TrimSpace(taskTitle) == "" {
		return nil, ErrTitleRequired
	}
	return u.CreateEvent(ctx, &Event{
		WorkspaceID: workspaceID, UserID: userID, TaskRef: taskRef, TaskTitle: taskTitle,
		Title: "执行：" + taskTitle, StartAt: start, EndAt: end,
		ReminderMinutes: reminderMinutes, Source: SourceTaskSchedule,
	})
}

func (u *ScheduleUsecase) ListTaskEvents(ctx context.Context, userID, taskRef string) ([]*Event, error) {
	if strings.TrimSpace(taskRef) == "" {
		return nil, ErrTitleRequired
	}
	return u.events.ListTaskEvents(ctx, userID, taskRef)
}
