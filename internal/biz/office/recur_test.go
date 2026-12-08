package office

import (
	"context"
	"strings"
	"testing"
	"time"
)

func recurEv(start time.Time, rule, ex string) *Event {
	return &Event{ID: "ev_r", UserID: "u", Title: "站会", StartAt: start, EndAt: start.Add(30 * time.Minute),
		Timezone: "Asia/Shanghai", RRule: rule, ExDates: ex, Kind: KindPlan, Status: StatusTodo}
}

func days(ts []time.Time) string {
	loc := locOrUTC("Asia/Shanghai")
	var out []string
	for _, t := range ts {
		out = append(out, t.In(loc).Format("01-02 15:04"))
	}
	return strings.Join(out, ",")
}

func TestRecurRules(t *testing.T) {
	loc := locOrUTC("Asia/Shanghai")
	mon := time.Date(2026, 11, 16, 9, 0, 0, 0, loc) // 周一
	from, to := mon.Add(-time.Hour), mon.AddDate(0, 0, 14)
	cases := []struct {
		rule, ex, want string
	}{
		{"FREQ=DAILY;COUNT=3", "", "11-16 09:00,11-17 09:00,11-18 09:00"},
		{"FREQ=DAILY;INTERVAL=5", "", "11-16 09:00,11-21 09:00,11-26 09:00"},
		{"FREQ=WEEKLY;BYDAY=MO,WE,FR;UNTIL=20261120", "", "11-16 09:00,11-18 09:00,11-20 09:00"},
		{"FREQ=WEEKLY;BYDAY=FR,MO", "2026-11-20", "11-16 09:00,11-23 09:00,11-27 09:00"},
		{"FREQ=WEEKLY", "", "11-16 09:00,11-23 09:00"},
	}
	for _, c := range cases {
		if got := days(recurStarts(recurEv(mon, c.rule, c.ex), from, to)); got != c.want {
			t.Errorf("%s ex=%s: got %s want %s", c.rule, c.ex, got, c.want)
		}
	}
	// 每月 31 号：没有 31 号的月份跳过（不挪到下月初）
	jan31 := time.Date(2026, 1, 31, 9, 0, 0, 0, loc)
	got := days(recurStarts(recurEv(jan31, "FREQ=MONTHLY;COUNT=3", ""), jan31.Add(-time.Hour), jan31.AddDate(1, 0, 0)))
	if got != "01-31 09:00,03-31 09:00,05-31 09:00" {
		t.Errorf("monthly 31st: %s", got)
	}
	for _, bad := range []string{"FREQ=HOURLY", "FREQ=DAILY;BYDAY=MO", "FREQ=WEEKLY;BYDAY=XX", "FREQ=DAILY;INTERVAL=0", "FOO=1"} {
		if ValidRRule(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
	if !ValidRRule("") || !ValidRRule("RRULE:FREQ=YEARLY") {
		t.Error("empty / prefixed rule should be valid")
	}
}

// TestScheduleRecurringExpandAndSearch 范围查询展开重复系列（标 RecurrenceDay），坏规则 400，搜索走仓储。
func TestScheduleRecurringExpandAndSearch(t *testing.T) {
	repo := newFakeEventRepo()
	uc := NewScheduleUsecase(repo)
	ctx := context.Background()
	loc := locOrUTC("Asia/Shanghai")
	start := time.Date(2026, 11, 16, 9, 0, 0, 0, loc)
	if _, err := uc.CreateEvent(ctx, &Event{UserID: "u", Title: "坏规则", StartAt: start, EndAt: start.Add(time.Hour), RRule: "FREQ=HOURLY"}); err != ErrInvalidRRule {
		t.Fatalf("bad rule: %v", err)
	}
	ev, err := uc.CreateEvent(ctx, &Event{UserID: "u", Title: "站会", Location: "3 楼", StartAt: start, EndAt: start.Add(15 * time.Minute),
		Timezone: "Asia/Shanghai", RRule: "FREQ=DAILY;COUNT=5"})
	if err != nil {
		t.Fatal(err)
	}
	// 同时存在普通计划不影响系列展开；避开系列时段，冲突策略由专门用例覆盖。
	if _, err := uc.CreateEvent(ctx, &Event{UserID: "u", Title: "普通计划", StartAt: start.Add(time.Hour), EndAt: start.Add(2 * time.Hour)}); err != nil {
		t.Fatalf("plain plan alongside recurring: %v", err)
	}
	rows, err := uc.ListEventsRange(ctx, "u", start.AddDate(0, 0, 1), start.AddDate(0, 0, 3))
	if err != nil {
		t.Fatal(err)
	}
	var occ []string
	for _, r := range rows {
		if r.ID == ev.ID {
			occ = append(occ, r.RecurrenceDay)
		}
	}
	if strings.Join(occ, ",") != "2026-11-17,2026-11-18" {
		t.Fatalf("occurrences: %v", occ)
	}
	// 跳过一天
	ex := "2026-11-17"
	if _, err := uc.UpdateEvent(ctx, "u", &Event{ID: ev.ID}, EventPatch{ExDates: &ex}); err != nil {
		t.Fatal(err)
	}
	rows, _ = uc.ListEventsRange(ctx, "u", start.AddDate(0, 0, 1), start.AddDate(0, 0, 3))
	n := 0
	for _, r := range rows {
		if r.ID == ev.ID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("exdate not applied: %d", n)
	}
	if hits, _ := uc.SearchEvents(ctx, "u", "3 楼", 0); len(hits) != 1 {
		t.Fatalf("search by location: %d", len(hits))
	}
}

func TestNextRecurReminder(t *testing.T) {
	loc := locOrUTC("Asia/Shanghai")
	start := time.Date(2026, 11, 16, 9, 0, 0, 0, loc)
	ev := recurEv(start, "FREQ=DAILY", "")
	ev.ReminderMinutes = 15
	now := time.Date(2026, 11, 18, 8, 50, 0, 0, loc) // 18 号 9 点那次提前 15 分钟已到
	got := nextRecurReminder(ev, now)
	if !got.Equal(time.Date(2026, 11, 18, 9, 0, 0, 0, loc)) {
		t.Fatalf("next reminder: %v", got)
	}
	ev.RemindedAt = &got
	if again := nextRecurReminder(ev, now); !again.IsZero() {
		t.Fatalf("should not remind twice: %v", again)
	}
	if early := nextRecurReminder(ev, time.Date(2026, 11, 19, 8, 0, 0, 0, loc)); !early.IsZero() {
		t.Fatalf("too early for 19th: %v", early)
	}
}

func recurTestLocation(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestOccurrenceEndAllDayDST(t *testing.T) {
	loc := recurTestLocation(t)
	cases := []struct {
		name, source, occurrence, end string
		days                          int
		hours                         time.Duration
	}{
		{"spring", "2026-03-01", "2026-03-08", "2026-03-09", 1, 23},
		{"fall", "2026-10-25", "2026-11-01", "2026-11-02", 1, 25},
		{"spring-source", "2026-03-08", "2026-03-09", "2026-03-10", 1, 24},
		{"fall-source", "2026-11-01", "2026-11-02", "2026-11-03", 1, 24},
		{"spring-multi-day", "2026-03-01", "2026-03-07", "2026-03-09", 2, 47},
		{"fall-multi-day", "2026-10-25", "2026-10-31", "2026-11-02", 2, 49},
		{"spring-multi-day-source", "2026-03-07", "2026-03-14", "2026-03-16", 2, 48},
		{"spring-month-source", "2026-03-01", "2026-05-01", "2026-06-01", 31, 31 * 24},
		{"fall-multi-day-source", "2026-10-31", "2026-11-07", "2026-11-09", 2, 48},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			source, _ := time.ParseInLocation("2006-01-02", c.source, loc)
			start, _ := time.ParseInLocation("2006-01-02", c.occurrence, loc)
			want, _ := time.ParseInLocation("2006-01-02", c.end, loc)
			ev := &Event{StartAt: source.UTC(), EndAt: source.AddDate(0, 0, c.days).UTC(), AllDay: true, Timezone: loc.String()}
			got := OccurrenceEnd(ev, start.UTC())
			if !got.Equal(want) || got.Sub(start) != c.hours*time.Hour {
				t.Fatalf("end = %v (%v), want %v (%v)", got, got.Sub(start), want, c.hours*time.Hour)
			}
		})
	}
}

func TestOccurrenceEndTimedKeepsDuration(t *testing.T) {
	loc := recurTestLocation(t)
	for _, month := range []time.Month{time.March, time.November} {
		start := time.Date(2026, month, 1, 9, 0, 0, 0, loc)
		ev := &Event{StartAt: start, EndAt: start.Add(24 * time.Hour), Timezone: loc.String()}
		for day := 1; day <= 9; day++ {
			st := time.Date(2026, month, day, 9, 0, 0, 0, loc)
			if got := OccurrenceEnd(ev, st); got.Sub(st) != 24*time.Hour {
				t.Fatalf("timed duration changed at %v: %v", st, got)
			}
		}
	}
}

func TestRecurAllDayDSTWindowOverlap(t *testing.T) {
	loc := recurTestLocation(t)
	cases := []struct {
		name, source, from, to, want string
	}{
		{"spring-no-spill", "2026-03-01", "2026-03-09 00:15", "2026-03-09 00:45", ""},
		{"spring-end-exclusive", "2026-03-01", "2026-03-09 00:00", "2026-03-09 00:01", ""},
		{"fall-last-hour", "2026-10-25", "2026-11-01 23:15", "2026-11-01 23:45", "2026-11-01"},
		{"fall-end-exclusive", "2026-10-25", "2026-11-02 00:00", "2026-11-02 00:01", ""},
		{"start-exclusive", "2026-03-01", "2026-03-07 23:00", "2026-03-08 00:00", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			source, _ := time.ParseInLocation("2006-01-02", c.source, loc)
			from, _ := time.ParseInLocation("2006-01-02 15:04", c.from, loc)
			to, _ := time.ParseInLocation("2006-01-02 15:04", c.to, loc)
			ev := &Event{ID: "all-day", StartAt: source.UTC(), EndAt: source.AddDate(0, 0, 1).UTC(),
				Timezone: loc.String(), AllDay: true, RRule: "FREQ=WEEKLY;COUNT=2"}
			rows := ExpandRecurring([]*Event{ev}, from, to)
			if c.want == "" {
				if len(rows) != 0 {
					t.Fatalf("unexpected intersection: %+v", rows)
				}
				return
			}
			if len(rows) != 1 || rows[0].RecurrenceDay != c.want {
				t.Fatalf("missing intersection %s: %+v", c.want, rows)
			}
			wantEnd := rows[0].StartAt.In(loc).AddDate(0, 0, 1)
			if !rows[0].EndAt.Equal(wantEnd) || rows[0].EndAt.Location() != time.UTC {
				t.Fatalf("expanded end = %v, want %v in UTC", rows[0].EndAt, wantEnd)
			}
			if !ev.StartAt.Equal(source) || ev.RecurrenceDay != "" {
				t.Fatal("expansion must not mutate the series")
			}
		})
	}
}

