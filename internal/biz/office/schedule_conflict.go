package office

import (
	"context"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
)

const (
	// Exceeding a limit rejects the write instead of truncating conflict checks.
	conflictMaxYears     = 4000
	conflictMaxInstances = 1_000_000
	conflictTZGuardYears = 400
)

func conflictTooComplex() error {
	return apierror.BadRequest(DomainOffice, "重复日程冲突校验超出安全范围，请选择重复结束日期或缩短重复范围")
}

// Requires all owned rows under the calendar lock; infinite tails assume current IANA/POSIX periodicity.
func CheckEventConflicts(ctx context.Context, candidate *Event, existing []*Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if candidate == nil {
		return ErrInvalidTimeRange
	}
	if !conflictOccupiesTime(candidate) {
		return nil
	}
	a, err := newConflictEvent(candidate)
	if err != nil {
		return err
	}
	for _, ev := range existing {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !conflictOccupiesTime(ev) || ev.UserID != candidate.UserID ||
			(candidate.ID != "" && ev.ID == candidate.ID) {
			continue
		}
		// Skip legacy/corrupt non-recurring rows whose stored timestamps are zero or inverted
		// so they do not permanently block new calendar event creation.
		if strings.TrimSpace(ev.RRule) == "" && (ev.StartAt.IsZero() || ev.EndAt.IsZero() || !ev.EndAt.After(ev.StartAt)) {
			continue
		}
		b, err := newConflictEvent(ev)
		if err != nil {
			return err // Bad stored rules must not silently disappear from checking.
		}
		budget := conflictMaxInstances
		if err := checkConflictPair(ctx, a, b, &budget); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func checkSelfConflict(ctx context.Context, c *conflictEvent) error {
	if !c.recurring {
		return nil
	}
	budget := conflictMaxInstances
	from := c.ev.StartAt.UTC().Add(-48 * time.Hour)
	var to time.Time
	if c.finite() {
		var err error
		to, err = c.finiteBound(ctx, &budget, time.Time{})
		if err != nil {
			return err
		}
	} else {
		period, ok := conflictCycleYears(c.rule, c.rule)
		if !ok {
			return conflictTooComplex()
		}
		anchor := c.ev.StartAt
		for _, day := range strings.Split(c.ev.ExDates, ",") {
			date, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(day), locOrUTC(c.ev.Timezone))
			if err == nil && date.After(anchor) {
				anchor = date
			}
		}
		to = time.Date(anchor.UTC().Year()+1+conflictTZGuardYears+period, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if to.IsZero() || !from.Before(to) {
		return nil
	}
	if to.Year() > 9999 || to.After(from.AddDate(conflictMaxYears, 0, 0)) {
		return conflictTooComplex()
	}
	for from.Before(to) {
		next := time.Date(from.Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
		if to.Before(next) {
			next = to
		}
		rows, err := conflictExpand(ctx, c, from, next, &budget)
		if err != nil {
			return err
		}
		var end time.Time
		for _, row := range rows {
			if end.After(row.StartAt) {
				return ErrEventConflict
			}
			end = row.EndAt
		}
		from = next
	}
	return nil
}

func conflictOccupiesTime(ev *Event) bool {
	return ev != nil && (ev.Kind == "" || ev.Kind == KindPlan) &&
		ev.Status != StatusCancelled && !ev.AllDay
}

type conflictEvent struct {
	ev        *Event
	rule      recurRule
	recurring bool
	boundSet  bool
	bound     time.Time // Latest possible end; zero means an empty finite series.
}

func newConflictEvent(ev *Event) (*conflictEvent, error) {
	if ev.StartAt.IsZero() || ev.EndAt.IsZero() || !ev.EndAt.After(ev.StartAt) {
		return nil, ErrInvalidTimeRange
	}
	c := &conflictEvent{ev: ev, recurring: strings.TrimSpace(ev.RRule) != ""}
	if !c.recurring {
		return c, nil
	}
	r, ok := parseRecur(ev.RRule)
	if !ok {
		return nil, ErrInvalidRRule
	}
	c.rule = r
	// Timed recurrence uses time.Duration. Do not let Sub's saturation silently
	// shorten centuries-long events, or use dates outside the RRULE date domain.
	if ev.StartAt.Year() < 1 || ev.EndAt.Year() > 9999 ||
		!OccurrenceEnd(ev, ev.StartAt).Equal(ev.EndAt) {
		return nil, conflictTooComplex()
	}
	return c, nil
}

func (c *conflictEvent) finite() bool {
	return c.rule.count > 0 || c.rule.until != ""
}

func checkConflictPair(ctx context.Context, a, b *conflictEvent, budget *int) error {
	if !a.recurring && !b.recurring {
		if a.ev.StartAt.Before(b.ev.EndAt) && b.ev.StartAt.Before(a.ev.EndAt) {
			return ErrEventConflict
		}
		return nil
	}
	if !a.recurring {
		return checkConflictWindows(ctx, a, b, a.ev.StartAt, a.ev.EndAt, budget)
	}
	if !b.recurring {
		return checkConflictWindows(ctx, a, b, b.ev.StartAt, b.ev.EndAt, budget)
	}

	from := a.ev.StartAt
	if b.ev.StartAt.After(from) {
		from = b.ev.StartAt
	}
	// time.Date can choose the earlier side of an ambiguous local DTSTART.
	// IANA offset changes are within this margin; normal DTSTARTs need none.
	from = from.UTC().Add(-48 * time.Hour)
	var to time.Time
	if a.finite() || b.finite() {
		// Establish cheap UNTIL bounds first. A huge COUNT on the other row
		// need not be exhausted if this pair can only intersect before tomorrow.
		for _, c := range []*conflictEvent{a, b} {
			if c.rule.until != "" {
				d, _ := time.ParseInLocation("20060102", c.rule.until, locOrUTC(c.ev.Timezone))
				bound := OccurrenceEnd(c.ev, d.AddDate(0, 0, 1))
				if to.IsZero() || bound.Before(to) {
					to = bound
				}
			}
		}
		counted := []*conflictEvent{a, b}
		if conflictCountCost(b) < conflictCountCost(a) {
			counted[0], counted[1] = b, a
		}
		for _, c := range counted {
			if c.rule.count == 0 {
				continue
			}
			bound, err := c.finiteBound(ctx, budget, to)
			if err != nil {
				return err
			}
			if bound.IsZero() {
				return nil
			}
			if to.IsZero() || bound.Before(to) {
				to = bound
			}
		}
	} else {
		period, ok := conflictCycleYears(a.rule, b.rule)
		if !ok {
			return conflictTooComplex()
		}
		anchor := from
		for _, c := range []*conflictEvent{a, b} {
			if c.ev.StartAt.After(anchor) {
				anchor = c.ev.StartAt
			}
			loc := locOrUTC(c.ev.Timezone)
			for _, day := range strings.Split(c.ev.ExDates, ",") {
				if err := ctx.Err(); err != nil {
					return err
				}
				d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(day), loc)
				if err == nil && d.AddDate(0, 0, 1).After(anchor) {
					anchor = d.AddDate(0, 0, 1)
				}
			}
		}
		// A whole 400-year guard also exceeds every representable timed event
		// duration, so excluded/startup occurrences cannot survive into the tail.
		to = time.Date(anchor.UTC().Year()+1+conflictTZGuardYears+period, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return checkConflictWindows(ctx, a, b, from, to, budget)
}

// Order bound discovery cheaply; this is only a heuristic, not a proof bound.
func conflictCountCost(c *conflictEvent) int64 {
	unit := int64(1)
	switch c.rule.freq {
	case "WEEKLY":
		unit = 7
	case "MONTHLY":
		unit = 31
	case "YEARLY":
		unit = 366
	}
	return int64(c.rule.count) * int64(c.rule.interval) * unit
}

// finiteBound does not let EXDATE extend COUNT: count skipped starts as RFC does.
// Discover COUNT's exact last start using the shared expander, not another RRULE
// iterator. A nonzero peerEnd is an already proven end of the OTHER series;
// stopping there is sufficient for this pair, but is not cached as this row's end.
func (c *conflictEvent) finiteBound(ctx context.Context, budget *int, peerEnd time.Time) (time.Time, error) {
	if c.boundSet {
		return c.bound, nil
	}
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	var until time.Time
	if c.rule.until != "" {
		d, err := time.ParseInLocation("20060102", c.rule.until, locOrUTC(c.ev.Timezone))
		if err != nil {
			return time.Time{}, ErrInvalidRRule
		}
		until = d.AddDate(0, 0, 1)
	}
	if c.rule.count == 0 {
		c.bound = OccurrenceEnd(c.ev, until)
		c.boundSet = true
		return c.bound, nil
	}
	to := c.ev.StartAt.UTC().AddDate(conflictMaxYears, 0, 0)
	if to.Year() > 9999 {
		to = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	untilEnds := !until.IsZero() && !until.After(to)
	if untilEnds {
		to = until
	}
	peerEnds := !peerEnd.IsZero() && peerEnd.Before(to)
	if peerEnds {
		to = peerEnd
		untilEnds = false
	}
	copyEvent := *c.ev
	copyEvent.ExDates = ""
	rows := ExpandRecurring([]*Event{&copyEvent}, c.ev.StartAt.Add(-48*time.Hour), to)
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	*budget -= len(rows)
	if *budget < 0 || (len(rows) < c.rule.count && !untilEnds && !peerEnds) {
		return time.Time{}, conflictTooComplex()
	}
	if peerEnds && len(rows) < c.rule.count {
		return peerEnd, nil
	}
	if len(rows) > 0 {
		c.bound = rows[len(rows)-1].EndAt
	}
	c.boundSet = true
	return c.bound, nil
}

func conflictGCD(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// A tighter equivalent of 400*lcm(intervalA, intervalB): first cancel the
// INTERVAL factors already dividing the number of that frequency in 400 years.
func conflictCycleYears(a, b recurRule) (int, bool) {
	blocks := 1
	for _, r := range []recurRule{a, b} {
		units := 400
		switch r.freq {
		case "DAILY":
			units = 146097
		case "WEEKLY":
			units = 20871
		case "MONTHLY":
			units = 4800
		}
		factor := r.interval / conflictGCD(r.interval, units)
		factor /= conflictGCD(blocks, factor)
		if blocks > conflictMaxYears/400/factor {
			return 0, false
		}
		blocks *= factor
	}
	return 400 * blocks, true
}

func checkConflictWindows(ctx context.Context, a, b *conflictEvent, from, to time.Time, budget *int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !from.Before(to) {
		return nil
	}
	if from.Year() < 1 || to.Year() > 9999 || to.After(from.AddDate(conflictMaxYears, 0, 0)) {
		return conflictTooComplex()
	}
	for from.Before(to) {
		if err := ctx.Err(); err != nil {
			return err
		}
		next := time.Date(from.UTC().Year()+1, 1, 1, 0, 0, 0, 0, time.UTC)
		if to.Before(next) {
			next = to
		}
		left, err := conflictExpand(ctx, a, from, next, budget)
		if err != nil {
			return err
		}
		if len(left) != 0 {
			right, err := conflictExpand(ctx, b, from, next, budget)
			if err != nil {
				return err
			}
			for i, j := 0, 0; i < len(left) && j < len(right); {
				if err := ctx.Err(); err != nil {
					return err
				}
				x, y := left[i], right[j]
				if !x.EndAt.After(y.StartAt) {
					i++
				} else if !y.EndAt.After(x.StartAt) {
					j++
				} else {
					return ErrEventConflict
				}
			}
		}
		from = next
	}
	return ctx.Err()
}

func conflictExpand(ctx context.Context, c *conflictEvent, from, to time.Time, budget *int) ([]*Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if *budget <= 0 {
		return nil, conflictTooComplex()
	}
	if !c.recurring {
		if c.ev.StartAt.Before(to) && c.ev.EndAt.After(from) {
			*budget--
			return []*Event{c.ev}, nil
		}
		return nil, nil
	}
	// COUNT must count from DTSTART. Bound that non-seekable prefix too; a
	// far-future one-off against an unbounded, seekable rule is NOT restricted
	// to the first 4000 years of that series.
	if c.rule.count > 0 && to.After(c.ev.StartAt.AddDate(conflictMaxYears, 0, 0)) {
		bound, err := c.finiteBound(ctx, budget, time.Time{})
		if err != nil {
			return nil, err
		}
		if bound.IsZero() || !bound.After(from) {
			return nil, nil
		}
	}
	// BYDAY is parsed by the shared parser, which currently accepts repeated
	// weekdays. Bound allocation BEFORE expansion even for a pathological list.
	if c.rule.count == 0 && len(c.rule.byDay) > 0 {
		days := calendarDaysBetween(from.Add(-c.ev.EndAt.Sub(c.ev.StartAt)).UTC(), to.UTC()) + 4
		weeks := days/(7*c.rule.interval) + 4
		if weeks > conflictMaxInstances/len(c.rule.byDay) {
			return nil, conflictTooComplex()
		}
	}
	rows := ExpandRecurring([]*Event{c.ev}, from, to)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	*budget -= len(rows)
	if *budget < 0 {
		return nil, conflictTooComplex()
	}
	return rows, nil
}
