package tool

import (
	"encoding/json"
	"strings"

	"aranea-agents/internal/biz/shared"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/outboundguard"
)

func validateToolConfigFields(in ToolUpsertInput) error {
	schema := strings.TrimSpace(in.ConfigSchemaJSON)
	if schema == "" || schema == "{}" {
		if strings.EqualFold(strings.TrimSpace(in.Source), "mcp") {
			if err := validateMCPServerConfigJSON(in.ConfigJSON); err != nil {
				return err
			}
			if err := validateMCPServerConfigJSON(in.DefaultConfigJSON); err != nil {
				return err
			}
		}
		return nil
	}
	for _, pair := range []struct {
		field, raw string
	}{
		{"config_json", in.ConfigJSON},
		{"default_config_json", in.DefaultConfigJSON},
	} {
		raw := strings.TrimSpace(pair.raw)
		if raw == "" || raw == "{}" {
			if pair.field == "default_config_json" {
				continue
			}
		}
		if err := shared.ValidateDocumentAgainstSchema("TOOL", schema, pair.raw); err != nil {
			return err
		}
	}
	if strings.EqualFold(strings.TrimSpace(in.Source), "mcp") {
		if err := validateMCPServerConfigJSON(in.ConfigJSON); err != nil {
			return err
		}
	}
	return nil
}

func validateToolConfigAgainstSchema(source, schemaJSON, configJSON string) error {
	if err := shared.ValidateDocumentAgainstSchema("TOOL", schemaJSON, configJSON); err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(source), "mcp") {
		return validateMCPServerConfigJSON(configJSON)
	}
	return nil
}

// ToolConfigMask replaces secret values in API responses. Write paths treat an
// incoming mask as "keep the stored secret" (see MergeMaskedToolConfig).
const ToolConfigMask = "********"

