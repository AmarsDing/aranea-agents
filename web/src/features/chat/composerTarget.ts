// 输入框「交给谁」：默认交给精灵（和原来一样）；也可以直接交给编码工具（不经精灵，挂在这段对话下），
// 或交给同事 / 团队（作为这段对话的下一步）。选过编码工具的对话记住它，直到改回。样稿：
// docs/aranea-agents/design/assets/2026-12-08-composer-dispatch-bar/index.html
import { listDispatchTargets } from '../coding/api';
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

export type ComposerTarget = { kind: 'spirit' } | ToolTarget | PeerTarget;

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