func TestICalExportsRecurrence(t *testing.T) {
	loc := locOrUTC("Asia/Shanghai")
	start := time.Date(2026, 11, 16, 9, 0, 0, 0, loc)
	ev := recurEv(start, "FREQ=WEEKLY;BYDAY=MO;COUNT=3", "2026-11-23")
	repo := newFakeEventRepo()
	repo.byID[ev.ID] = ev
	uc := NewICalUsecase(newFakeTokenRepo(), repo)
	_, token, err := uc.CreateToken(context.Background(), ev.UserID, "recurrence")
	if err != nil {
		t.Fatal(err)
	}
	feed, err := uc.RenderFeed(context.Background(), token, start)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(feed, "BEGIN:VEVENT") != 2 || strings.Contains(feed, "RRULE:") || strings.Contains(feed, "EXDATE") {
		t.Fatalf("feed must expand COUNT/EXDATES: %s", feed)
	}
	for _, want := range []string{"UID:ev_r-2026-11-16@aranea", "UID:ev_r-2026-11-30@aranea", "DTSTART:20261130T010000Z"} {
		if !strings.Contains(feed, want) {
			t.Fatalf("feed missing %s: %s", want, feed)
		}
	}
	if strings.Contains(feed, "20261123") || strings.Contains(feed, "UID:ev_r@aranea") {
		t.Fatalf("excluded occurrence/series UID leaked: %s", feed)
	}
}

