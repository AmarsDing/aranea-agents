package decide

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/outboundguard"
)

const (
	envJEVURL       = "ARANEA_JEV_URL"
	envJEVModel     = "ARANEA_JEV_MODEL"
	envJEVTimeout   = "ARANEA_JEV_TIMEOUT"
	envJEVBackend   = "ARANEA_JEV_BACKEND"
	envJEVEpoch     = "ARANEA_JEV_EPOCH"
	envJEVTempsJSON = "ARANEA_JEV_TEMPS_JSON"

	defaultJEVModel   = "openjev-q4"
	defaultJEVTimeout = 8 * time.Second
	defaultJEVBackend = "openjev-http"

	// systemOneProbeTimeout bounds the native /v1/systemone attempt.
	// Recorder.fillJEV only allows 5s for the whole question. A llama.cpp
	// build without that route can sit on the request until the parent
	// deadline, which cancels the lettered-chat fallback as well.
	systemOneProbeTimeout = 1500 * time.Millisecond
)

// HTTPDecider calls an OpenJev / System-One compatible endpoint.
// Prefer batched POST {base}/v1/systemone when the server implements it; otherwise
// fall back to lettered POST {base}/v1/chat/completions with thinking disabled
// (llama.cpp builds without PR #29818 return 501 on /v1/systemone).
type HTTPDecider struct {
	base    string
	model   string
	backend string
	epoch   string
	temps   map[string]float64 // optional calibration temperatures (TempQuestionKey / TempBucketKey -> T)
	// tempsEpoch is the model generation the temperatures were fitted on.
	// Empty = unbound (legacy flat file): applied, but never marks an answer
	// Calibrated.
	tempsEpoch string
	client     *http.Client
	lg         loggateway.Logger
	// systemOneProbe overrides systemOneProbeTimeout in tests.
	systemOneProbe time.Duration
}

// WithEpoch attaches the decision-model epoch (P13/P20) stamped onto answers.
func (d *HTTPDecider) WithEpoch(epoch string) *HTTPDecider {
	if d != nil {
		d.epoch = strings.TrimSpace(epoch)
	}
	return d
}

// WithTemperatures attaches unbound calibration temperatures keyed by
// TempQuestionKey or TempBucketKey (e.g. "q:recall_need", "choice:2"). They
// rescale probabilities but never mark an answer Calibrated; use
// WithCalibration to bind them to a model generation.
func (d *HTTPDecider) WithTemperatures(temps map[string]float64) *HTTPDecider {
	return d.WithCalibration("", temps)
}

// WithCalibration attaches temperatures fitted on the model generation epoch.
// They are applied only to answers served by that generation.
func (d *HTTPDecider) WithCalibration(epoch string, temps map[string]float64) *HTTPDecider {
	if d != nil && len(temps) > 0 {
		cp := make(map[string]float64, len(temps))
		for k, v := range temps {
			cp[k] = v
		}
		d.temps = cp
		d.tempsEpoch = strings.TrimSpace(epoch)
	}
	return d
}

var envDeciderCache struct {
	mu  sync.Mutex
	key string
	val *HTTPDecider
}

// DeciderFromEnv builds (or reuses a process-cached) HTTPDecider when
// ARANEA_JEV_URL is set; otherwise nil. Safe to call at every NewRecorder:
// absent env keeps shadow incumbent-only without recreating http.Client pools.
func DeciderFromEnv(lg loggateway.Logger) Decider {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv(envJEVURL)), "/")
	if base == "" {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	timeout := defaultJEVTimeout
	if raw := strings.TrimSpace(os.Getenv(envJEVTimeout)); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			timeout = d
		}
	}
	model := strings.TrimSpace(os.Getenv(envJEVModel))
	if model == "" {
		model = defaultJEVModel
	}
	backend := strings.TrimSpace(os.Getenv(envJEVBackend))
	if backend == "" {
		backend = defaultJEVBackend
	}
	epoch := strings.TrimSpace(os.Getenv(envJEVEpoch))
	tempsSpec := strings.TrimSpace(os.Getenv(envJEVTempsJSON))

	cacheKey := fmt.Sprintf("%s|%s|%s|%s|%s|%s", base, model, timeout, backend, epoch, tempsSpec)
	envDeciderCache.mu.Lock()
	defer envDeciderCache.mu.Unlock()
	if envDeciderCache.val != nil && envDeciderCache.key == cacheKey {
		return envDeciderCache.val
	}
	cal := parseCalibrationSpec(tempsSpec)
	dec := &HTTPDecider{
		base:       base,
		model:      model,
		backend:    backend,
		epoch:      epoch,
		temps:      cal.temps,
		tempsEpoch: cal.epoch,
		client:     outboundguard.NewClient(timeout),
		lg:         lg.With(loggateway.Domain("jev_http")),
	}
	envDeciderCache.key = cacheKey
	envDeciderCache.val = dec
	return dec
}

