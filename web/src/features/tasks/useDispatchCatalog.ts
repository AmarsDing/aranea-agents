/**
 * 统一「派给谁」目录（新建任务弹框 & 任务卡片派发菜单 & 任务详情抽屉共用）：
 * 1. 顶部默认：精灵 · 自动安排（Spirit Agent）
 * 2. 编码工具（直接派，不经精灵）：Claude Code / CodeBuddy / Codex / Cursor CLI / 豆包 CLI / Gemini CLI 等（含图标、推荐标、就绪态、项目列表）
 * 3. 公司与部门级联组织树：公司 → 总经理 / 部门（悬停展开「部门主管」与部门下每一位具体人员）
 * 4. 独立管家与协作团队：未归入公司树的独立 Agent 与 Team
 */
import { ref } from 'vue';
import { listAgents } from '../agents/api';
import { fetchOrgGraph } from '../ceoboard/company';
import { lastProject, loadDispatchData } from '../chat/composerTarget';
import { flowInputs } from '../conversations/assign';
import { toolIcon } from '../fleet/toolIcons';
import { listGraphs } from '../graph/api';
import { SPIRIT_AGENT_KEY } from '../spirit/types';
import { listTeams } from '../teams/api';
import type { Recipient } from '../today/command';
import type { CodingProject, DispatchTarget } from '../../services/kratos/agentbridge/v1';

export type ToolStatusTone = 'ok' | 'watch' | 'alert' | 'off';

export interface CatalogToolItem {
  recipient: Recipient;
  raw: DispatchTarget;
  logoSrc: string;
  recommended: boolean;
  busy: boolean;
  statusTone: ToolStatusTone;
  statusKey: 'ready' | 'busy' | 'need_login' | 'need_trust' | 'need_api_key' | 'unknown';
}

export interface CatalogPersonItem {
  recipient: Recipient;
  position: string;
  overview: string;
  isLead: boolean;
}

export interface CatalogDeptItem {
  id: string;
  name: string;
  companyName: string;
  lead: CatalogPersonItem | null;
  members: CatalogPersonItem[];
  totalCount: number;
}

export interface CatalogCompanyItem {
  id: string;
  name: string;
  domain: string;
  ceo: CatalogPersonItem | null;
  depts: CatalogDeptItem[];
}

export type TeamModeKey =
  | 'sequential'
  | 'parallel'
  | 'coordinator'
  | 'critic_loop'
  | 'swarm'
  | 'adaptive'
  | 'team';

export interface CatalogTeamItem extends CatalogPersonItem {
  modeKey: TeamModeKey;
  memberCount: number;
  hasActiveRun: boolean;
}

export interface CatalogFlowItem {
  recipient: Recipient;
  description: string;
  stepCount: number;
  hasApproval: boolean;
  requiredFields: string[];
}

export interface DispatchCatalogSnapshot {
  spirit: CatalogPersonItem | null;
  tools: CatalogToolItem[];
  projects: CodingProject[];
  defaultProject: string;
  companies: CatalogCompanyItem[];
  standaloneAgents: CatalogPersonItem[];
  teams: CatalogTeamItem[];
  flows: CatalogFlowItem[];
}

const KNOWN_TOOL_IDS = [
  'claude',
  'codebuddy',
  'codex',
  'cursor',
  'doubao',
  'gemini',
  'deepseek',
  'qwen',
  'qoder',
  'trae',
  'grok',
  'copilot',
  'kimi',
  'opencode',
  'amp',
  'droid',
] as const;

const TOOL_KEY_ALIAS: Record<string, string> = {
  cc: 'claude',
  claude_code: 'claude',
  cx: 'codex',
  wb: 'codebuddy',
  workbuddy: 'codebuddy',
  ds: 'deepseek',
  gk: 'grok',
  tr: 'trae',
};

function assetUrl(relPath: string): string {
  if (!relPath) return '';
  if (/^(https?:|data:|\/)/.test(relPath)) return relPath;
  const base = import.meta.env.BASE_URL || '/';
  return `${base.endsWith('/') ? base : `${base}/`}${relPath}`;
}

