import { describe, expect, it } from 'vitest';
import { legacyLibraryPreset, resolveMemoryCenterTab } from '../memoryCenterTabs';

describe('resolveMemoryCenterTab', () => {
  it('keeps ops for platform admins', () => {
    expect(resolveMemoryCenterTab('ops', true)).toBe('ops');
  });

  it('falls ops back to the decision inbox for non-admins', () => {
    expect(resolveMemoryCenterTab('ops', false)).toBe('inbox');
  });

  it('accepts the five new views', () => {
    for (const tab of ['overview', 'library', 'inbox', 'recall'] as const) {
      expect(resolveMemoryCenterTab(tab, false)).toBe(tab);
    }
  });

  it('maps the seven legacy tab names onto the new views', () => {
    expect(resolveMemoryCenterTab('panorama', false)).toBe('overview');
    expect(resolveMemoryCenterTab('browse', true)).toBe('library');
    expect(resolveMemoryCenterTab('graph', true)).toBe('library');
    expect(resolveMemoryCenterTab('notes', false)).toBe('library');
    expect(resolveMemoryCenterTab('governance', false)).toBe('inbox');
    expect(resolveMemoryCenterTab('pending', false)).toBe('inbox');
  });

  it('falls unknown tabs back to the overview', () => {
    expect(resolveMemoryCenterTab('unknown', true)).toBe('overview');
    expect(resolveMemoryCenterTab('', false)).toBe('overview');
  });
});

describe('legacyLibraryPreset', () => {
  it('turns the old graph tab into the graph display and notes into a kind filter', () => {
    expect(legacyLibraryPreset('graph')).toEqual({ display: 'graph' });
    expect(legacyLibraryPreset('notes')).toEqual({ kind: 'note' });
    expect(legacyLibraryPreset('browse')).toEqual({});
  });
});