// NewHTTPDecider builds an uncached decider for an explicit endpoint with no
// calibration temperatures attached. Offline tools (cmd/jevtool gate-eval) use
// it to read the model's raw distribution regardless of process environment.
func NewHTTPDecider(base, model string, timeout time.Duration, lg loggateway.Logger) *HTTPDecider {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	if timeout <= 0 {
		timeout = defaultJEVTimeout
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = defaultJEVModel
	}
	return &HTTPDecider{
		base:    strings.TrimRight(strings.TrimSpace(base), "/"),
		model:   model,
		backend: defaultJEVBackend,
		client:  outboundguard.NewClient(timeout),
		lg:      lg.With(loggateway.Domain("jev_http")),
	}
}

// CalibrationConfiguredFor reports whether ARANEA_JEV_TEMPS_JSON carries a
// per-question temperature (TempQuestionKey) for questionID that was fitted on
// the configured model generation (ARANEA_JEV_EPOCH). Live gates require it: a
// shared option-count bucket fitted on other questions, or a temperature
// fitted on another generation, is not evidence that this question's
// confidence is calibrated.
func CalibrationConfiguredFor(questionID string) bool {
	cal := parseCalibrationSpec(strings.TrimSpace(os.Getenv(envJEVTempsJSON)))
	epoch := strings.TrimSpace(os.Getenv(envJEVEpoch))
	if cal.epoch == "" || epoch == "" || cal.epoch != epoch {
		return false
	}
	t, ok := cal.temps[TempQuestionKey(questionID)]
	return ok && t > 0
}

// CalibrationFile is the on-disk temperature format written by `jevtool`.
// Epoch binds the temperatures to the model generation they were fitted on.
type CalibrationFile struct {
	Epoch        string             `json:"epoch"`
	Temperatures map[string]float64 `json:"temperatures"`
}

type calibrationSpec struct {
	epoch string
	temps map[string]float64
}

// ParseCalibration decodes a temperature file: the bound format
// ({"epoch": ..., "temperatures": {...}}) or the legacy flat map
// ({"q:recall_need": 1.4}), which comes back with an empty epoch.
func ParseCalibration(raw []byte) (CalibrationFile, error) {
	var bound struct {
		Epoch        *string            `json:"epoch"`
		Temperatures map[string]float64 `json:"temperatures"`
	}
	if err := json.Unmarshal(raw, &bound); err == nil && (bound.Epoch != nil || bound.Temperatures != nil) {
		out := CalibrationFile{Temperatures: bound.Temperatures}
		if bound.Epoch != nil {
			out.Epoch = strings.TrimSpace(*bound.Epoch)
		}
		return out, nil
	}
	var flat map[string]float64
	if err := json.Unmarshal(raw, &flat); err != nil {
		return CalibrationFile{}, err
	}
	return CalibrationFile{Temperatures: flat}, nil
}

// parseCalibrationSpec parses ARANEA_JEV_TEMPS_JSON as either inline JSON or a
// file path produced by `cmd/jevtool`. Unreadable or empty specs yield no
// temperatures.
func parseCalibrationSpec(spec string) calibrationSpec {
	if spec == "" {
		return calibrationSpec{}
	}
	raw := []byte(spec)
	if !strings.HasPrefix(spec, "{") {
		b, err := os.ReadFile(spec)
		if err != nil {
			return calibrationSpec{}
		}
		raw = b
	}
	cf, err := ParseCalibration(raw)
	if err != nil || len(cf.Temperatures) == 0 {
		return calibrationSpec{}
	}
	return calibrationSpec{epoch: cf.Epoch, temps: cf.Temperatures}
}

type preparedQuestion struct {
	q        Question
	keys     []string
	criteria map[string]string
}

