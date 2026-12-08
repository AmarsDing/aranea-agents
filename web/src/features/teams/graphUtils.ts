import type { TeamDefinition, TeamDefinitionGraphNode } from './types';

export function buildGraphFromDefinition(def: TeamDefinition): NonNullable<TeamDefinition['graph']> {
  const members = [...(def.members || [])].sort((a, b) => a.sort_order - b.sort_order);
  const layout = graphLayoutForMode(def.mode || 'sequential');
  const mode = def.mode || 'sequential';
  const memberIds = uniqueMemberIDs(members);
  const memberNodes: TeamDefinitionGraphNode[] = members.map((member, index) => ({
    id: memberIds[index],
    type: 'agent',
    label: member.name || member.role || `Agent ${index + 1}`,
    agent_id: member.agent_id,
    role: member.role,
    x: graphX(mode, index, members.length),
    y: graphY(mode, index, members.length),
  }));
  const nodes: TeamDefinitionGraphNode[] = [{ id: 'start', type: 'start', label: '开始', x: 0, y: 80 }, ...memberNodes];
  const hasJoin = mode === 'parallel' && memberNodes.length > 1;
  if (hasJoin) {
    nodes.push({ id: 'join', type: 'join', label: '并行汇合', x: graphEndX(mode, members.length) - 90, y: 80 });
  }
  nodes.push({ id: 'end', type: 'end', label: '结束', x: graphEndX(mode, members.length), y: 80 });
  return { version: 1, layout, nodes, edges: buildGraphEdges(mode, members, memberIds, def.synthesizer_agent_id, hasJoin) };
}

function buildGraphEdges(
  mode: string,
  members: TeamDefinition['members'],
  ids: string[],
  synthesizerAgentId?: string,
  hasJoin = false,
) {
  if (ids.length === 0) return [{ id: 'start-end', source: 'start', target: 'end', label: 'no members' }];
  if (mode === 'adaptive') {
    return [
      { id: 'start-adaptive', source: 'start', target: ids[0], label: 'select topology' },
      ...ids.slice(0, -1).map((id, index) => ({
        id: `${id}-${ids[index + 1]}`,
        source: id,
        target: ids[index + 1],
        label: 'candidate',
      })),
      { id: `${ids[ids.length - 1]}-end`, source: ids[ids.length - 1], target: 'end', label: 'final' },
    ];
  }
  if (mode === 'parallel') {
    const synthId = resolveSynthesizerMemberId(members, ids, synthesizerAgentId);
    const workerIds = synthId ? ids.filter((id) => id !== synthId) : ids;
    const downstream = synthId || 'end';
    const edges = workerIds.map((id) => ({ id: `start-${id}`, source: 'start', target: id, label: 'fan out' }));
    if (hasJoin) {
      edges.push(...workerIds.map((id) => ({ id: `${id}-join`, source: id, target: 'join', label: 'join' })));
      edges.push({ id: 'join-downstream', source: 'join', target: downstream, label: synthId ? 'synthesize' : 'finish' });
    } else {
      edges.push(...workerIds.map((id) => ({ id: `${id}-${downstream}`, source: id, target: downstream, label: synthId ? 'synthesize' : 'finish' })));
    }
    if (synthId) edges.push({ id: `${synthId}-end`, source: synthId, target: 'end', label: 'final' });
    return edges;
  }
  if (mode === 'critic_loop') {
    const edges = [{ id: `start-${ids[0]}`, source: 'start', target: ids[0], label: 'draft' }];
    for (let i = 0; i < ids.length - 1; i++)
      edges.push({
        id: `${ids[i]}-${ids[i + 1]}`,
        source: ids[i],
        target: ids[i + 1],
        label: i === 0 ? 'review' : 'revise',
      });
    if (ids.length > 1)
      edges.push({
        id: `${ids[ids.length - 1]}-${ids[0]}-loop`,
        source: ids[ids.length - 1],
        target: ids[0],
        label: 'optional loop',
      });
    edges.push({ id: `${ids[ids.length - 1]}-end`, source: ids[ids.length - 1], target: 'end', label: 'approved' });
    return edges;
  }
  return ['start', ...ids, 'end'].slice(0, -1).map((source, index, chain) => {
    const target = index === chain.length - 1 ? 'end' : chain[index + 1];
    return {
      id: `${source}-${target}`,
      source,
      target,
      label: mode === 'coordinator' && index === 0 ? 'plan' : 'next',
    };
  });
}

function uniqueMemberIDs(members: TeamDefinition['members']): string[] {
  const used = new Set<string>();
  return members.map((member, index) => {
    const base = `member-${member.sort_order || index + 1}`;
    let id = base;
    let suffix = 2;
    while (used.has(id)) {
      id = `${base}-${suffix++}`;
    }
    used.add(id);
    return id;
  });
}

function resolveSynthesizerMemberId(members: TeamDefinition['members'], ids: string[], synthesizerAgentId?: string) {
  const synthAgent = String(synthesizerAgentId || '').trim();
  if (synthAgent) {
    const idx = members.findIndex((m) => String(m.agent_id || '').trim() === synthAgent);
    if (idx >= 0) return ids[idx];
  }
  const synthIdx = members.findIndex((m) => String(m.role || '').toLowerCase() === 'synthesizer');
  if (synthIdx >= 0) return ids[synthIdx];
  return '';
}

function graphLayoutForMode(mode: string) {
  if (mode === 'adaptive') return 'adaptive';
  if (mode === 'parallel') return 'parallel';
  if (mode === 'critic_loop') return 'loop';
  if (mode === 'coordinator') return 'coordinator';
  return 'linear';
}

function graphX(mode: string, index: number, _total: number) {
  if (mode === 'parallel') return 160;
  return 160 + index * 150;
}

function graphY(mode: string, index: number, _total: number) {
  if (mode !== 'parallel') return 80;
  const offset = (index - (_total - 1) / 2) * 74;
  return 80 + offset;
}

function graphEndX(mode: string, total: number) {
  if (mode === 'parallel') return 360;
  return 160 + Math.max(total, 1) * 150;
}
