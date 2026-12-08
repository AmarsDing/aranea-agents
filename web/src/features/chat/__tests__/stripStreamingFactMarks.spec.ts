import { describe, expect, it } from 'vitest';
import { renderChatMarkdown, renderChatMarkdownParts, stripStreamingFactMarks } from '../chatMessageMarkdown';

describe('stripStreamingFactMarks', () => {
  it('strips complete <fact> tags with arbitrary attribute order', () => {
    const input = 'Nice to meet you, Alice!\n<fact confidence="high" type="identity">The user is Alice</fact>';
    expect(stripStreamingFactMarks(input)).toBe('Nice to meet you, Alice!');
    expect(renderChatMarkdown(input)).not.toContain('The user is Alice');
  });

  it('strips trailing unclosed <fact> tag during live streaming', () => {
    const partial = 'Got it, I will remember.\n<fact type="preference" confidence="hi';
    expect(stripStreamingFactMarks(partial)).toBe('Got it, I will remember.');
    const parts = renderChatMarkdownParts('msg-stream-fact', partial, true);
    expect(parts.frozenHtml + parts.tailHtml).toContain('Got it, I will remember.');
    expect(parts.frozenHtml + parts.tailHtml).not.toContain('&lt;fact');
    expect(parts.frozenHtml + parts.tailHtml).not.toContain('preference');
  });

  it('preserves <fact> examples inside fenced code blocks', () => {
    const input = 'Example:\n```xml\n<fact type="identity">kept</fact>\n```\nDone.';
    expect(stripStreamingFactMarks(input)).toBe(input);
  });
});
