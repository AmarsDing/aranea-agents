package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

func loadDataset(path, format string) ([]conversation, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "locomo":
		return loadLoCoMo(path)
	case "simple", "":
		return loadSimple(path)
	default:
		return nil, fmt.Errorf("unknown -format %q (locomo | simple)", format)
	}
}

func loadSimple(path string) ([]conversation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []conversation
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	line := 0
	for sc.Scan() {
		line++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var row struct {
			ID       string `json:"id"`
			Sessions []struct {
				ID    string `json:"id"`
				Date  string `json:"date"`
				Turns []struct {
					ID      string `json:"id"`
					Speaker string `json:"speaker"`
					Text    string `json:"text"`
				} `json:"turns"`
			} `json:"sessions"`
			Questions []struct {
				Q        string   `json:"q"`
				Evidence []string `json:"evidence"`
				Category string   `json:"category"`
			} `json:"questions"`
		}
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		c := conversation{ID: row.ID}
		for _, s := range row.Sessions {
			d, _ := time.Parse("2006-01-02T15:04:05Z07:00", s.Date)
			if d.IsZero() {
				d, _ = time.Parse("2006-01-02", s.Date)
			}
			ss := session{ID: s.ID, Date: d}
			for _, t := range s.Turns {
				ss.Turns = append(ss.Turns, turn{ID: t.ID, Speaker: t.Speaker, Text: t.Text})
			}
			c.Sessions = append(c.Sessions, ss)
		}
		for _, q := range row.Questions {
			c.Questions = append(c.Questions, question{Q: q.Q, Evidence: q.Evidence, Category: q.Category})
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

var locomoSessionKeyRe = regexp.MustCompile(`^session_(\d+)$`)

// loadLoCoMo reads the public LoCoMo JSON: a list of samples, each with
// conversation.session_N (turns with speaker/dia_id/text),
// conversation.session_N_date_time ("1:56 pm on 8 May, 2023") and qa with
// evidence dia_ids. Category 5 (adversarial, no answer) is kept but usually
// has no evidence and is skipped by the ruler.
func loadLoCoMo(path string) ([]conversation, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var samples []struct {
		SampleID     string                     `json:"sample_id"`
		Conversation map[string]json.RawMessage `json:"conversation"`
		QA           []struct {
			Question string   `json:"question"`
			Evidence []string `json:"evidence"`
			Category int      `json:"category"`
		} `json:"qa"`
	}
	if err := json.Unmarshal(raw, &samples); err != nil {
		return nil, fmt.Errorf("parse LoCoMo: %w", err)
	}
	var out []conversation
	for si, s := range samples {
		id := s.SampleID
		if id == "" {
			id = "conv" + strconv.Itoa(si)
		}
		c := conversation{ID: id}
		var nums []int
		for k := range s.Conversation {
			if m := locomoSessionKeyRe.FindStringSubmatch(k); m != nil {
				n, _ := strconv.Atoi(m[1])
				nums = append(nums, n)
			}
		}
		sort.Ints(nums)
		for _, n := range nums {
			key := "session_" + strconv.Itoa(n)
			var turns []struct {
				Speaker string `json:"speaker"`
				DiaID   string `json:"dia_id"`
				Text    string `json:"text"`
			}
			if err := json.Unmarshal(s.Conversation[key], &turns); err != nil {
				continue
			}
			var dateStr string
			_ = json.Unmarshal(s.Conversation[key+"_date_time"], &dateStr)
			ss := session{ID: key, Date: parseLoCoMoDate(dateStr)}
			for _, t := range turns {
				ss.Turns = append(ss.Turns, turn{ID: t.DiaID, Speaker: t.Speaker, Text: t.Text})
			}
			c.Sessions = append(c.Sessions, ss)
		}
		for _, q := range s.QA {
			c.Questions = append(c.Questions, question{Q: q.Question, Evidence: q.Evidence, Category: "cat" + strconv.Itoa(q.Category)})
		}
		out = append(out, c)
	}
	return out, nil
}

// parseLoCoMoDate parses "1:56 pm on 8 May, 2023".
func parseLoCoMoDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"3:04 pm on 2 January, 2006", "3:04 PM on 2 January, 2006", "3:04 pm on 2 Jan, 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