export function resolveToolLogoSrc(a: Pick<DispatchTarget, 'agentKey' | 'presetId' | 'displayName'>): string {
  const key = a.agentKey ?? '';
  if (a.presetId) {
    const direct = toolIcon(a.presetId);
    if (direct) return assetUrl(direct);
  }
  const bare = key.replace(/^(fleet:|cli_)/, '').toLowerCase();
  const aliased = TOOL_KEY_ALIAS[bare] ?? bare;
  const byKey = toolIcon(aliased);
  if (byKey) return assetUrl(byKey);
  const haystack = `${bare} ${(a.displayName ?? '').toLowerCase()}`;
  for (const id of KNOWN_TOOL_IDS) {
    if (haystack.includes(id)) {
      const hit = toolIcon(id);
      if (hit) return assetUrl(hit);
    }
  }
  return '';
}

function classifyToolStatus(a: DispatchTarget): {
  tone: ToolStatusTone;
  key: CatalogToolItem['statusKey'];
} {
  if ((a.activeTasks ?? 0) >= 2) {
    return { tone: 'alert', key: 'busy' };
  }
  switch (a.readiness) {
    case 'ready':
      return { tone: 'ok', key: 'ready' };
    case 'need_login':
      return { tone: 'watch', key: 'need_login' };
    case 'need_trust':
      return { tone: 'watch', key: 'need_trust' };
    case 'need_api_key':
      return { tone: 'watch', key: 'need_api_key' };
    default:
      return { tone: 'off', key: 'unknown' };
  }
}

function parseTeamMeta(tm: {
  task_description?: string;
  definition_json?: string;
}): { overview: string; modeKey: TeamModeKey; memberCount: number } {
  const direct = (tm.task_description || '').trim();
  let descFromJson = '';
  let modeKey: TeamModeKey = 'team';
  let memberCount = 0;

  if (tm.definition_json) {
    try {
      const parsed = JSON.parse(tm.definition_json) as {
        description?: unknown;
        mode?: unknown;
        members?: Array<{ enabled?: boolean }>;
      };
      if (typeof parsed?.description === 'string') descFromJson = parsed.description.trim();
      const rawMode = typeof parsed?.mode === 'string' ? parsed.mode.trim().toLowerCase() : '';
      if (
        rawMode === 'sequential' ||
        rawMode === 'parallel' ||
        rawMode === 'coordinator' ||
        rawMode === 'critic_loop' ||
        rawMode === 'swarm' ||
        rawMode === 'adaptive'
      ) {
        modeKey = rawMode;
      }
      if (Array.isArray(parsed?.members)) {
        memberCount = parsed.members.filter((m) => m && m.enabled !== false).length;
      }
    } catch {
      /* ignore invalid definition_json */
    }
  }
  return {
    overview: direct || descFromJson,
    modeKey,
    memberCount,
  };
}

async function fetchAllCatalogAgents() {
  const pageSize = 500;
  const first = await listAgents({ limit: pageSize, offset: 0 });
  if (first.length < pageSize) return first;
  const out = [...first];
  for (let offset = pageSize; offset < 2500; offset += pageSize) {
    const batch = await listAgents({ limit: pageSize, offset });
    out.push(...batch);
    if (batch.length < pageSize) break;
  }
  return out;
}

function stripCompanySuffix(name: string, companyName: string): string {
  const raw = name.trim();
  const co = companyName.trim();
  if (!co || raw === co) return raw;
  const escaped = co.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return (
    raw
      .replace(new RegExp(`\\s*[-·—_|:：]+\\s*${escaped}$`), '')
      .replace(new RegExp(`^${escaped}\\s*[-·—_|:：]+\\s*`), '')
      .trim() || raw
  );
}

const catalogRef = ref<DispatchCatalogSnapshot | null>(null);
const catalogLoading = ref(false);
const catalogError = ref('');
let inflight: Promise<DispatchCatalogSnapshot | null> | null = null;
let loadedAt = 0;
const CATALOG_TTL_MS = 30_000;

export function resetDispatchCatalogCache() {
  catalogRef.value = null;
  catalogError.value = '';
  inflight = null;
  loadedAt = 0;
}