// Decide runs a single batched forward pass over /v1/systemone whenever
// supported (amortizing GPU latency across all questions sharing one state),
// falling back to per-question lettered chat when /v1/systemone is unavailable.
func (d *HTTPDecider) Decide(ctx context.Context, state map[string]any, questions []Question) (map[string]Answer, error) {
	if d == nil || d.base == "" {
		return nil, fmt.Errorf("decide: http decider not configured")
	}
	if len(questions) == 0 {
		return map[string]Answer{}, nil
	}
	prepared := make([]preparedQuestion, 0, len(questions))
	for _, q := range questions {
		criteria := q.Criteria
		if len(criteria) == 0 {
			criteria = criteriaFromState(q, state)
		}
		if len(criteria) == 0 {
			return nil, fmt.Errorf("decide: question %s has no option keys", q.ID)
		}
		qq := q
		qq.Criteria = criteria
		prepared = append(prepared, preparedQuestion{
			q:        qq,
			keys:     optionKeys(qq, criteria),
			criteria: criteria,
		})
	}

	if !systemOneSkipped(d.base) {
		start := time.Now()
		probe := d.probeBudget()
		pctx, cancel := context.WithTimeout(ctx, probe)
		batchAns, err := d.systemOneBatch(pctx, state, prepared)
		cancel()
		if err == nil {
			elapsed := time.Since(start).Milliseconds()
			out := make(map[string]Answer, len(prepared))
			for _, pq := range prepared {
				ans := d.finalizeAnswer(batchAns[pq.q.ID], pq.q, pq.keys, elapsed)
				out[pq.q.ID] = ans
			}
			return out, nil
		}
		if isMissingRoute(err) || probeTimedOut(ctx, err) {
			markSystemOneSkipped(d.base)
		} else {
			lg := d.lg
			if lg == nil {
				lg = loggateway.NewNoop()
			}
			lg.Warn("systemone failed, trying lettered chat",
				loggateway.StepID("jev.systemone"), loggateway.Err(err))
		}
	}

	out := make(map[string]Answer, len(prepared))
	for _, pq := range prepared {
		start := time.Now()
		ans, err := d.letteredChat(ctx, state, pq.q, pq.keys, pq.criteria)
		if err != nil {
			return nil, err
		}
		out[pq.q.ID] = d.finalizeAnswer(ans, pq.q, pq.keys, time.Since(start).Milliseconds())
	}
	return out, nil
}

// finalizeAnswer stamps latency, backend, served epoch and option order onto
// an answer and applies calibration. Temperatures are applied only when they
// belong to the generation that served the answer; an answer is marked
// Calibrated only by a per-question temperature bound to that generation.
// When the server reports a generation other than the configured one (weights
// swapped without updating ARANEA_JEV_EPOCH), no temperature is applied.
func (d *HTTPDecider) finalizeAnswer(ans Answer, q Question, keys []string, latencyMS int64) Answer {
	served := strings.TrimSpace(ans.Epoch)
	if served == "" {
		served = d.epoch
	}
	sameGeneration := d.epoch == "" || served == d.epoch
	tempsMatch := d.tempsEpoch == "" || d.tempsEpoch == served
	ans.Calibrated = false
	if len(d.temps) > 0 && len(ans.Probabilities) > 0 && sameGeneration && tempsMatch {
		// A per-question temperature wins over the shared option-count bucket.
		temp, perQuestion := d.temps[TempQuestionKey(q.ID)]
		ok := perQuestion
		if !ok {
			temp, ok = d.temps[TempBucketKey(q.Type, len(keys))]
		}
		if ok && temp > 0 {
			ans.Probabilities, ans.Confidence = ApplyTemperatureCalibration(ans.Probabilities, temp)
			ans.Calibrated = perQuestion && d.tempsEpoch != "" && ans.Source == AnswerSourceSystemOne
		}
	}
	ans.LatencyMS = latencyMS
	ans.Backend = d.backend
	ans.Epoch = served
	ans.OptionOrder = append([]string(nil), keys...)
	return ans
}

func (d *HTTPDecider) probeBudget() time.Duration {
	if d != nil && d.systemOneProbe > 0 {
		return d.systemOneProbe
	}
	return systemOneProbeTimeout
}

// systemOneSkipCooldown bounds how long a transient /v1/systemone failure or
// timeout suppresses batch probing before half-open re-probing resumes.
const systemOneSkipCooldown = 60 * time.Second

var systemOneSkip struct {
	mu    sync.Mutex
	bases map[string]time.Time
}

func systemOneSkipped(base string) bool {
	systemOneSkip.mu.Lock()
	defer systemOneSkip.mu.Unlock()
	until, ok := systemOneSkip.bases[base]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(systemOneSkip.bases, base)
		return false
	}
	return true
}

