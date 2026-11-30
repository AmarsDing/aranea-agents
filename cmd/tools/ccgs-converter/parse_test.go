package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseSourceDocument_BlockSequenceAndUnknownFields(t *testing.T) {
	doc, err := parseSourceDocument([]byte("---\nname: demo\ntools:\n  - Read\n  - Bash\ndisallowedTools: Bash\nmaxTurns: 12\nfuture-field:\n  nested: true\n---\n# Demo\n\nBody\n"))
	if err != nil {
		t.Fatalf("parseSourceDocument: %v", err)
	}
	if got := frontString(doc.Frontmatter, "name"); got != "demo" {
		t.Fatalf("name = %q", got)
	}
	if got := frontStrings(doc.Frontmatter, "tools"); !reflect.DeepEqual(got, []string{"Read", "Bash"}) {
		t.Fatalf("tools = %#v", got)
	}
	if got := frontStrings(doc.Frontmatter, "disallowedTools"); !reflect.DeepEqual(got, []string{"Bash"}) {
		t.Fatalf("disallowedTools = %#v", got)
	}
	if got := frontInt(doc.Frontmatter, "maxTurns", 0); got != 12 {
		t.Fatalf("maxTurns = %d", got)
	}
	if _, ok := doc.Frontmatter["future-field"]; !ok {
		t.Fatal("unknown frontmatter was discarded")
	}
	if !strings.Contains(doc.Body, "Body") {
		t.Fatalf("body not preserved: %q", doc.Body)
	}
}

func TestParseSourceDocument_RejectsMissingDelimiter(t *testing.T) {
	if _, err := parseSourceDocument([]byte("name: demo\n")); err == nil {
		t.Fatal("expected missing delimiter error")
	}
}

func TestSplitMarkdownSections_PreservesUnknownAndFencedHeadings(t *testing.T) {
	sections := splitMarkdownSections("intro\n\n### Known Rules\nkeep\n\n## Future Section\n```md\n# not a heading\n```\ntail\n")
	if len(sections) != 3 {
		t.Fatalf("sections = %#v", sections)
	}
	if sections[1].Heading != "Known Rules" || sections[2].Heading != "Future Section" {
		t.Fatalf("unexpected headings: %#v", sections)
	}
	if !strings.Contains(sections[2].Body, "# not a heading") || !strings.Contains(sections[2].Body, "tail") {
		t.Fatalf("fenced content not preserved: %q", sections[2].Body)
	}
}
