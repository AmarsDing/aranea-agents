// 输入框「交给谁」：默认交给精灵（和原来一样）；也可以直接交给编码工具（不经精灵，挂在这段对话下），
// 或交给同事 / 团队（作为这段对话的下一步）。选过编码工具的对话记住它，直到改回。样稿：
// docs/aranea-agents/design/assets/2026-12-08-composer-dispatch-bar/index.html
import { listAgents } from '../agents/api';
import { listDispatchTargets } from '../coding/api';
import { SPIRIT_AGENT_KEY } from '../spirit/types';
import { listTeams } from '../teams/api';
import type { CodingProject, DispatchTarget } from '../../services/kratos/agentbridge/v1';

export type ToolTarget = {
  kind: 'tool';
  agentKey: string;
  name: string;
  /** 运行台的工具 id（取可选模型用）；空 = 不能在这里选模型 */
  presetId: string;
  project: string;
  /** 空 = 服务端按项目定（Git 项目建隔离工作树） */
  workspaceMode: string;
  permission: string;
  permissionModes: string[];
  model: string;
  effort: string;
};

export type PeerTarget = { kind: 'agent' | 'team'; id: string; key: string; name: string };
export type FlowTarget = {
  kind: 'flow';
  graphId: string;
  name: string;
  inputKeys: string[];
  requiredFields: string[];
  state: Record<string, string>;
};
export type PeerCatalogItem = PeerTarget & { icon: string; overview: string };
export type PeerCatalog = { spiritIcon: string; spiritOverview: string; peers: PeerCatalogItem[] };

export type ComposerTarget = { kind: 'spirit' } | ToolTarget | PeerTarget | FlowTarget;

export const SPIRIT_TARGET: ComposerTarget = { kind: 'spirit' };

const KEY = 'aranea.composer.to.';
const LAST_PROJECT = 'aranea.composer.lastProject';

const str = (v: unknown) => (typeof v === 'string' ? v : '');

/** 读一段对话记住的「交给谁」；没有或坏了 = 精灵 */
export function loadTarget(sessionId?: string): ComposerTarget {
  if (!sessionId || typeof localStorage === 'undefined') return SPIRIT_TARGET;
  try {
    const raw = JSON.parse(localStorage.getItem(KEY + sessionId) ?? 'null') as Record<string, unknown> | null;
    if (raw?.kind === 'tool' && str(raw.agentKey)) {
      return {
        kind: 'tool',
        agentKey: str(raw.agentKey),
        name: str(raw.name) || str(raw.agentKey),
        presetId: str(raw.presetId),
        project: str(raw.project),
        workspaceMode: str(raw.workspaceMode),
        permission: str(raw.permission),
        permissionModes: Array.isArray(raw.permissionModes) ? raw.permissionModes.map(str).filter(Boolean) : [],
        model: str(raw.model),
        effort: str(raw.effort),
      };
    }
    if ((raw?.kind === 'agent' || raw?.kind === 'team') && str(raw.id)) {
      return { kind: raw.kind, id: str(raw.id), key: str(raw.key), name: str(raw.name) || str(raw.id) };
    }
    if (raw?.kind === 'flow' && str(raw.graphId)) {
      const rawState =
        raw.state && typeof raw.state === 'object' && !Array.isArray(raw.state)
          ? Object.fromEntries(
              Object.entries(raw.state as Record<string, unknown>).map(([k, v]) => [k, str(v)]),
            )
          : {};
      return {
        kind: 'flow',
        graphId: str(raw.graphId),
        name: str(raw.name) || str(raw.graphId),
        inputKeys: Array.isArray(raw.inputKeys) ? raw.inputKeys.map(str).filter(Boolean) : ['user_input', 'input'],
        requiredFields: Array.isArray(raw.requiredFields) ? raw.requiredFields.map(str).filter(Boolean) : [],
        state: rawState,
      };
    }
  } catch {
    /* 坏数据按精灵处理 */
  }
  return SPIRIT_TARGET;
}

/** 记住这段对话的「交给谁」；改回精灵就清掉 */
export function saveTarget(sessionId: string | undefined, target: ComposerTarget) {
  if (!sessionId || typeof localStorage === 'undefined') return;
  if (target.kind === 'spirit') localStorage.removeItem(KEY + sessionId);
  else localStorage.setItem(KEY + sessionId, JSON.stringify(target));
  if (target.kind === 'tool' && target.project) localStorage.setItem(LAST_PROJECT, target.project);
}

export function lastProject(): string {
  return typeof localStorage === 'undefined' ? '' : (localStorage.getItem(LAST_PROJECT) ?? '');
}

/** 选中一个编码工具时的初始选择：工具自己的模型 / 档位，上次用的项目 */
export function toolTargetOf(t: DispatchTarget, projects: CodingProject[]): ToolTarget {
  const modes = (t.permissionModes ?? []).filter(Boolean);
  const last = lastProject();
  const project = projects.some((p) => p.name === last) ? last : (projects[0]?.name ?? '');
  const perm = t.permissionMode && modes.includes(t.permissionMode) ? t.permissionMode : (modes[0] ?? '');
  return {
    kind: 'tool',
    agentKey: t.agentKey ?? '',
    name: t.displayName || t.agentKey || '',
    presetId: t.presetId ?? '',
    project,
    workspaceMode: '',
    permission: perm,
    permissionModes: modes,
    model: t.model ?? '',
    effort: t.effort ?? '',
  };
}

// 可派编码工具与项目：几个下拉共用，30 秒内不重复取
let cache: { at: number; data: Promise<Awaited<ReturnType<typeof listDispatchTargets>>> } | null = null;

export function loadDispatchData(force = false) {
  if (!cache || force || Date.now() - cache.at > 30_000) {
    const data = listDispatchTargets();
    cache = { at: Date.now(), data };
    data.catch(() => {
      cache = null;
    });
  }
  return cache.data;
}

/** 测试用：清掉缓存 */
export function resetDispatchDataCache() {
  cache = null;
}

function teamOverviewOf(tm: { task_description?: string; definition_json?: string }): string {
  const taskDesc = tm.task_description?.trim();
  if (taskDesc) return taskDesc;
  if (!tm.definition_json) return '';
  try {
    const parsed = JSON.parse(tm.definition_json) as { description?: unknown };
    return typeof parsed?.description === 'string' ? parsed.description.trim() : '';
  } catch {
    return '';
  }
}

/** 读取可交给的同事（Agent）与团队（含头像与能力概述），以及精灵自身的头像与概述 */
export async function loadPeerCatalog(): Promise<PeerCatalog> {
  const [agents, teams] = await Promise.all([listAgents({}).catch(() => []), listTeams().catch(() => [])]);
  const spirit = agents.find((a) => a.agent_key === SPIRIT_AGENT_KEY);
  return {
    spiritIcon: spirit?.icon ?? '',
    spiritOverview: spirit?.agent_description?.trim() || '',
    peers: [
      ...agents
        .filter((a) => a.agent_key !== SPIRIT_AGENT_KEY)
        .map((a) => ({
          kind: 'agent' as const,
          id: a.id,
          key: a.agent_key,
          name: a.display_name || a.agent_key,
          icon: a.icon ?? '',
          overview: a.agent_description?.trim() || a.variant_description?.trim() || '',
        })),
      ...teams.map((tm) => ({
        kind: 'team' as const,
        id: tm.id,
        key: '',
        name: tm.display_name || tm.team_key || tm.id,
        icon: '',
        overview: teamOverviewOf(tm),
      })),
    ],
  };
}