func markSystemOneSkipped(base string) {
	if base == "" {
		return
	}
	systemOneSkip.mu.Lock()
	defer systemOneSkip.mu.Unlock()
	if systemOneSkip.bases == nil {
		systemOneSkip.bases = map[string]time.Time{}
	}
	systemOneSkip.bases[base] = time.Now().Add(systemOneSkipCooldown)
}

func resetSystemOneSkip() {
	systemOneSkip.mu.Lock()
	systemOneSkip.bases = nil
	systemOneSkip.mu.Unlock()
}

// probeTimedOut reports a systemone attempt that exhausted its own budget
// while the caller context is still alive. Parent cancellation must not
// mark the endpoint unavailable.
func probeTimedOut(parent context.Context, err error) bool {
	if parent.Err() != nil || err == nil {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded)
}

type systemOneReq struct {
	Model     string              `json:"model"`
	State     map[string]any      `json:"state"`
	Questions []systemOneQuestion `json:"questions"`
}

// systemOneQuestion is the wire form of Question. It carries the same fields,
// but writes criteria in the prepared option order: the server presents
// options in JSON object order and the model's answer depends on it.
type systemOneQuestion struct {
	ID           string          `json:"id"`
	Plane        string          `json:"plane"`
	Type         string          `json:"type"`
	Instructions string          `json:"instructions"`
	Criteria     orderedCriteria `json:"criteria"`
	Slots        []string        `json:"slots"`
}

// orderedCriteria marshals an option map as a JSON object in a fixed key order.
type orderedCriteria struct {
	keys   []string
	values map[string]string
}

func (o orderedCriteria) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(o.values[k])
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// optionKeys returns the order option keys are presented in: q.OptionOrder
// when it is an exact permutation of the criteria keys, otherwise sorted keys.
func optionKeys(q Question, criteria map[string]string) []string {
	if len(q.OptionOrder) == len(criteria) && len(criteria) > 0 {
		seen := make(map[string]struct{}, len(criteria))
		valid := true
		for _, k := range q.OptionOrder {
			if _, ok := criteria[k]; !ok {
				valid = false
				break
			}
			if _, dup := seen[k]; dup {
				valid = false
				break
			}
			seen[k] = struct{}{}
		}
		if valid {
			return append([]string(nil), q.OptionOrder...)
		}
	}
	return sortedKeys(criteria)
}

type systemOneResp struct {
	Answers map[string]struct {
		Probabilities map[string]float64 `json:"probabilities"`
		Confidence    float64            `json:"confidence"`
	} `json:"answers"`
	// Epoch is the model generation the server reports it is serving.
	Epoch string `json:"epoch"`
}

func (d *HTTPDecider) systemOneBatch(ctx context.Context, state map[string]any, prepared []preparedQuestion) (map[string]Answer, error) {
	qs := make([]systemOneQuestion, len(prepared))
	for i, pq := range prepared {
		qs[i] = systemOneQuestion{
			ID:           pq.q.ID,
			Plane:        pq.q.Plane,
			Type:         pq.q.Type,
			Instructions: pq.q.Instructions,
			Criteria:     orderedCriteria{keys: pq.keys, values: pq.criteria},
			Slots:        pq.q.Slots,
		}
	}
	body, err := json.Marshal(systemOneReq{Model: d.model, State: state, Questions: qs})
	if err != nil {
		return nil, err
	}
	raw, status, err := d.post(ctx, d.base+"/v1/systemone", body)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound || status == http.StatusNotImplemented {
		return nil, missingRouteError{status: status}
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("decide: systemone status %d: %s", status, truncate(string(raw), 200))
	}
	var resp systemOneResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	out := make(map[string]Answer, len(prepared))
	for _, pq := range prepared {
		slot, ok := resp.Answers[pq.q.ID]
		if !ok || len(slot.Probabilities) == 0 {
			return nil, fmt.Errorf("decide: systemone missing answer for %s", pq.q.ID)
		}
		conf := slot.Confidence
		if conf <= 0 {
			conf = maxProb(slot.Probabilities)
		}
		out[pq.q.ID] = Answer{
			Probabilities: slot.Probabilities,
			Confidence:    conf,
			Source:        AnswerSourceSystemOne,
			Epoch:         strings.TrimSpace(resp.Epoch),
		}
	}
	return out, nil
}

type chatReq struct {
	Model              string              `json:"model"`
	Messages           []map[string]string `json:"messages"`
	MaxTokens          int                 `json:"max_tokens"`
	Temperature        float64             `json:"temperature"`
	ChatTemplateKwargs map[string]any      `json:"chat_template_kwargs"`
}

type chatResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func (d *HTTPDecider) letteredChat(ctx context.Context, state map[string]any, q Question, keys []string, criteria map[string]string) (Answer, error) {
	prompt := buildLetteredPrompt(state, q, keys, criteria)
	body, err := json.Marshal(chatReq{
		Model:              d.model,
		Messages:           []map[string]string{{"role": "user", "content": prompt}},
		MaxTokens:          8,
		Temperature:        0,
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	})
	if err != nil {
		return Answer{}, err
	}
	raw, status, err := d.post(ctx, d.base+"/v1/chat/completions", body)
	if err != nil {
		return Answer{}, err
	}
	if status < 200 || status >= 300 {
		return Answer{}, fmt.Errorf("decide: chat status %d: %s", status, truncate(string(raw), 200))
	}
	var resp chatResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return Answer{}, err
	}
	if len(resp.Choices) == 0 {
		return Answer{}, fmt.Errorf("decide: empty chat choices")
	}
	letter := extractLetter(resp.Choices[0].Message.Content)
	idx := letterIndex(letter)
	if idx < 0 || idx >= len(keys) {
		return Answer{}, fmt.Errorf("decide: cannot map letter %q to options", letter)
	}
	probs := softOneHot(keys, idx)
	return Answer{Probabilities: probs, Confidence: probs[keys[idx]], Source: AnswerSourceLettered}, nil
}

func (d *HTTPDecider) post(ctx context.Context, url string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return raw, resp.StatusCode, nil
}

func buildLetteredPrompt(state map[string]any, q Question, keys []string, criteria map[string]string) string {
	var b strings.Builder
	b.WriteString("State:\n")
	for _, slot := range expandSlots(q.Slots, state) {
		if v, ok := state[slot]; ok {
			fmt.Fprintf(&b, "%s: %v\n", slot, v)
		}
	}
	if len(q.Slots) == 0 {
		for k, v := range state {
			fmt.Fprintf(&b, "%s: %v\n", k, v)
		}
	}
	b.WriteString("\nQuestion: ")
	b.WriteString(strings.TrimSpace(q.Instructions))
	b.WriteString("\nOptions:\n")
	for i, key := range keys {
		fmt.Fprintf(&b, "[%c] %s", 'A'+rune(i), key)
		if c := strings.TrimSpace(criteria[key]); c != "" {
			fmt.Fprintf(&b, " — %s", c)
		}
		b.WriteByte('\n')
	}
	b.WriteString("\nAnswer with the letter of the best option only.")
	return b.String()
}

func criteriaFromState(q Question, state map[string]any) map[string]string {
	out := map[string]string{}
	add := func(keys []string) {
		for _, k := range keys {
			k = strings.TrimSpace(k)
			if k != "" {
				out[k] = k
			}
		}
	}
	switch q.ID {
	case "skill_intent":
		add(stringSlice(state["skill_leaves"]))
		out["none"] = "no skill fits"
	case "mcp_server_choice":
		add(stringSlice(state["mcp_servers"]))
		out["none"] = "no server fits"
		out["mount_all"] = "mount the filtered server set"
	case "tool_relevance":
		out["needed"] = "tool is needed"
		out["not_needed"] = "tool is not needed"
	}
	return out
}

func stringSlice(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func softOneHot(keys []string, win int) map[string]float64 {
	n := len(keys)
	out := make(map[string]float64, n)
	if n == 0 {
		return out
	}
	rest := 0.05
	if n == 1 {
		out[keys[0]] = 1
		return out
	}
	per := rest / float64(n-1)
	for i, k := range keys {
		if i == win {
			out[k] = 1 - rest
		} else {
			out[k] = per
		}
	}
	return out
}

func extractLetter(content string) string {
	for _, r := range strings.TrimSpace(content) {
		if unicode.IsLetter(r) {
			return strings.ToUpper(string(r))
		}
	}
	return ""
}

func letterIndex(letter string) int {
	if len(letter) != 1 {
		return -1
	}
	c := letter[0]
	if c < 'A' || c > 'Z' {
		return -1
	}
	return int(c - 'A')
}

func maxProb(m map[string]float64) float64 {
	best := 0.0
	for _, v := range m {
		if v > best {
			best = v
		}
	}
	return best
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

type missingRouteError struct{ status int }

func (e missingRouteError) Error() string {
	return fmt.Sprintf("decide: systemone unavailable (%d)", e.status)
}

func isMissingRoute(err error) bool {
	_, ok := err.(missingRouteError)
	return ok
}