export function useDispatchCatalog() {
  async function ensureCatalog(force = false): Promise<DispatchCatalogSnapshot | null> {
    if (!force && catalogRef.value && Date.now() - loadedAt < CATALOG_TTL_MS) {
      return catalogRef.value;
    }
    if (inflight) return inflight;

    catalogLoading.value = true;
    catalogError.value = '';
    inflight = (async () => {
      try {
        const [agentsRes, teamsRes, dispatchRes, orgRes, graphsRes] = await Promise.allSettled([
          fetchAllCatalogAgents(),
          listTeams(),
          loadDispatchData(force),
          fetchOrgGraph(),
          listGraphs(100),
        ]);

        const agents = agentsRes.status === 'fulfilled' ? agentsRes.value : [];
        const teams = teamsRes.status === 'fulfilled' ? teamsRes.value : [];
        const dispatchData = dispatchRes.status === 'fulfilled' ? dispatchRes.value : null;
        const orgData = orgRes.status === 'fulfilled' ? orgRes.value : null;
        const rawGraphs = graphsRes.status === 'fulfilled' ? (graphsRes.value?.items ?? []) : [];

        if (
          agentsRes.status === 'rejected' &&
          teamsRes.status === 'rejected' &&
          dispatchRes.status === 'rejected'
        ) {
          catalogError.value = 'load_failed';
          return null;
        }

        const agentMap = new Map<
          string,
          { id: string; key: string; name: string; icon: string; overview: string }
        >();
        for (const ag of agents) {
          if (!ag.id || ag.status === 'inactive') continue;
          agentMap.set(ag.id, {
            id: ag.id,
            key: ag.agent_key || '',
            name: (ag.display_name || ag.agent_key || ag.id).trim(),
            icon: ag.icon || '',
            overview: (ag.agent_description || ag.variant_description || '').trim(),
          });
        }

        // 1. 精灵默认主卡
        const spiritRaw =
          agents.find((a) => a.agent_key === SPIRIT_AGENT_KEY && a.status !== 'inactive') ??
          agents.find((a) => (a.display_name || '').includes('精灵') && a.status !== 'inactive') ??
          null;
        const spirit: CatalogPersonItem | null = spiritRaw
          ? {
              recipient: {
                kind: 'agent',
                id: spiritRaw.id,
                key: spiritRaw.agent_key,
                name: spiritRaw.display_name || '精灵助手',
                icon: spiritRaw.icon || '',
              },
              position: '默认统筹',
              overview: (spiritRaw.agent_description || '').trim(),
              isLead: true,
            }
          : null;

        // 2. 编码工具（直接派，不经精灵）
        const projects = dispatchData?.projects ?? [];
        const lastProj = lastProject().trim();
        const defaultProject =
          (lastProj && projects.some((p) => p.name === lastProj) ? lastProj : projects[0]?.name) ?? '';
        const recKey = dispatchData?.recommendedAgentKey ?? '';

        const tools: CatalogToolItem[] = (dispatchData?.agents ?? [])
          .filter((a) => a.enabled && a.agentKey)
          .map((a) => {
            const key = a.agentKey ?? '';
            const logoSrc = resolveToolLogoSrc(a);
            const st = classifyToolStatus(a);
            const name = a.displayName || key;
            return {
              recipient: {
                kind: 'tool' as const,
                id: key,
                key,
                name,
                project: defaultProject,
                icon: logoSrc,
              },
              raw: a,
              logoSrc,
              recommended: Boolean(recKey && key === recKey),
              busy: (a.activeTasks ?? 0) >= 2 || !a.enabled,
              statusTone: st.tone,
              statusKey: st.key,
            };
          });

        // 3. 公司 → 总经理 / 部门 → 部门主管 & 部门成员
        const usedAgentIds = new Set<string>();
        if (spirit) usedAgentIds.add(spirit.recipient.id);

        const companies: CatalogCompanyItem[] = [];
        for (const co of orgData?.companies ?? []) {
          let ceoItem: CatalogPersonItem | null = null;
          if (co.ceo?.id) {
            const meta = agentMap.get(co.ceo.id);
            usedAgentIds.add(co.ceo.id);
            ceoItem = {
              recipient: {
                kind: 'agent',
                id: co.ceo.id,
                key: meta?.key || co.ceo.key || '',
                name: meta?.name || co.ceo.name || `总经理-${co.name}`,
                icon: meta?.icon || '',
              },
              position: co.ceo.position || '总经理',
              overview: meta?.overview || '',
              isLead: true,
            };
          }

          const depts: CatalogDeptItem[] = [];
          for (const dept of co.depts ?? []) {
            let leadItem: CatalogPersonItem | null = null;
            if (dept.lead?.id && dept.lead.id !== co.ceo?.id) {
              const meta = agentMap.get(dept.lead.id);
              usedAgentIds.add(dept.lead.id);
              leadItem = {
                recipient: {
                  kind: 'agent',
                  id: dept.lead.id,
                  key: meta?.key || dept.lead.key || '',
                  name: stripCompanySuffix(meta?.name || dept.lead.name || `部门主管-${dept.name}`, co.name),
                  icon: meta?.icon || '',
                },
                position: dept.lead.position || '部门负责人',
                overview: meta?.overview || '',
                isLead: true,
              };
            }

            const members: CatalogPersonItem[] = [];
            for (const ag of dept.agents ?? []) {
              if (!ag.id || ag.id === co.ceo?.id || ag.id === dept.lead?.id) continue;
              const meta = agentMap.get(ag.id);
              usedAgentIds.add(ag.id);
              members.push({
                recipient: {
                  kind: 'agent',
                  id: ag.id,
                  key: meta?.key || ag.key || '',
                  name: stripCompanySuffix(meta?.name || ag.name || ag.id, co.name),
                  icon: meta?.icon || '',
                },
                position: ag.position || dept.name,
                overview: meta?.overview || '',
                isLead: false,
              });
            }

            const totalCount = (leadItem ? 1 : 0) + members.length;
            if (totalCount > 0) {
              depts.push({
                id: `${co.id}:${dept.name}`,
                name: dept.name,
                companyName: co.name,
                lead: leadItem,
                members,
                totalCount,
              });
            }
          }

          if (ceoItem || depts.length > 0) {
            const domain = co.name.includes('游戏') || co.name.toLowerCase().includes('game')
              ? 'game'
              : co.name.includes('医') || co.name.toLowerCase().includes('health')
                ? 'health'
                : co.name.includes('媒体') || co.name.includes('内容')
                  ? 'media'
                  : 'ops';
            companies.push({
              id: co.id,
              name: co.name,
              domain,
              ceo: ceoItem,
              depts,
            });
          }
        }

        // 4. 独立管家（如记忆管家、技能管家、系统管家等不在公司树内的 Agent）与协作团队
        const standaloneAgents: CatalogPersonItem[] = [];
        for (const ag of agentMap.values()) {
          if (usedAgentIds.has(ag.id)) continue;
          // 若无 orgGraph 权限，尝试把「部门主管-XXX」与普通 Agent 一并保底呈现
          standaloneAgents.push({
            recipient: {
              kind: 'agent',
              id: ag.id,
              key: ag.key,
              name: ag.name,
              icon: ag.icon,
            },
            position: '',
            overview: ag.overview,
            isLead: false,
          });
        }

        const teamItems: CatalogTeamItem[] = teams
          .filter((tm) => tm.id && tm.status !== 'inactive')
          .map((tm) => {
            const meta = parseTeamMeta(tm);
            return {
              recipient: {
                kind: 'team' as const,
                id: tm.id,
                key: tm.team_key || '',
                name: (tm.display_name || tm.team_key || tm.id).trim(),
              },
              position: '团队',
              overview: meta.overview,
              isLead: false,
              modeKey: meta.modeKey,
              memberCount: meta.memberCount,
              hasActiveRun: Boolean(tm.has_active_run),
            };
          });

        // 5. 按照流程去做（排除模板图与 Team 底层自动编译伴生图 teamId != ''）
        const executableGraphs = rawGraphs.filter((g) => g.id && !g.isTemplate);
        const standaloneGraphs = executableGraphs.filter((g) => !(g.teamId || '').trim());
        const chosenGraphs = standaloneGraphs.length > 0 ? standaloneGraphs : executableGraphs;
        const flowItems: CatalogFlowItem[] = chosenGraphs.map((g) => {
          const hasInputField = (g.stateFields ?? []).some((x) => x.name === 'input');
          const inputKeys = ['user_input', ...(hasInputField ? ['input'] : [])];
          const requiredFields = flowInputs(g.stateFields ?? []);
          const hasApproval = (g.interruptBefore?.length ?? 0) + (g.interruptAfter?.length ?? 0) > 0;
          return {
            recipient: {
              kind: 'flow' as const,
              id: g.id,
              key: g.id,
              name: (g.name || g.id).trim(),
              flowInputKeys: inputKeys,
              flowRequiredFields: requiredFields,
            },
            description: (g.description || '').trim(),
            stepCount: g.nodes?.length ?? 0,
            hasApproval,
            requiredFields,
          };
        });

        const snapshot: DispatchCatalogSnapshot = {
          spirit,
          tools,
          projects,
          defaultProject,
          companies,
          standaloneAgents,
          teams: teamItems,
          flows: flowItems,
        };
        catalogRef.value = snapshot;
        loadedAt = Date.now();
        return snapshot;
      } finally {
        catalogLoading.value = false;
        inflight = null;
      }
    })();

    return inflight;
  }

  return {
    catalog: catalogRef,
    loading: catalogLoading,
    error: catalogError,
    ensureCatalog,
  };
}
