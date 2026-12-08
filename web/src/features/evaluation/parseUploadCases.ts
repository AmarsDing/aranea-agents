export type ParsedUploadCases = {
  items: Record<string, unknown>[];
  error: string;
  normalizedJson: string;
};

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

/**
 * Parse uploaded evaluation cases from either a JSON array (`[{...}]`) or
 * JSONL (one JSON object per non-empty line). Normalizes valid output into a
 * JSON array string compatible with `UploadCases`.
 */
export function parseUploadCasesText(raw: string): ParsedUploadCases {
  const trimmed = raw.trim();
  if (!trimmed) {
    return { items: [], error: '', normalizedJson: '' };
  }

  // Try JSON array first when starting with '['.
  if (trimmed.startsWith('[')) {
    try {
      const parsed: unknown = JSON.parse(trimmed);
      if (!Array.isArray(parsed) || parsed.length === 0) {
        return { items: [], error: 'Expected a non-empty JSON array', normalizedJson: '' };
      }
      if (!parsed.every(isPlainObject)) {
        return { items: [], error: 'Every array entry must be a JSON object', normalizedJson: '' };
      }
      return {
        items: parsed,
        error: '',
        normalizedJson: JSON.stringify(parsed),
      };
    } catch (e) {
      return {
        items: [],
        error: e instanceof Error ? e.message : String(e),
        normalizedJson: '',
      };
    }
  }

  // Otherwise parse as JSONL (one JSON object per non-blank line).
  const lines = trimmed
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean);
  const items: Record<string, unknown>[] = [];
  for (let i = 0; i < lines.length; i++) {
    try {
      const parsed: unknown = JSON.parse(lines[i]!);
      if (!isPlainObject(parsed)) {
        return { items: [], error: `Line ${i + 1}: expected a JSON object`, normalizedJson: '' };
      }
      items.push(parsed);
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      return { items: [], error: `Line ${i + 1}: ${msg}`, normalizedJson: '' };
    }
  }
  return {
    items,
    error: '',
    normalizedJson: JSON.stringify(items),
  };
}
