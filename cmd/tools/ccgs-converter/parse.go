package main

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type sourceDocument struct {
	Frontmatter map[string]any
	Body        string
}

type markdownSection struct {
	Heading string
	Level   int
	Body    string
}

func parseSourceDocument(data []byte) (*sourceDocument, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	firstEnd := bytes.IndexByte(data, '\n')
	if firstEnd < 0 || strings.TrimSpace(string(data[:firstEnd])) != "---" {
		return nil, fmt.Errorf("missing opening frontmatter delimiter")
	}
	frontStart := firstEnd + 1
	offset := frontStart
	frontEnd := -1
	bodyStart := -1
	for offset <= len(data) {
		relEnd := bytes.IndexByte(data[offset:], '\n')
		end := len(data)
		next := len(data) + 1
		if relEnd >= 0 {
			end = offset + relEnd
			next = end + 1
		}
		if strings.TrimSpace(string(data[offset:end])) == "---" {
			frontEnd = offset
			bodyStart = next
			break
		}
		if relEnd < 0 {
			break
		}
		offset = next
	}
	if frontEnd < 0 {
		return nil, fmt.Errorf("missing closing frontmatter delimiter")
	}
	front := make(map[string]any)
	if err := yaml.Unmarshal(data[frontStart:frontEnd], &front); err != nil {
		return nil, fmt.Errorf("decode frontmatter: %w", err)
	}
	if front == nil {
		front = make(map[string]any)
	}
	return &sourceDocument{Frontmatter: front, Body: string(data[bodyStart:])}, nil
}

func frontString(front map[string]any, key string) string {
	value, ok := front[key]
	if !ok || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return ""
	}
}

func frontStrings(front map[string]any, key string) []string {
	value, ok := front[key]
	if !ok || value == nil {
		return nil
	}
	var raw []string
	switch v := value.(type) {
	case string:
		raw = strings.Split(v, ",")
	case []any:
		raw = make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				raw = append(raw, s)
			}
		}
	case []string:
		raw = append(raw, v...)
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, exists := seen[item]; exists {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func frontInt(front map[string]any, key string, fallback int) int {
	value, ok := front[key]
	if !ok || value == nil {
		return fallback
	}
	switch v := value.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil {
			return n
		}
	}
	return fallback
}

func frontBool(front map[string]any, key string, fallback bool) bool {
	value, ok := front[key]
	if !ok || value == nil {
		return fallback
	}
	switch v := value.(type) {
	case bool:
		return v
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func splitMarkdownSections(body string) []markdownSection {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	sections := make([]markdownSection, 0)
	heading := ""
	level := 0
	var content strings.Builder
	inFence := false
	flush := func() {
		text := strings.TrimSpace(content.String())
		if heading != "" || text != "" {
			sections = append(sections, markdownSection{Heading: heading, Level: level, Body: text})
		}
		content.Reset()
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			content.WriteString(line)
			content.WriteByte('\n')
			continue
		}
		if !inFence {
			if parsedHeading, parsedLevel, ok := parseATXHeading(line); ok {
				flush()
				heading = parsedHeading
				level = parsedLevel
				continue
			}
		}
		content.WriteString(line)
		content.WriteByte('\n')
	}
	flush()
	return sections
}

func parseATXHeading(line string) (string, int, bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(trimmed) < 2 || trimmed[0] != '#' {
		return "", 0, false
	}
	level := 0
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	if level > 6 || level == len(trimmed) || trimmed[level] != ' ' {
		return "", 0, false
	}
	heading := strings.TrimSpace(trimmed[level:])
	heading = strings.TrimSpace(strings.TrimRight(heading, "#"))
	return heading, level, heading != ""
}
