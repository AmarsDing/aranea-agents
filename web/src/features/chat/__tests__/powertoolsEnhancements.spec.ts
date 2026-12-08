import { describe, expect, it } from 'vitest';
import { evaluateLargePaste } from '../largePasteAttachment';
import { buildActiveSessionMonitor } from '../activeSessionMonitor';

describe('largePasteAttachment', () => {
  it('keeps short paste inline, converts oversized paste, and guards NaN threshold/sequence', () => {
    const small = evaluateLargePaste('short text', 2048, 1);
    expect(small.converted).toBe(false);

    const largeText = `Error: stack overflow\n${'x'.repeat(2500)}`;
    const large = evaluateLargePaste(largeText, 2048, 3);
    expect(large.converted).toBe(true);
    expect(large.filename).toBe('pasted-context-3.txt');
    expect(large.preview).toBe('Error: stack overflow');

    const safeNan = evaluateLargePaste('y'.repeat(5000), Number.NaN, -2);
    expect(safeNan.converted).toBe(true);
    expect(safeNan.filename).toBe('pasted-context-1.txt');
  });
});

describe('activeSessionMonitor', () => {
  it('hides when idle, deduplicates by id, guards NaN timestamps, and prioritizes awaiting_approval', () => {
    expect(buildActiveSessionMonitor([{ id: '1', title: 'Old', state: 'done', updatedAt: 100 }]).visible).toBe(false);

    const group = buildActiveSessionMonitor([
      { id: 'r2', title: 'Lint', state: 'running', updatedAt: Number.NaN },
      { id: 'r1', title: 'Build old', state: 'running', updatedAt: 100 },
      { id: 'r1', title: 'Build new', state: 'running', updatedAt: 200 },
      { id: 'a1', title: 'Deploy', state: 'awaiting_approval', updatedAt: 150 },
      { id: 'd1', title: 'Done', state: 'done', updatedAt: 300 },
    ]);
    expect(group.visible).toBe(true);
    expect(group.awaitingApprovalCount).toBe(1);
    expect(group.runningCount).toBe(2);
    expect(group.items[0]?.id).toBe('a1');
    expect(group.items[1]?.title).toBe('Build new');
    expect(group.items[2]?.id).toBe('r2');
  });
});
