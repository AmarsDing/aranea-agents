import type { LocationQuery } from 'vue-router';

export type AttentionLane = 'waiting' | 'running' | 'stuck' | 'review';
export type AttentionTab = 'summary' | 'runtime' | 'evidence';

export function readAttentionLocation(query: LocationQuery) {
  const rawLane = query.attentionLane;
  const lane: AttentionLane | null =
    rawLane === 'waiting' || rawLane === 'running' || rawLane === 'stuck' || rawLane === 'review' ? rawLane : null;
  const item = lane && typeof query.attentionItem === 'string' ? query.attentionItem : '';
  const rawTab = query.attentionTab;
  const tab: AttentionTab = item && (rawTab === 'runtime' || rawTab === 'evidence') ? rawTab : 'summary';
  return { lane, item, tab };
}

export function attentionQuery(lane: AttentionLane | null, item = '', tab: AttentionTab = 'summary') {
  return {
    attentionLane: lane ?? undefined,
    attentionItem: lane && item ? item : undefined,
    attentionTab: lane && item && tab !== 'summary' ? tab : undefined,
  };
}
