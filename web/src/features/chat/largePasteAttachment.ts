export interface PasteAttachmentResult {
  converted: boolean;
  filename?: string;
  byteLength: number;
  charLength: number;
  preview: string;
  content: string;
}

export const DEFAULT_LARGE_PASTE_THRESHOLD = 4096;

function utf8ByteLength(str: string): number {
  let bytes = 0;
  for (let i = 0; i < str.length; i += 1) {
    const code = str.charCodeAt(i);
    if (code < 0x80) {
      bytes += 1;
    } else if (code < 0x800) {
      bytes += 2;
    } else if (code >= 0xd800 && code <= 0xdbff && i + 1 < str.length) {
      const next = str.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        bytes += 4;
        i += 1;
      } else {
        bytes += 3;
      }
    } else {
      bytes += 3;
    }
  }
  return bytes;
}

/**
 * Converts oversized pasted plain text (stack traces, logs, JSON dumps) into a
 * session-private `.txt` attachment reference so the composer remains snappy.
 */
export function evaluateLargePaste(
  rawText: string,
  threshold = DEFAULT_LARGE_PASTE_THRESHOLD,
  sequence = 1,
): PasteAttachmentResult {
  const effectiveThreshold = Number.isFinite(threshold) ? threshold : DEFAULT_LARGE_PASTE_THRESHOLD;
  const safeThreshold = Math.max(1024, Math.min(effectiveThreshold, 32 * 1024));
  const safeSeq = Number.isFinite(sequence) && sequence >= 1 ? Math.floor(sequence) : 1;
  const charLength = rawText.length;
  const byteLength = utf8ByteLength(rawText);
  const firstLine = rawText.split(/\r?\n/, 1)[0]?.trim() ?? '';
  const preview = firstLine.length > 80 ? `${firstLine.slice(0, 79)}…` : firstLine;

  if (charLength < safeThreshold) {
    return { converted: false, byteLength, charLength, preview, content: rawText };
  }
  return {
    converted: true,
    filename: `pasted-context-${safeSeq}.txt`,
    byteLength,
    charLength,
    preview,
    content: rawText,
  };
}
