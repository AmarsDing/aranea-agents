package biz

import (
	"regexp"
	"strings"
)

// PredictionErrorDecision is the Nemori / SimpleMem admission verdict deciding
// whether an incoming conversation block carries sufficient novelty (prediction
// error / surprise) to justify an LLM V3 fact-extraction pass.
type PredictionErrorDecision struct {
	ShouldExtract bool
	SurpriseScore float64
	Reason        string
}

var predictionNumericOrDateRe = regexp.MustCompile(`\b\d+(?:\.\d+)?(?:\s*(?:%|ms|s|mb|gb|tb|px|k|m|元|块|万|亿|年|月|日|号))?\b`)

// EvaluatePredictionErrorGate implements a zero-LLM Nemori / Free-Energy
// Principle novelty gate: compares salient tokens in incomingText against each
// existing recalled memory statement individually (per-statement max coverage)
// rather than a flat concatenated bag-of-substrings, preventing false skips
// when an incoming turn asserts a NEW relationship between previously known
// entities (e.g. "Alice migrated to Postgres" when "Alice works on Aranea" and
// "Bob uses Postgres" already exist separately).
func EvaluatePredictionErrorGate(incomingText string, existingStatements []string, minSurprise float64) PredictionErrorDecision {
	text := strings.TrimSpace(incomingText)
	if text == "" {
		return PredictionErrorDecision{ShouldExtract: false, SurpriseScore: 0, Reason: "empty"}
	}
	if minSurprise <= 0 {
		minSurprise = 0.35
	}
	// Always extract when the turn carries an explicit update/correction cue
	// (high risk of state transition).
	if HasPreferenceUpdateCue(text) {
		return PredictionErrorDecision{ShouldExtract: true, SurpriseScore: 1.0, Reason: "explicit_update_cue"}
	}

	lowerText := strings.ToLower(text)
	tokens := lexicalTokensMixed(lowerText)
	salient := make([]string, 0, len(tokens))
	seen := map[string]struct{}{}
	for _, tok := range tokens {
		if !isSalientReflectiveGapToken(tok) {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		salient = append(salient, tok)
	}
	if len(salient) == 0 {
		return PredictionErrorDecision{ShouldExtract: false, SurpriseScore: 0, Reason: "no_salient_tokens"}
	}
	if len(existingStatements) == 0 {
		return PredictionErrorDecision{ShouldExtract: true, SurpriseScore: 1.0, Reason: "no_prior_memory"}
	}

	// Collect incoming numeric/date tokens (len >= 2). If any numeric/date value
	// is absent from every single existing statement that matches the turn, treat
	// as novel numeric/temporal state transition.
	var incomingNums []string
	for _, num := range predictionNumericOrDateRe.FindAllString(lowerText, -1) {
		num = strings.TrimSpace(num)
		if len(num) >= 2 {
			incomingNums = append(incomingNums, num)
		}
	}

	// Compute best single-statement coverage over exact token sets (not raw
	// cross-statement substring matches).
	bestCoverage := 0.0
	numsCoveredByOneStmt := len(incomingNums) == 0
	for _, stmt := range existingStatements {
		lowerStmt := strings.ToLower(strings.TrimSpace(stmt))
		if lowerStmt == "" {
			continue
		}
		stmtToks := make(map[string]struct{})
		for _, t := range lexicalTokensMixed(lowerStmt) {
			stmtToks[t] = struct{}{}
		}
		if !numsCoveredByOneStmt {
			allNumsPresent := true
			for _, num := range incomingNums {
				if !strings.Contains(lowerStmt, num) {
					allNumsPresent = false
					break
				}
			}
			if allNumsPresent {
				numsCoveredByOneStmt = true
			}
		}
		matched := 0
		for _, tok := range salient {
			if _, ok := stmtToks[tok]; ok {
				matched++
			}
		}
		cov := float64(matched) / float64(len(salient))
		if cov > bestCoverage {
			bestCoverage = cov
		}
	}

	if !numsCoveredByOneStmt {
		return PredictionErrorDecision{ShouldExtract: true, SurpriseScore: 0.9, Reason: "novel_numeric_or_date"}
	}
	surprise := 1.0 - bestCoverage
	// For short 1-3 salient-token assertions (e.g. "Alice uses Postgres"), even
	// a single unmatched entity/attribute changes the semantic triple completely.
	if len(salient) <= 3 && bestCoverage < 1.0 {
		return PredictionErrorDecision{ShouldExtract: true, SurpriseScore: surprise, Reason: "novel_short_assertion"}
	}
	if surprise >= minSurprise {
		return PredictionErrorDecision{ShouldExtract: true, SurpriseScore: surprise, Reason: "novel_content"}
	}
	return PredictionErrorDecision{ShouldExtract: false, SurpriseScore: surprise, Reason: "already_predicted_by_memory"}
}