func TestICalRecurringNineAMAcrossDST(t *testing.T) {
	loc := recurTestLocation(t)
	for _, c := range []struct {
		name       string
		month      time.Month
		day        int
		beforeUTC  string
		afterUTC   string
		beforeDate string
		afterDate  string
	}{
		{"spring", time.March, 7, "20260307T140000Z", "20260308T130000Z", "2026-03-07", "2026-03-08"},
		{"fall", time.October, 31, "20261031T130000Z", "20261101T140000Z", "2026-10-31", "2026-11-01"},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Date(2026, c.month, c.day, 9, 0, 0, 0, loc)
			ev := recurEv(start, "FREQ=DAILY;COUNT=2", "")
			ev.Timezone = loc.String()
			repo := newFakeEventRepo()
			repo.byID[ev.ID] = ev
			uc := NewICalUsecase(newFakeTokenRepo(), repo)
			_, token, err := uc.CreateToken(context.Background(), ev.UserID, "DST")
			if err != nil {
				t.Fatal(err)
			}
			feed, err := uc.RenderFeed(context.Background(), token, start)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"DTSTART:" + c.beforeUTC, "DTSTART:" + c.afterUTC,
				"UID:ev_r-" + c.beforeDate + "@aranea", "UID:ev_r-" + c.afterDate + "@aranea"} {
				if !strings.Contains(feed, want) {
					t.Fatalf("feed missing %s: %s", want, feed)
				}
			}
			if strings.Count(feed, "BEGIN:VEVENT") != 2 || strings.Contains(feed, "RRULE") || strings.Contains(feed, "VTIMEZONE") {
				t.Fatalf("want two independent UTC occurrences: %s", feed)
			}
		})
	}
}

