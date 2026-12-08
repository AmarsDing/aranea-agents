import { describe, expect, it } from 'vitest';
import { parseMemoryCenterDeepLink } from '../memoryCenterDeepLink';

describe('parseMemoryCenterDeepLink', () => {
  it('defaults to the overview when the query is empty', () => {
    const link = parseMemoryCenterDeepLink({}, false);
    expect(link.tab).toBe('overview');
    expect(link.display).toBe('');
    expect(link.agentId).toBeNull();
  });

  it('falls ops back to the decision inbox for non-admins', () => {
    expect(parseMemoryCenterDeepLink({ tab: 'ops' }, false).tab).toBe('inbox');
    expect(parseMemoryCenterDeepLink({ tab: 'ops' }, true).tab).toBe('ops');
  });

  it('opens the library list with the fact id as keyword when factId is set', () => {
    const link = parseMemoryCenterDeepLink(
      { tab: 'governance', factId: 'fact-1', agentId: 'a1', sessionId: 's1' },
      false,
    );
    expect(link.tab).toBe('library');
    expect(link.display).toBe('list');
    expect(link.factId).toBe('fact-1');
    expect(link.keyword).toBe('fact-1');
    expect(link.clearFactStatus).toBe(true);
    expect(link.agentId).toBe('a1');
    expect(link.sessionId).toBe('s1');
  });

  it('routes the old layer parameter to the matching view', () => {
    expect(parseMemoryCenterDeepLink({ layer: 'L0' }, false).tab).toBe('recall');
    expect(parseMemoryCenterDeepLink({ tab: 'panorama', layer: 'L1' }, false).tab).toBe('recall');
    expect(parseMemoryCenterDeepLink({ layer: 'L2' }, false)).toMatchObject({ tab: 'library', display: 'timeline' });
    expect(parseMemoryCenterDeepLink({ layer: 'L3' }, false)).toMatchObject({ tab: 'library', display: 'list' });
    expect(parseMemoryCenterDeepLink({ layer: 'L4' }, true)).toMatchObject({ tab: 'library', display: 'graph' });
  });

  it('keeps old graph and notes links working', () => {
    expect(parseMemoryCenterDeepLink({ tab: 'graph' }, false)).toMatchObject({ tab: 'library', display: 'graph' });
    expect(parseMemoryCenterDeepLink({ tab: 'notes' }, false)).toMatchObject({ tab: 'library', kind: 'note' });
  });

  it('opens the library list for a keyword search', () => {
    expect(parseMemoryCenterDeepLink({ q: '总经理' }, false)).toMatchObject({ tab: 'library', keyword: '总经理' });
  });
});
