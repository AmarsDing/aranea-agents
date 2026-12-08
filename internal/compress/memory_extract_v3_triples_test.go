package compress

import "testing"

func TestParseMemoryExtractTriples(t *testing.T) {
	raw := "```json\n" + `{
  "facts": [{"statement": "User works on Aranea", "subject_type": "relationship", "confidence": 0.9}],
  "triples": [
    {"subject": "User", "relation": "works_on", "object": "Aranea", "valid_from": "2026-01-15", "confidence": 0.92},
    {"subject": "", "relation": "broken", "object": "SkipMe"}
  ]
}` + "\n```"

	triples := ParseMemoryExtractTriples(raw)
	if len(triples) != 1 {
		t.Fatalf("expected 1 valid triple, got %+v", triples)
	}
	if triples[0].Subject != "User" || triples[0].Relation != "works_on" || triples[0].Object != "Aranea" || triples[0].ValidFrom != "2026-01-15" {
		t.Fatalf("unexpected triple: %+v", triples[0])
	}

	// Backward compatibility: facts-only JSON returns empty slice cleanly.
	if got := ParseMemoryExtractTriples(`{"facts":[{"statement":"Likes tea"}]}`); len(got) != 0 {
		t.Fatalf("expected empty triples for facts-only payload, got %+v", got)
	}
}