// sensitiveConfigKey reports whether a config property holds a secret: the
// config schema marks it format:"password", or the key name matches the
// well-known secret vocabulary (same set as RedactToolPreview).
func sensitiveConfigKey(key string, passwordProps map[string]bool) bool {
	if passwordProps[key] {
		return true
	}
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "token_url" || strings.HasSuffix(k, "_url") {
		return false
	}
	for _, marker := range []string{"api_key", "apikey", "api-key", "secret", "token", "password", "authorization", "cookie", "bearer"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}

// passwordFormatProps parses a JSON Schema document and returns the set of
// property names declared with format:"password".
func passwordFormatProps(schemaJSON string) map[string]bool {
	var schema struct {
		Properties map[string]struct {
			Format string `json:"format"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(schemaJSON), &schema); err != nil || len(schema.Properties) == 0 {
		return nil
	}
	out := make(map[string]bool, len(schema.Properties))
	for name, prop := range schema.Properties {
		if strings.EqualFold(strings.TrimSpace(prop.Format), "password") {
			out[name] = true
		}
	}
	return out
}

// RedactToolConfigJSON masks sensitive values in configJSON for API responses
// so secrets never leave the process. Non-string or empty values are left
// untouched (the mask implies a non-empty secret). Unparseable input is
// returned unchanged — validation upstream already guarantees shape.
func RedactToolConfigJSON(configJSON, schemaJSON string) string {
	raw := strings.TrimSpace(configJSON)
	if raw == "" || raw == "{}" {
		return configJSON
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return configJSON
	}
	props := passwordFormatProps(schemaJSON)
	if !redactToolConfigMap(cfg, props) {
		return configJSON
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return configJSON
	}
	return string(b)
}

func redactToolConfigMap(cfg map[string]any, props map[string]bool) bool {
	changed := false
	for k, v := range cfg {
		switch t := v.(type) {
		case string:
			if t == "" || t == ToolConfigMask {
				continue
			}
			if sensitiveConfigKey(k, props) {
				cfg[k] = ToolConfigMask
				changed = true
			}
		case map[string]any:
			if redactToolConfigMap(t, props) {
				changed = true
			}
		case []any:
			for _, item := range t {
				if sub, ok := item.(map[string]any); ok && redactToolConfigMap(sub, props) {
					changed = true
				}
			}
		}
	}
	return changed
}

// MergeMaskedToolConfig restores stored secret values where the incoming
// config carries the ToolConfigMask emitted by RedactToolConfigJSON, so a
// client round-tripping a redacted response cannot clobber secrets. Any other
// value (including empty string) is treated as an intentional overwrite.
func MergeMaskedToolConfig(existingJSON, incomingJSON, schemaJSON string) string {
	existing := strings.TrimSpace(existingJSON)
	incoming := strings.TrimSpace(incomingJSON)
	if existing == "" || existing == "{}" || incoming == "" || incoming == "{}" {
		return incomingJSON
	}
	var oldCfg, newCfg map[string]any
	if err := json.Unmarshal([]byte(existing), &oldCfg); err != nil {
		return incomingJSON
	}
	if err := json.Unmarshal([]byte(incoming), &newCfg); err != nil {
		return incomingJSON
	}
	props := passwordFormatProps(schemaJSON)
	if !mergeMaskedToolConfigMap(oldCfg, newCfg, props) {
		return incomingJSON
	}
	b, err := json.Marshal(newCfg)
	if err != nil {
		return incomingJSON
	}
	return string(b)
}

func mergeMaskedToolConfigMap(oldCfg, newCfg map[string]any, props map[string]bool) bool {
	changed := false
	for k, v := range newCfg {
		oldVal, hasOld := oldCfg[k]
		if !hasOld {
			continue
		}
		switch t := v.(type) {
		case string:
			if t == ToolConfigMask && sensitiveConfigKey(k, props) {
				newCfg[k] = oldVal
				changed = true
			}
		case map[string]any:
			if oldSub, ok := oldVal.(map[string]any); ok && mergeMaskedToolConfigMap(oldSub, t, props) {
				changed = true
			}
		}
	}
	return changed
}

func validateMCPServerConfigJSON(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return apierror.BadRequest("TOOL", "mcp config_json must be a JSON object")
	}
	transport, _ := cfg["transport"].(string)
	if transport == "" {
		transport = "stdio"
	}
	switch strings.ToLower(strings.TrimSpace(transport)) {
	case "stdio":
		cmd, _ := cfg["command"].(string)
		cmd = strings.TrimSpace(cmd)
		if cmd == "" {
			return apierror.BadRequest("TOOL", "mcp stdio transport requires command")
		}
		if strings.Contains(cmd, "..") || strings.ContainsAny(cmd, ";&|$`\n\r") {
			return apierror.BadRequest("TOOL", "mcp stdio command contains unsafe characters")
		}
		if argsRaw, ok := cfg["args"].([]any); ok {
			for _, a := range argsRaw {
				s, ok := a.(string)
				if !ok {
					return apierror.BadRequest("TOOL", "mcp stdio args must be strings")
				}
				if strings.Contains(s, "..") || strings.ContainsAny(s, ";&|$`\n\r") {
					return apierror.BadRequest("TOOL", "mcp stdio args contain unsafe characters")
				}
			}
		}
	case "sse", "streamable", "streamable_http", "streamablehttp", "http":
		url, _ := cfg["url"].(string)
		if strings.TrimSpace(url) == "" {
			return apierror.BadRequest("TOOL", "mcp "+transport+" transport requires url")
		}
		if err := outboundguard.ValidateURL(url); err != nil {
			return apierror.BadRequest("TOOL", "mcp url failed SSRF check: "+err.Error())
		}
	default:
		return apierror.BadRequest("TOOL", "mcp transport must be stdio, sse, or streamable_http")
	}
	if authRaw, ok := cfg["auth"].(map[string]any); ok {
		if tokenURL, _ := authRaw["token_url"].(string); strings.TrimSpace(tokenURL) != "" {
			if err := outboundguard.ValidateURL(tokenURL); err != nil {
				return apierror.BadRequest("TOOL", "mcp auth.token_url failed SSRF check: "+err.Error())
			}
		}
	}
	return nil
}