func TestICalOverrideKeepsOriginalUID(t *testing.T) {
	loc := recurTestLocation(t)
	start := time.Date(2026, 3, 7, 9, 0, 0, 0, loc)
	ev := recurEv(start, "FREQ=DAILY;COUNT=2", "")
	ev.Timezone = loc.String()
	repo := newFakeEventRepo()
	repo.byID[ev.ID] = ev
	uc := NewICalUsecase(newFakeTokenRepo(), repo)
	_, token, err := uc.CreateToken(context.Background(), ev.UserID, "override")
	if err != nil {
		t.Fatal(err)
	}
	original, err := uc.RenderFeed(context.Background(), token, start)
	if err != nil {
		t.Fatal(err)
	}
	uid := "UID:ev_r-2026-03-08@aranea\r\n"
	if strings.Count(original, uid) != 1 {
		t.Fatalf("missing original occurrence UID: %s", original)
	}
	// 原来的 3/8 09:00 改到 3/10 11:00；仓储 ID 与开始日期都改变。
	ev.ExDates = "2026-03-08"
	moved := time.Date(2026, 3, 10, 11, 0, 0, 0, loc)
	override := &Event{ID: "ev_detached", SeriesID: ev.ID, RecurrenceDay: "2026-03-08", UserID: ev.UserID,
		Title: "改期", Timezone: ev.Timezone, StartAt: moved, EndAt: moved.Add(time.Hour), Kind: KindPlan}
	repo.byID[override.ID] = override
	feed, err := uc.RenderFeed(context.Background(), token, start)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(feed, uid) != 1 || strings.Count(feed, "BEGIN:VEVENT") != 2 {
		t.Fatalf("override must replace the original identity exactly once: %s", feed)
	}
	for _, gone := range []string{"UID:ev_detached", "UID:ev_r-2026-03-10", "DTSTART:20260308T130000Z"} {
		if strings.Contains(feed, gone) {
			t.Fatalf("stale/duplicate occurrence %s: %s", gone, feed)
		}
	}
	if !strings.Contains(feed, "DTSTART:20260310T150000Z") {
		t.Fatalf("missing rescheduled time: %s", feed)
	}
}
