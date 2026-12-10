/**
 * 工作台「实时动态任务面板」纯数据模型与聚合转换函数。
 *
 * 设计纪律：
 * 1. 左栏按「任务（Task）」组织，任务下只挂真正参与该任务的 Agent（头像 + 纯净角色名），绝不暴露内部 agent_id / agent_key，也不塞入待命旁观岗位。
 * 2. 每个层级只显示最核心信息，严禁跨层重复公司名、标题或把汇报文本拆成假工具节点（check_1..N）。
 * 3. 状态仅由左侧色条与简洁文字表达，不叠加重复状态点；缺失指标保持 null（界面示 —）。
 */
import type { InboxAction, InboxItemRow } from '../approval/api';
import type { Step } from '../chat/v2Types';
import type { CodingTask, CodingTaskEvent } from '../../services/kratos/agentbridge/v1/index';
import type { Board, BoardAgent, CompanyNode } from '../company/tree';
import {
  buildBridgeTurnView,
  extractUserPrompt,
  groupBridgeEvents,
  isPlaceholderStepLabel,
} from '../conversations/model';
import { toolIcon } from '../fleet/toolIcons';
import type { Session, SessionTimelineItem, SessionTreeNode } from '../session/types';
import type { DelegatedRow } from './logic';
import { codingThreadRoots } from './logic';

export type { InboxAction, InboxItemRow };

export type MissionStatus = 'running' | 'watch' | 'alert' | 'ok' | 'idle';
export type MissionOrigin = 'delegated' | 'inbox' | 'sim';
export type MissionToolKind = 'mcp' | 'skill' | 'tool' | 'pty' | 'diff' | 'gate' | 'step';
export type MissionAgentRole = 'lead' | 'dept_lead' | 'specialist' | 'coding_worker' | 'system';

export interface AgentDirectoryEntry {
  id: string;
  key: string;
  name: string;
  icon: string;
  model: string;
  contextWindow: number | null;
}

export interface MissionToolSpan {
  id: string;
  name: string;
  kind: MissionToolKind;
  status: MissionStatus;
  durationMs: number | null;
  occurredAt: string;
  inputJson: string;
  outputText: string;
  tags: string[];
}

export interface MissionChatTurn {
  id: string;
  role: 'user' | 'assistant' | 'system';
  speaker: string;
  content: string;
  createdAt: string;
  pending?: boolean;
}

export type MissionDiagnosisKind =
  | 'cron_missing_org'
  | 'cron_failed'
  | 'gm_briefing_alert'
  | 'gm_briefing'
  | 'approval_gate'
  | 'delegated_running'
  | 'delegated_stuck'
  | 'delegated_review';

export interface MissionAgentNode {
  id: string;
  /** 平台 Agent ID（仅内部拉取时间轴用，不在界面展示） */
  agentId: string;
  sessionId: string;
  codingTaskId: string;
  /** 内部路由键（仅发消息/续跑时内部透传，绝不在 UI 显示） */
  rawKey: string;
  /** 纯净展示名称（已剥离重复公司前后缀与内部下划线） */
  displayName: string;
  /** 所属部门名（部门负责人节点用） */
  deptName: string;
  /** AgentAvatarQ 用的 icon 标识（平台 Agent） */
  avatarIcon: string;
  /** 编码工具静态图标路径（如 coding-tools/tool-claude.svg） */
  toolLogoSrc: string;
  role: MissionAgentRole;
  model: string;
  status: MissionStatus;
  tokensPerSec: number | null;
  /** 当前 Agent 正在做的具体动作（已去重，不与父任务标题重复） */
  activity: string;
  progressPct: number;
  callsToday: number | null;
  costMicroUsd: number | null;
  contextRatio: number | null;
  contextUsedTokens: number | null;
  contextMaxTokens: number | null;
  totalTokens?: number | null;
  reasoning: string;
  streamLines: string[];
  /** 编码任务挂起的权限门审批 ID（用于原位批准或拒绝） */
  pendingApprovalId?: string;
  /** 同一对话线程的全部编码任务（由旧到新）；codingTaskId 始终指向最新一轮 */
  threadTaskIds?: string[];
  /** 仅存放真实工具/命令/权限门调用，不塞汇报理由占位项 */
  tools: MissionToolSpan[];
  /** 与该 Agent 的实时内嵌对话记录 */
  messages: MissionChatTurn[];
}

export interface MissionItem {
  id: string;
  origin: MissionOrigin;
  title: string;
  /** 与标题去重后的核心结论摘要 */
  summary: string;
  /** 提取自异常原文的结构化错误码（如 CRON/NOT_FOUND） */
  errorCode: string;
  /** 诊断与处置建议分类 */
  diagnosisKind: MissionDiagnosisKind;
  lineName: string;
  status: MissionStatus;
  riskLevel: 'high' | 'medium' | 'low' | '';
  source: string;
  kind: string;
  requester: string;
  createdAt: string;
  dueAt: string;
  activeSince: string;
  link: string;
  sessionLink: string;
  inboxRow: InboxItemRow | null;
  delegatedRow: DelegatedRow | null;
  reasons: string[];
  writerMode: 'model' | 'rule' | '';
  note: string;
  agents: MissionAgentNode[];
}

export interface AgentTraceSnapshot {
  sessionId?: string;
  model?: string;
  status?: MissionStatus;
  tokensPerSec?: number | null;
  pendingApprovalId?: string;
  progressPct?: number;
  contextRatio?: number | null;
  contextUsedTokens?: number | null;
  contextMaxTokens?: number | null;
  totalTokens?: number | null;
  costMicroUsd?: number | null;
  activity?: string;
  reasoning?: string;
  streamLines?: string[];
  tools?: MissionToolSpan[];
  messages?: MissionChatTurn[];
  childAgents?: MissionAgentNode[];
}

export interface BuildMissionTreeInput {
  inboxRows: readonly InboxItemRow[];
  delegatedRows: readonly DelegatedRow[];
  codingTasks: readonly CodingTask[];
  orgBoard: Board | null;
  agentByKey: ReadonlyMap<string, AgentDirectoryEntry>;
  agentById: ReadonlyMap<string, AgentDirectoryEntry>;
  traces: ReadonlyMap<string, AgentTraceSnapshot>;
}

const CODING_TOOL_META: Record<string, { name: string; iconId: string }> = {
  antigravity: { name: 'Antigravity', iconId: 'antigravity' },
  agy: { name: 'Antigravity', iconId: 'antigravity' },
  claude: { name: 'Claude Code', iconId: 'claude' },
  claude_code: { name: 'Claude Code', iconId: 'claude' },
  cc: { name: 'Claude Code', iconId: 'claude' },
  codex: { name: 'Codex', iconId: 'codex' },
  cx: { name: 'Codex', iconId: 'codex' },
  codebuddy: { name: 'WorkBuddy', iconId: 'codebuddy' },
  workbuddy: { name: 'WorkBuddy', iconId: 'codebuddy' },
  wb: { name: 'WorkBuddy', iconId: 'codebuddy' },
  cursor: { name: 'Cursor CLI', iconId: 'cursor' },
  doubao: { name: '豆包 CLI', iconId: 'doubao' },
  deepseek: { name: 'DeepSeek Harness', iconId: 'deepseek' },
  deepseek_harness: { name: 'DeepSeek Harness', iconId: 'deepseek' },
  dsh: { name: 'DeepSeek Harness', iconId: 'deepseek' },
  ds: { name: 'DeepSeek Harness', iconId: 'deepseek' },
  gemini: { name: 'Gemini CLI', iconId: 'gemini' },
  grok: { name: 'Grok', iconId: 'grok' },
  gk: { name: 'Grok', iconId: 'grok' },
  qoder: { name: 'Qoder CLI', iconId: 'qoder' },
  qwen: { name: 'Qwen CLI', iconId: 'qwen' },
  trae: { name: 'Trae', iconId: 'trae' },
  kimi: { name: 'Kimi CLI', iconId: 'kimi' },
  copilot: { name: 'Copilot CLI', iconId: 'copilot' },
  opencode: { name: 'OpenCode', iconId: 'opencode' },
  amp: { name: 'Amp', iconId: 'amp' },
  droid: { name: 'Droid', iconId: 'droid' },
};

/** 识别不可读的内部 Agent ID / 键名（如 __company_lead_xxx__、UUID、cli_xxx、下划线编码键），绝不向界面直出 */
export function isRawAgentIdentifier(value: string): boolean {
  const v = value.trim();
  if (!v) return true;
  if (v.startsWith('__') || v.endsWith('__')) return true;
  if (/^[0-9a-f]{8}-[0-9a-f]{4}-/i.test(v)) return true;
  if (/^(cli|fleet)[_:-][a-z0-9_-]+$/i.test(v)) return true;
  if (/^(ag|agent|usr|node|pos|dept|comp)[_-][a-z0-9_-]{3,}$/i.test(v)) return true;
  if (/^[a-z0-9]+([_.:-][a-z0-9]+){2,}$/i.test(v)) return true;
  return false;
}

const STRIP_COMPANY_RE_CACHE = new Map<string, [RegExp, RegExp]>();
const INBOX_CTX_CACHE = new Map<string, ParsedInboxContext>();

/** 剥离 Agent 名称中与父任务重复的公司名尾缀/前缀，并拦截裸 ID */
export function stripRedundantCompany(agentName: string, companyName: string, fallbackLabel = 'Agent'): string {
  const raw = agentName.trim();
  if (isRawAgentIdentifier(raw)) {
    return fallbackLabel && !isRawAgentIdentifier(fallbackLabel) ? fallbackLabel.trim() : 'Agent';
  }
  const co = companyName.trim();
  if (!co || raw === co) return raw;
  let pair = STRIP_COMPANY_RE_CACHE.get(co);
  if (!pair) {
    if (STRIP_COMPANY_RE_CACHE.size >= 256) STRIP_COMPANY_RE_CACHE.clear();
    const escaped = co.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    pair = [new RegExp(`^${escaped}\\s*[-·—_|:：]+\\s*`), new RegExp(`\\s*[-·—_|:：]+\\s*${escaped}$`)];
    STRIP_COMPANY_RE_CACHE.set(co, pair);
  }
  const stripped = raw.replace(pair[0], '').replace(pair[1], '').trim();
  return stripped || raw;
}

/** 将内部键映射为友好 Agent 身份与头像信息 */
export function humanizeAgentKey(
  rawKey: string,
  agentByKey: ReadonlyMap<
    string,
    { id: string; name: string; icon?: string; model?: string; contextWindow?: number | null }
  >,
  fallbackCompany = '',
): {
  id: string;
  name: string;
  avatarIcon: string;
  toolLogoSrc: string;
  model: string;
  contextWindow: number | null;
  isCodingTool: boolean;
} {
  const trimmed = rawKey.trim();
  const lower = trimmed.toLowerCase();
  const strippedToolKey = lower.replace(/^(fleet:|cli[_:-])/, '');
  const toolHit = CODING_TOOL_META[lower] ?? CODING_TOOL_META[strippedToolKey];
  if (toolHit) {
    return {
      id: '',
      name: toolHit.name,
      avatarIcon: '',
      toolLogoSrc: toolIcon(toolHit.iconId),
      model: 'ACP CLI',
      contextWindow: null,
      isCodingTool: true,
    };
  }
  if (/^(fleet:|cli[_:-])/i.test(trimmed) && strippedToolKey) {
    const label = `${strippedToolKey.charAt(0).toUpperCase()}${strippedToolKey.slice(1)} CLI`;
    return {
      id: '',
      name: label,
      avatarIcon: '',
      toolLogoSrc: toolIcon(strippedToolKey),
      model: 'ACP CLI',
      contextWindow: null,
      isCodingTool: true,
    };
  }
  const cleanFallback = fallbackCompany.trim();
  const safeFallback = cleanFallback && !isRawAgentIdentifier(cleanFallback) ? cleanFallback : '';
  if (trimmed) {
    const entry = agentByKey.get(trimmed);
    if (entry) {
      const candidateName = entry.name && !isRawAgentIdentifier(entry.name) ? entry.name : '';
      if (candidateName) {
        return {
          id: entry.id,
          name: stripRedundantCompany(candidateName, safeFallback),
          avatarIcon: entry.icon ?? '',
          toolLogoSrc: '',
          model: entry.model ?? '',
          contextWindow: entry.contextWindow ?? null,
          isCodingTool: false,
        };
      }
      return {
        id: entry.id,
        name: trimmed.startsWith('__company_lead_') ? 'GM' : safeFallback || 'Agent',
        avatarIcon: entry.icon ?? '',
        toolLogoSrc: '',
        model: entry.model ?? '',
        contextWindow: entry.contextWindow ?? null,
        isCodingTool: false,
      };
    }
    if (trimmed.startsWith('__company_lead_') && trimmed.endsWith('__')) {
      return {
        id: '',
        name: 'GM',
        avatarIcon: '',
        toolLogoSrc: '',
        model: '',
        contextWindow: null,
        isCodingTool: false,
      };
    }
  }
  if (safeFallback) {
    return {
      id: '',
      name: safeFallback,
      avatarIcon: '',
      toolLogoSrc: '',
      model: '',
      contextWindow: null,
      isCodingTool: false,
    };
  }
  return {
    id: '',
    name: !isRawAgentIdentifier(trimmed) ? trimmed : 'Agent',
    avatarIcon: '',
    toolLogoSrc: '',
    model: '',
    contextWindow: null,
    isCodingTool: false,
  };
}

interface ParsedInboxContext {
  companyId: string;
  reasons: string[];
  writerMode: 'model' | 'rule' | '';
  note: string;
}

export function parseInboxContext(contextJson: string): ParsedInboxContext {
  const trimmed = (contextJson ?? '').trim();
  if (!trimmed) return { companyId: '', reasons: [], writerMode: '', note: '' };
  const cached = INBOX_CTX_CACHE.get(trimmed);
  if (cached) return cached;
  const empty: ParsedInboxContext = { companyId: '', reasons: [], writerMode: '', note: '' };
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return empty;
    const rec = parsed as Record<string, unknown>;
    const companyId = typeof rec.company_id === 'string' ? rec.company_id.trim() : '';
    const reasons = Array.isArray(rec.reasons)
      ? rec.reasons.map((item) => String(item ?? '').trim()).filter(Boolean)
      : [];
    const writerRaw = typeof rec.writer === 'string' ? rec.writer.trim() : '';
    const writerMode = writerRaw === 'model' || writerRaw === 'rule' ? writerRaw : '';
    const note = typeof rec.note === 'string' ? rec.note.trim() : '';
    const result: ParsedInboxContext = { companyId, reasons, writerMode, note };
    if (INBOX_CTX_CACHE.size >= 512) INBOX_CTX_CACHE.clear();
    INBOX_CTX_CACHE.set(trimmed, result);
    return result;
  } catch {
    return empty;
  }
}

function splitTitleParts(title: string): { companyHint: string; roleHint: string } {
  const parts = title
    .split('·')
    .map((s) => s.trim())
    .filter(Boolean);
  if (parts.length >= 2) {
    const companyPart = parts.find((p) => p.endsWith('公司') || p.includes('Co.')) ?? ''; // i18n-exempt: matches org naming
    const otherPart = parts.find((p) => p !== companyPart) ?? parts[parts.length - 1] ?? '';
    return { companyHint: companyPart, roleHint: otherPart };
  }
  return { companyHint: '', roleHint: title.trim() };
}

function mapBoardAgentStatus(agent: BoardAgent): MissionStatus {
  if (agent.failed || agent.loop.stuck > 0) return 'alert';
  if (agent.loop.waiting > 0 || agent.loop.review > 0) return 'watch';
  if (agent.loop.running > 0) return 'running';
  if (agent.ranToday) return 'ok';
  return 'idle';
}

function buildBoardAgentNode(
  missionId: string,
  agent: BoardAgent,
  companyName: string,
  role: MissionAgentRole,
  agentById: ReadonlyMap<string, AgentDirectoryEntry>,
  traces: ReadonlyMap<string, AgentTraceSnapshot>,
  deptName = '',
): MissionAgentNode {
  const dir = agentById.get(agent.id);
  const trace = traces.get(`agent:${agent.id}`);
  const baseStatus = trace?.status ?? mapBoardAgentStatus(agent);
  const workTop = agent.workItems[0];
  const waitTop = agent.waitingItems[0];
  const rawName = (dir?.name && !isRawAgentIdentifier(dir.name) ? dir.name : '') || agent.name || '';
  const cleanName = stripRedundantCompany(
    rawName,
    companyName,
    role === 'lead' ? 'GM' : deptName || agent.position || 'Agent',
  );

  const activity = trace?.activity || workTop?.title || waitTop?.title || '';

  return {
    id: `${missionId}:ag:${agent.id}`,
    agentId: agent.id,
    sessionId: trace?.sessionId ?? '',
    codingTaskId: '',
    rawKey: agent.key,
    displayName: cleanName,
    deptName,
    avatarIcon: dir?.icon ?? '',
    toolLogoSrc: '',
    role,
    model: trace?.model || dir?.model || '—',
    status: baseStatus,
    tokensPerSec: null,
    activity,
    progressPct:
      trace?.progressPct ??
      (baseStatus === 'ok'
        ? 100
        : baseStatus === 'running'
          ? 62
          : baseStatus === 'watch'
            ? 80
            : baseStatus === 'alert'
              ? 45
              : 18),
    callsToday: agent.calls > 0 ? agent.calls : null,
    costMicroUsd: agent.costMicro > 0 ? agent.costMicro : null,
    contextRatio: trace?.contextRatio ?? null,
    contextUsedTokens: trace?.contextUsedTokens ?? null,
    contextMaxTokens: trace?.contextMaxTokens ?? dir?.contextWindow ?? null,
    reasoning: trace?.reasoning ?? '',
    streamLines: trace?.streamLines ?? [],
    tools: trace?.tools ? [...trace.tools] : [],
    messages: trace?.messages ? [...trace.messages] : [],
  };
}

function normOrgText(value: string): string {
  return value.replace(/\s+/g, '').toLowerCase();
}

interface CompanyIndex {
  byId: Map<string, CompanyNode>;
  byAgentKey: Map<string, CompanyNode>;
  byNormName: Array<{ normName: string; company: CompanyNode }>;
}

function buildCompanyIndex(board: Board | null): CompanyIndex | null {
  if (!board || board.companies.length === 0) return null;
  const byId = new Map<string, CompanyNode>();
  const byAgentKey = new Map<string, CompanyNode>();
  const byNormName: Array<{ normName: string; company: CompanyNode }> = [];
  for (const c of board.companies) {
    if (c.id) byId.set(c.id, c);
    if (c.ceo?.key && !byAgentKey.has(c.ceo.key)) byAgentKey.set(c.ceo.key, c);
    for (const d of c.depts) {
      if (d.lead?.key && !byAgentKey.has(d.lead.key)) byAgentKey.set(d.lead.key, c);
      for (const a of d.agents) {
        if (a.key && !byAgentKey.has(a.key)) byAgentKey.set(a.key, c);
      }
    }
    if (c.name) byNormName.push({ normName: normOrgText(c.name), company: c });
  }
  return { byId, byAgentKey, byNormName };
}

function findMatchingCompanyIndexed(
  index: CompanyIndex | null,
  companyId: string,
  agentKey: string,
  title: string,
): CompanyNode | null {
  if (!index) return null;
  if (companyId) {
    const exact = index.byId.get(companyId);
    if (exact) return exact;
  }
  if (agentKey) {
    const byAgent = index.byAgentKey.get(agentKey);
    if (byAgent) return byAgent;
  }
  const normTitle = normOrgText(title);
  for (const item of index.byNormName) {
    if (item.normName && normTitle.includes(item.normName)) return item.company;
  }
  return null;
}

/** 从原始报错文本拆出错误码与干净人类可读正文 */
export function extractSummaryParts(rawSummary: string): { errorCode: string; cleanText: string } {
  const trimmed = rawSummary.trim();
  if (!trimmed) return { errorCode: '', cleanText: '' };
  const bracketMatch = /^\[([A-Z0-9_/-]{3,36})\]\s*(.*)$/i.exec(trimmed);
  if (bracketMatch) {
    const code = (bracketMatch[1] ?? '').toUpperCase();
    // 把末尾冗长裸 UUID 收敛为短标识，保留可读主干句
    const body = (bracketMatch[2] ?? '')
      .replace(/[:：]\s*[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\s*$/i, '')
      .trim();
    return { errorCode: code, cleanText: body || trimmed };
  }
  return { errorCode: '', cleanText: trimmed };
}

/** 将会话时间轴条目转换为真实工具调用与流式日志 */
export function timelineToTrace(session: Session | null, items: readonly SessionTimelineItem[]): AgentTraceSnapshot {
  const tools: MissionToolSpan[] = [];
  const streamLines: string[] = [];
  let latestReasoning = session?.summary ?? '';

  for (const item of items) {
    const isToolLike = item.kind === 'tool' || item.kind === 'skill' || item.kind === 'mcp';
    if (isToolLike) {
      const stLower = item.status.toLowerCase();
      const spanStatus: MissionStatus =
        stLower.includes('fail') || stLower.includes('err')
          ? 'alert'
          : stLower.includes('run') || stLower.includes('pend')
            ? 'running'
            : stLower.includes('wait')
              ? 'watch'
              : 'ok';
      tools.push({
        id: item.id || `tl-${tools.length}`,
        name: item.title || item.subtitle || item.kind,
        kind: item.kind === 'mcp' ? 'mcp' : item.kind === 'skill' ? 'skill' : 'tool',
        status: spanStatus,
        durationMs: item.duration_ms > 0 ? item.duration_ms : null,
        occurredAt: item.occurred_at,
        inputJson: item.detail_json || '',
        outputText: item.preview || item.content_markdown || item.subtitle || '',
        tags: item.tags ?? [],
      });
    } else if (item.preview || item.content_markdown) {
      const text = (item.preview || item.content_markdown).trim();
      if (text) {
        latestReasoning = text.slice(0, 360);
        const first = text.split(/\r?\n/)[0] ?? '';
        if (first) streamLines.push(first.slice(0, 140));
      }
    }
  }

  const ratio =
    session && session.context_used_ratio > 0
      ? Math.min(1, session.context_used_ratio)
      : session?.context_used_tokens && session?.last_context_window_tokens
        ? Math.min(1, session.context_used_tokens / session.last_context_window_tokens)
        : null;

  const sStatus: string = session?.status ?? '';
  const mappedStatus: MissionStatus | undefined =
    sStatus === 'running'
      ? 'running'
      : sStatus === 'awaiting_confirmation' || sStatus === 'waiting'
        ? 'watch'
        : sStatus === 'interrupted' || sStatus === 'failed'
          ? 'alert'
          : sStatus === 'completed'
            ? 'ok'
            : undefined;

  const pct = session?.progress_pct ?? 0;

  return {
    model: session?.model || undefined,
    status: mappedStatus,
    progressPct: pct > 0 ? pct : undefined,
    contextRatio: ratio,
    contextUsedTokens: session?.context_used_tokens ?? null,
    contextMaxTokens: session?.last_context_window_tokens ?? null,
    totalTokens: session && session.total_tokens > 0 ? session.total_tokens : null,
    costMicroUsd: session && session.total_cost_micro_usd > 0 ? session.total_cost_micro_usd : null,
    activity: session?.execution_stage || tools.at(-1)?.name || undefined,
    reasoning: latestReasoning,
    streamLines: streamLines.slice(-8),
    tools: tools.slice(-12),
  };
}

/** 将递归子会话树展开为子 Agent 节点列表 */
export function sessionTreeToAgents(
  missionId: string,
  root: SessionTreeNode,
  agentByKey: ReadonlyMap<string, AgentDirectoryEntry>,
  agentById: ReadonlyMap<string, AgentDirectoryEntry>,
  traces: ReadonlyMap<string, AgentTraceSnapshot>,
): MissionAgentNode[] {
  const out: MissionAgentNode[] = [];
  const visit = (node: SessionTreeNode, depth: number) => {
    const s = node.session;
    if (s.id) {
      const key = s.member_agent_key || '';
      const byId = s.agent_id ? agentById.get(s.agent_id) : undefined;
      const resolved = byId
        ? {
            id: byId.id,
            name: byId.name,
            avatarIcon: byId.icon,
            toolLogoSrc: '',
            model: byId.model,
            contextWindow: byId.contextWindow,
          }
        : humanizeAgentKey(key, agentByKey, s.member_role || s.title);
      const trace = traces.get(`session:${s.id}`);
      const rawStatus: string = s.status ?? '';
      const st: MissionStatus =
        trace?.status ??
        (rawStatus === 'running'
          ? 'running'
          : rawStatus === 'awaiting_confirmation' || rawStatus === 'waiting'
            ? 'watch'
            : rawStatus === 'interrupted' || rawStatus === 'failed'
              ? 'alert'
              : rawStatus === 'completed'
                ? 'ok'
                : 'idle');
      const spct = s.progress_pct ?? 0;
      out.push({
        id: `${missionId}:sess:${s.id}`,
        agentId: s.agent_id || resolved.id,
        sessionId: s.id,
        codingTaskId: '',
        rawKey: key,
        displayName: s.member_role || resolved.name || s.title || 'Agent',
        deptName: '',
        avatarIcon: resolved.avatarIcon,
        toolLogoSrc: resolved.toolLogoSrc,
        role: depth === 0 ? 'lead' : 'specialist',
        model: trace?.model || s.model || resolved.model || '—',
        status: st,
        tokensPerSec: null,
        activity: trace?.activity || s.execution_stage || s.summary || '',
        progressPct: trace?.progressPct ?? (spct > 0 ? spct : st === 'ok' ? 100 : st === 'running' ? 58 : 0),
        callsToday: s.tool_call_count + s.mcp_call_count + s.skill_call_count || null,
        costMicroUsd: s.total_cost_micro_usd > 0 ? s.total_cost_micro_usd : null,
        contextRatio: trace?.contextRatio ?? (s.context_used_ratio > 0 ? Math.min(1, s.context_used_ratio) : null),
        contextUsedTokens: trace?.contextUsedTokens ?? s.context_used_tokens ?? null,
        contextMaxTokens: trace?.contextMaxTokens ?? s.last_context_window_tokens ?? resolved.contextWindow ?? null,
        totalTokens: trace?.totalTokens ?? (s.total_tokens > 0 ? s.total_tokens : null),
        reasoning: trace?.reasoning || s.summary || '',
        streamLines: trace?.streamLines ?? [],
        tools: trace?.tools ?? [],
        messages: trace?.messages ?? [],
      });
    }
    for (const child of node.children ?? []) visit(child, depth + 1);
  };
  visit(root, 0);
  return out;
}

/** 估算流式增量文本的近似 Token 数（兼顾中文/英文/代码混合场景） */
export function estimateTextTokens(text: string): number {
  if (!text) return 0;
  let cjk = 0;
  let other = 0;
  for (let i = 0; i < text.length; i += 1) {
    const code = text.charCodeAt(i);
    if (code >= 0x4e00 && code <= 0x9fff) cjk += 1;
    else other += 1;
  }
  return Math.max(1, Math.round(cjk * 0.65 + other * 0.25));
}

function stringifyStepPayload(val: unknown): string {
  if (val == null) return '';
  if (typeof val === 'string') return val.trim();
  try {
    return JSON.stringify(val, null, 2);
  } catch {
    return String(val);
  }
}

/** 将 WebSocket v2 实时 Step 事件转换为面板工具/权限门调用节点 */
export function v2StepToToolSpan(step: Step): MissionToolSpan | null {
  const toolName = (step.ToolName ?? '').trim();
  const isGate = step.Kind === 'confirm' || step.Status === 'tool_blocked' || step.Status === 'awaiting_input';
  if (!toolName && step.Kind !== 'action' && !isGate) return null;

  const name = toolName || (isGate ? 'permission_gate' : (step.Content ?? '').trim().slice(0, 48) || 'tool_call');
  const lower = name.toLowerCase();
  const kind: MissionToolKind = isGate
    ? 'gate'
    : lower.startsWith('mcp:') || lower.startsWith('mcp_')
      ? 'mcp'
      : lower.startsWith('skill:') || lower.startsWith('skill_')
        ? 'skill'
        : lower.includes('bash') || lower.includes('pty') || lower.includes('shell') || lower.includes('exec')
          ? 'pty'
          : lower.includes('edit') || lower.includes('write') || lower.includes('patch')
            ? 'diff'
            : 'tool';

  const status: MissionStatus =
    step.Status === 'failed' || Boolean(step.ToolErrorCode)
      ? 'alert'
      : isGate
        ? 'watch'
        : step.Status === 'running' || step.Status === 'tool_running' || step.Status === 'pending'
          ? 'running'
          : 'ok';

  let durationMs: number | null = step.ToolDurationMs > 0 ? step.ToolDurationMs : null;
  if (durationMs === null && step.StartedAt) {
    const startMs = new Date(step.StartedAt).getTime();
    const endMs = step.CompletedAt ? new Date(step.CompletedAt).getTime() : Date.now();
    if (Number.isFinite(startMs) && Number.isFinite(endMs) && endMs > startMs) {
      durationMs = Math.round(endMs - startMs);
    }
  }

  return {
    id: step.ID || step.ToolCallID || `step-${step.Seq}`,
    name,
    kind,
    status,
    durationMs,
    occurredAt: step.StartedAt || step.UpdatedAt || '',
    inputJson: stringifyStepPayload(step.ToolArgs),
    outputText: stringifyStepPayload(step.ToolResult) || (step.Content ?? '').trim(),
    tags: step.ToolErrorCode ? [step.ToolErrorCode] : [],
  };
}

/** 将 ACP 编程任务事件转换为工具/步骤快照（自动推算步骤耗时与活跃流式速率） */
export function codingEventsToTrace(task: CodingTask | null, events: readonly CodingTaskEvent[]): AgentTraceSnapshot {
  const tools: MissionToolSpan[] = [];
  const streamLines: string[] = [];
  let reasoning = task?.summary || task?.prompt || '';
  const nowMs = Date.now();
  let recentTokens = 0;
  let estTotalTokens = task?.prompt ? estimateTextTokens(task.prompt) : 0;
  let earliestRecentMs = Number.POSITIVE_INFINITY;

  for (let i = 0; i < events.length; i += 1) {
    const ev = events[i]!;
    const kind = (ev.kind ?? '').toLowerCase();
    const title = (ev.title ?? '').trim();
    const text = (ev.text ?? '').trim();
    if (kind === 'heartbeat') continue;

    if (text || title) {
      estTotalTokens += estimateTextTokens(text || title);
    }
    const evMs = ev.createdAt ? new Date(ev.createdAt).getTime() : NaN;
    if (Number.isFinite(evMs) && nowMs - evMs <= 6_000 && (text || title)) {
      recentTokens += estimateTextTokens(text || title);
      if (evMs < earliestRecentMs) earliestRecentMs = evMs;
    }

    if (kind.includes('tool') || kind.includes('plan') || kind.includes('perm') || kind.includes('err')) {
      const isLast = i === events.length - 1;
      const spanStatus: MissionStatus = kind.includes('err')
        ? 'alert'
        : kind.includes('perm')
          ? 'watch'
          : task?.status === 'running' && isLast
            ? 'running'
            : 'ok';

      let durationMs: number | null = null;
      if (Number.isFinite(evMs)) {
        const nextEv = events[i + 1];
        const nextMs = nextEv?.createdAt
          ? new Date(nextEv.createdAt).getTime()
          : spanStatus === 'running'
            ? nowMs
            : NaN;
        if (Number.isFinite(nextMs) && nextMs > evMs) {
          durationMs = Math.round(nextMs - evMs);
        }
      }

      const firstDetail = (text.split(/\r?\n/)[0] ?? '').trim();
      const cleanName = !isPlaceholderStepLabel(title)
        ? title
        : firstDetail && !isPlaceholderStepLabel(firstDetail)
          ? firstDetail
          : kind.includes('perm')
            ? 'permission_gate'
            : kind.includes('plan')
              ? 'plan'
              : 'tool_exec';

      const prevTool = tools[tools.length - 1];
      if (
        prevTool &&
        prevTool.name === cleanName &&
        cleanName === 'tool_exec' &&
        prevTool.status === spanStatus
      ) {
        if (durationMs !== null) {
          prevTool.durationMs = (prevTool.durationMs ?? 0) + durationMs;
        }
        continue;
      }

      tools.push({
        id: ev.id || `cev-${ev.seq ?? tools.length}`,
        name: cleanName,
        kind: kind.includes('perm') ? 'gate' : kind.includes('plan') ? 'step' : 'pty',
        status: spanStatus,
        durationMs,
        occurredAt: ev.createdAt ?? '',
        inputJson: '',
        outputText: text && !isPlaceholderStepLabel(text) ? text : '',
        tags: [kind],
      });
    } else if (text) {
      reasoning = text.slice(0, 360);
      const line = text.split(/\r?\n/)[0] ?? '';
      if (line) streamLines.push(line.slice(0, 140));
    }
  }

  if (task?.lastExcerpt) streamLines.push(task.lastExcerpt.slice(0, 160));

  const tStatus = task?.status ?? '';
  const mappedStatus: MissionStatus =
    tStatus === 'running' || tStatus === 'dispatched'
      ? 'running'
      : tStatus === 'awaiting_approval'
        ? 'watch'
        : tStatus === 'failed'
          ? 'alert'
          : tStatus === 'done'
            ? 'ok'
            : 'idle';

  let tokensPerSec: number | null = null;
  if (mappedStatus === 'running' && recentTokens > 0 && Number.isFinite(earliestRecentMs)) {
    const windowSec = Math.max(0.8, (nowMs - earliestRecentMs) / 1000);
    tokensPerSec = Math.max(1, Math.min(160, Math.round(recentTokens / windowSec)));
  }

  const turnView = buildBridgeTurnView(groupBridgeEvents([...events]), {
    live: mappedStatus === 'running',
  });

  const messages: MissionChatTurn[] = [];
  if (task?.prompt?.trim()) {
    const parsedPrompt = extractUserPrompt(task.prompt);
    const cleanPrompt = (parsedPrompt.userText || parsedPrompt.headline).slice(0, 600);
    if (cleanPrompt) {
      messages.push({
        id: `ct-prompt:${task.id ?? '0'}`,
        role: 'user',
        speaker: 'Me',
        content: cleanPrompt,
        createdAt: task.createdAt ?? '',
      });
    }
  }
  const replyText = (turnView.finalAnswer || task?.error || task?.summary || '').trim();
  if (replyText) {
    messages.push({
      id: `ct-reply:${task?.id ?? '0'}`,
      role: 'assistant',
      speaker: task?.agentKey ? humanizeAgentKey(task.agentKey, new Map()).name : 'CLI',
      content: replyText.slice(0, 4000),
      createdAt: task?.completedAt || task?.lastActiveAt || task?.createdAt || '',
    });
  }

  const rawExcerpt = (task?.lastExcerpt ?? '').trim();
  const cleanExcerpt = isPlaceholderStepLabel(rawExcerpt) ? '' : rawExcerpt;
  const cleanActivity =
    mappedStatus === 'ok'
      ? ''
      : cleanExcerpt || turnView.latestHeadline || (tools.at(-1)?.name !== 'tool_exec' ? tools.at(-1)?.name : '') || '';

  return {
    status: mappedStatus,
    tokensPerSec,
    totalTokens: estTotalTokens > 0 ? estTotalTokens : null,
    pendingApprovalId: task?.pendingApprovalId || '',
    activity: cleanActivity,
    reasoning,
    streamLines: streamLines.slice(-10),
    tools: tools.slice(-20),
    ...(messages.length > 0 ? { messages } : {}),
  };
}

export type BuildBaseMissionTreeInput = Omit<BuildMissionTreeInput, 'traces'>;

interface BaseAgentMeta {
  /** 按优先级依次查找 trace 的 key 列表 */
  traceKeys: string[];
  /** 是否为公司总经理节点（需受 isException/idle->watch 覆盖） */
  isCeoLead?: boolean;
  /** 是否有 fallback 编码任务 PTY 占位工具（仅在 trace 无 tools 时保留） */
  fallbackTools?: MissionToolSpan[];
  /** 原始任务标题（用于去重 activity） */
  dedupTitle?: string;
}

export interface BaseMissionRecord {
  mission: MissionItem;
  treeKey: string;
  missionTraceKey: string;
  isException: boolean;
  cleanText: string;
  agentMetas: BaseAgentMeta[];
  /** 该任务关联的所有可能影响它的静态 trace keys（用于 O(1) 引用对比跳过未变任务） */
  watchKeys: string[];
}

interface MissionTraceCacheEntry {
  baseMission: MissionItem;
  snaps: Array<AgentTraceSnapshot | undefined>;
  result: MissionItem;
}

export type MissionTraceApplyCache = Map<string, MissionTraceCacheEntry>;

const EMPTY_TRACES: ReadonlyMap<string, AgentTraceSnapshot> = new Map();

function resolveMergedTrace(
  keys: readonly string[],
  traces: ReadonlyMap<string, AgentTraceSnapshot>,
): AgentTraceSnapshot | undefined {
  let merged: AgentTraceSnapshot | undefined;
  // keys 按优先级从高到低排列；从低到高叠加以保证高优先级（如 mission-agent 局部对话态）覆盖低优先级
  for (let idx = keys.length - 1; idx >= 0; idx -= 1) {
    const hit = traces.get(keys[idx]!);
    if (!hit) continue;
    if (!merged) {
      merged = hit;
    } else {
      merged = {
        ...merged,
        ...hit,
        tools: hit.tools && hit.tools.length > 0 ? hit.tools : merged.tools,
        streamLines: hit.streamLines && hit.streamLines.length > 0 ? hit.streamLines : merged.streamLines,
        messages:
          hit.messages && hit.messages.length > 0
            ? merged.messages && merged.messages.length > 0 && hit.messages !== merged.messages
              ? mergeTurnLists(merged.messages, hit.messages)
              : hit.messages
            : merged.messages,
      };
    }
  }
  return merged;
}

function mergeTurnLists(base: readonly MissionChatTurn[], overlay: readonly MissionChatTurn[]): MissionChatTurn[] {
  const out = [...base];
  const ids = new Set(base.map((m) => m.id));
  // 按「内容出现次数」对账已落库的用户提问：第 3 轮再说一次「继续」不会被第 2 轮的同名提问吞掉
  const persistedLeft = new Map<string, number>();
  for (const m of base) {
    if (m.role !== 'user') continue;
    const k = m.content.trim();
    persistedLeft.set(k, (persistedLeft.get(k) ?? 0) + 1);
  }
  let afterPersistedUser = false;
  for (const turn of overlay) {
    if (ids.has(turn.id)) continue;
    if (turn.role === 'user') {
      const k = turn.content.trim();
      const left = persistedLeft.get(k) ?? 0;
      afterPersistedUser = left > 0;
      if (afterPersistedUser) {
        persistedLeft.set(k, left - 1);
        continue; // 这一轮的提问服务端已落库
      }
    } else if (afterPersistedUser && turn.id.startsWith('p-')) {
      continue; // 已落库轮次的本地乐观占位 / 回执不再追加
    }
    out.push(turn);
    ids.add(turn.id);
  }
  // 按时间稳定排序（同时间保持原顺序），保证多轮对话从旧到新
  const ts = (m: MissionChatTurn) => {
    const v = Date.parse(m.createdAt);
    return Number.isFinite(v) ? v : Number.NaN;
  };
  const indexed = out.map((m, i) => ({ m, i, t: ts(m) }));
  indexed.sort((a, b) => (Number.isNaN(a.t) || Number.isNaN(b.t) || a.t === b.t ? a.i - b.i : a.t - b.t));
  return indexed.map((x) => x.m).slice(-80);
}

function applyTraceToAgent(
  base: MissionAgentNode,
  trace: AgentTraceSnapshot | undefined,
  missionTrace: AgentTraceSnapshot | undefined,
  meta: BaseAgentMeta,
  isException: boolean,
): MissionAgentNode {
  if (!trace && !missionTrace) return base;
  const effective = trace ?? (meta.isCeoLead ? undefined : missionTrace);
  let nextStatus = trace?.status ?? base.status;
  if (meta.isCeoLead) {
    nextStatus = isException ? 'alert' : nextStatus === 'idle' ? 'watch' : nextStatus;
  }
  const rawAct = effective?.activity || base.activity;
  const activity = meta.dedupTitle && rawAct === meta.dedupTitle ? '' : rawAct;
  const tools = effective?.tools ? [...effective.tools] : (meta.fallbackTools ?? base.tools);
  const messages = trace?.messages
    ? [...trace.messages]
    : missionTrace?.messages && base.messages.length === 0
      ? [...missionTrace.messages]
      : base.messages;
  const sessionId = trace?.sessionId || missionTrace?.sessionId || base.sessionId;
  const progressPct =
    effective?.progressPct ??
    (trace?.status
      ? nextStatus === 'ok'
        ? 100
        : nextStatus === 'running'
          ? 62
          : nextStatus === 'watch'
            ? 80
            : nextStatus === 'alert'
              ? 45
              : 18
      : base.progressPct);

  const tokensPerSec =
    effective?.tokensPerSec !== undefined
      ? effective.tokensPerSec
      : nextStatus !== 'running'
        ? null
        : base.tokensPerSec;

  return {
    ...base,
    sessionId,
    model: effective?.model || base.model,
    status: nextStatus,
    tokensPerSec,
    pendingApprovalId:
      effective?.pendingApprovalId !== undefined ? effective.pendingApprovalId : base.pendingApprovalId,
    activity,
    progressPct,
    costMicroUsd: effective?.costMicroUsd ?? base.costMicroUsd,
    contextRatio: effective?.contextRatio ?? base.contextRatio,
    contextUsedTokens: effective?.contextUsedTokens ?? base.contextUsedTokens,
    contextMaxTokens: effective?.contextMaxTokens ?? base.contextMaxTokens,
    totalTokens: effective?.totalTokens ?? base.totalTokens ?? null,
    reasoning: effective?.reasoning || base.reasoning,
    streamLines: effective?.streamLines ?? base.streamLines,
    tools,
    messages,
  };
}

/**
 * 第一阶段：构建不含 trace 的基础任务列表（仅在收件箱 / 交办 / 组织树 / 名册变化时执行）。
 * 内部使用 O(1) 公司索引与正则/JSON 缓存，避免重复扫描。
 */
export function buildBaseMissionList(input: BuildBaseMissionTreeInput): BaseMissionRecord[] {
  const out: BaseMissionRecord[] = [];
  const codingById = new Map<string, CodingTask>();
  for (const ct of input.codingTasks) {
    if (ct.id) codingById.set(ct.id, ct);
  }
  const companyIndex = buildCompanyIndex(input.orgBoard);
  let normAgentsCache: Array<{ normName: string; entry: AgentDirectoryEntry }> | null = null;
  const getNormAgents = () => {
    if (!normAgentsCache) {
      normAgentsCache = [];
      for (const entry of input.agentById.values()) {
        if (entry.name) normAgentsCache.push({ normName: normOrgText(entry.name), entry });
      }
    }
    return normAgentsCache;
  };

  // 1. 实时交办与编码运行任务（仅同一 officeTaskId 或同一父会话下的多路并行编码 Agent 才聚合，绝不把同目录的不同独立任务混成一张卡）
  const groupedCodingIdxByParent = new Map<string, number>();
  const parentCodingCounts = new Map<string, number>();
  const codingParentGroupKey = (del: DelegatedRow): string => {
    if (del.officeTaskId) return `office:${del.officeTaskId}`;
    if (del.sessionId) return `session:${del.sessionId}`;
    // 同项目但互不相干的独立对话线程绝不合并：一个线程一张卡
    return '';
  };
  for (const del of input.delegatedRows) {
    const gKey = codingParentGroupKey(del);
    if (gKey) parentCodingCounts.set(gKey, (parentCodingCounts.get(gKey) ?? 0) + 1);
  }

  for (const del of input.delegatedRows) {
    const missionId = `del:${del.id}`;
    const coding = codingById.get(del.codingTaskId || del.id) ?? null;
    const needsHumanGate =
      Boolean(del.waiting) || Boolean(coding?.pendingApprovalId) || coding?.status === 'awaiting_approval';
    // 挂起权限门优先判「待拍板」：后端 awaiting_approval 也归在活动态，不能当成「运行中」
    const status: MissionStatus = needsHumanGate
      ? 'watch'
      : del.state === 'running'
        ? 'running'
        : del.state === 'stuck'
          ? coding?.status === 'cancelled'
            ? 'idle' // 用户主动停止：中性「待命」，不渲染成红色异常
            : 'alert'
          : 'ok';
    // 同一交办 / 同一父会话下的并行 Agent 会并入同一张卡：本地对话键必须用卡片（宿主任务）的 id，与发送指令时写入的键一致
    const groupKeyEarly = codingParentGroupKey(del);
    const hostIdx =
      groupKeyEarly && (parentCodingCounts.get(groupKeyEarly) ?? 0) > 1
        ? groupedCodingIdxByParent.get(groupKeyEarly)
        : undefined;
    const ownerMissionId = hostIdx !== undefined ? out[hostIdx]!.mission.id : missionId;

    const rawKey =
      coding?.agentKey || (del.assigneeKind === 'tool' ? del.assigneeId || '' : '') || del.agentKey || '';
    const byIdHit =
      del.assigneeKind !== 'tool' && del.assigneeId ? input.agentById.get(del.assigneeId) : undefined;
    const resolved = byIdHit
      ? {
          id: byIdHit.id,
          name: byIdHit.name,
          avatarIcon: byIdHit.icon,
          toolLogoSrc: '',
          model: byIdHit.model,
          contextWindow: byIdHit.contextWindow,
          isCodingTool: false,
        }
      : humanizeAgentKey(rawKey, input.agentByKey, del.agentKey);

    const fallbackTools: MissionToolSpan[] = [];
    if (coding && (coding.worktreeBranch || coding.lastExcerpt || coding.error)) {
      const spanName = coding.worktreeBranch
        ? `worktree:${coding.worktreeBranch}`
        : (coding.error ?? '').startsWith('spawn failed')
          ? 'acp_spawn'
          : 'acp_exec';
      fallbackTools.push({
        id: `${missionId}:pty:0`,
        name: spanName,
        kind: 'pty',
        status,
        durationMs: null,
        occurredAt: del.at,
        inputJson: coding.prompt ? JSON.stringify({ prompt: coding.prompt, project: coding.projectName }, null, 2) : '',
        outputText: coding.error || coding.lastExcerpt || del.detail || '',
        tags: coding.livenessState ? [coding.livenessState] : [],
      });
    }

    const rawActCandidate = coding?.error || (status === 'ok' ? '' : coding?.lastExcerpt) || del.detail || '';
    const rawAct = isPlaceholderStepLabel(rawActCandidate) ? '' : rawActCandidate;
    const activeSid = del.sessionId || coding?.sessionId || '';
    const agentNodeId = `${missionId}:ag:0`;
    const localTurnKey = `mission-agent:${ownerMissionId}:${resolved.id || agentNodeId}`;
    const agentTraceKeys: string[] = [localTurnKey];
    // 线程最新一轮可能还不在本地编码任务列表里（两个来源轮询节奏不同），仍按交办行上的 id 监听其实时数据
    const ctTraceId = coding?.id || del.codingTaskId || '';
    if (ctTraceId) agentTraceKeys.push(`coding:${ctTraceId}`);
    if (activeSid) agentTraceKeys.push(`session:${activeSid}`);
    if (resolved.id) agentTraceKeys.push(`agent:${resolved.id}`);

    const agentNode: MissionAgentNode = {
      id: agentNodeId,
      agentId: resolved.id,
      sessionId: activeSid,
      codingTaskId: coding?.id || del.codingTaskId || '',
      threadTaskIds: del.threadTaskIds,
      rawKey: byIdHit?.key || rawKey,
      displayName: resolved.name,
      deptName: '',
      avatarIcon: resolved.avatarIcon,
      toolLogoSrc: resolved.toolLogoSrc,
      role: resolved.isCodingTool ? 'coding_worker' : 'specialist',
      model: resolved.model || '—',
      status,
      tokensPerSec: null,
      pendingApprovalId: coding?.pendingApprovalId ?? '',
      activity: rawAct !== del.title ? rawAct : '',
      progressPct: status === 'ok' ? 100 : status === 'running' ? 64 : status === 'alert' ? 45 : 82,
      callsToday: coding?.progressCount ?? null,
      costMicroUsd: null,
      contextRatio: null,
      contextUsedTokens: null,
      contextMaxTokens: resolved.contextWindow ?? null,
      totalTokens: coding
        ? estimateTextTokens(`${coding.prompt ?? ''}\n${coding.summary ?? ''}`) || null
        : null,
      reasoning: coding?.summary || coding?.prompt || del.detail || '',
      streamLines: coding?.lastExcerpt ? [coding.lastExcerpt] : [],
      tools: fallbackTools,
      messages: [],
    };

    const projName = coding?.projectName?.trim() || '';
    const parentGroupKey = codingParentGroupKey(del);
    if (parentGroupKey && (parentCodingCounts.get(parentGroupKey) ?? 0) > 1) {
      const existingIdx = groupedCodingIdxByParent.get(parentGroupKey);
      if (existingIdx !== undefined) {
        const targetRec = out[existingIdx]!;
        if (
          coding?.worktreeBranch &&
          targetRec.mission.agents.some((existing) => existing.displayName === agentNode.displayName)
        ) {
          agentNode.displayName = `${agentNode.displayName} (${coding.worktreeBranch})`;
        }
        targetRec.mission.agents.push(agentNode);
        targetRec.agentMetas.push({ traceKeys: agentTraceKeys, fallbackTools, dedupTitle: del.title });
        for (const wk of agentTraceKeys) {
          if (!targetRec.watchKeys.includes(wk)) targetRec.watchKeys.push(wk);
        }
        if (status === 'running' || (status === 'alert' && targetRec.mission.status !== 'running')) {
          targetRec.mission.status = status;
          targetRec.mission.diagnosisKind = status === 'running' ? 'delegated_running' : 'delegated_stuck';
        }
        continue;
      }
      groupedCodingIdxByParent.set(parentGroupKey, out.length);
    }

    const agents: MissionAgentNode[] = [agentNode];
    const rawSummary = coding?.error || coding?.summary || del.detail || '';
    const { errorCode, cleanText } = extractSummaryParts(rawSummary !== del.title ? rawSummary : '');
    const diagKind: MissionDiagnosisKind =
      status === 'watch'
        ? 'approval_gate'
        : status === 'running'
          ? 'delegated_running'
          : status === 'ok'
            ? 'delegated_review'
            : 'delegated_stuck';
    const treeKey = del.sessionId ? `tree:${del.sessionId}` : '';
    const missionTraceKey = `mission:${missionId}`;
    const watchKeys = [missionTraceKey, ...(treeKey ? [treeKey] : []), ...agentTraceKeys];
    const chatDeepLink = del.to.startsWith('/chat')
      ? del.to
      : activeSid
        ? `/chat?session=${encodeURIComponent(activeSid)}`
        : del.officeTaskId
          ? `/chat?task=${encodeURIComponent(`office:${del.officeTaskId}`)}`
          : coding?.id
            ? `/chat?task=${encodeURIComponent(`auto:bridge:${coding.id}`)}`
            : '';

    out.push({
      mission: {
        id: missionId,
        origin: 'delegated',
        title: del.title,
        summary: cleanText,
        errorCode,
        diagnosisKind: diagKind,
        lineName: projName,
        status,
        riskLevel: status === 'alert' ? 'high' : status === 'watch' ? 'medium' : 'low',
        source: coding || del.assigneeKind === 'tool' ? 'coding_task' : 'delegated',
        kind: del.state,
        requester: '',
        createdAt: coding?.createdAt || del.at,
        dueAt: '',
        activeSince: coding?.createdAt || del.at,
        link: del.to,
        sessionLink: chatDeepLink,
        inboxRow: null,
        delegatedRow: del,
        reasons: [],
        writerMode: '',
        note: '',
        agents,
      },
      treeKey,
      missionTraceKey,
      isException: false,
      cleanText,
      agentMetas: [{ traceKeys: agentTraceKeys, fallbackTools, dedupTitle: del.title }],
      watchKeys,
    });
  }

  // 2. 统一收件箱事项（公司事项挂载「总经理 + 关键部门主管」呈现清晰多 Agent 拓扑，绝不混入无关叶节点或裸 ID）
  // 编码任务的「任务验收」事项如果已由对应的对话线程卡承载（卡片右下 ✓ 即验收），不再重复成卡
  const threadOwnedCodingIds = new Set<string>();
  for (const del of input.delegatedRows) {
    if (del.codingTaskId) threadOwnedCodingIds.add(del.codingTaskId);
    for (const tid of del.threadTaskIds ?? []) threadOwnedCodingIds.add(tid);
  }
  // 同一线程的多轮「任务验收」按线程根归并：线程已有卡则全部隐藏，否则只保留最新一轮
  const reviewRoots = codingThreadRoots(input.codingTasks);
  const ownedRoots = new Set([...threadOwnedCodingIds].map((id) => reviewRoots.get(id) ?? id));
  const newestReviewByRoot = new Map<string, { id: string; at: string }>();
  for (const row of input.inboxRows) {
    if (row.source !== 'task_review') continue;
    const nid = row.id.startsWith(`${row.source}:`) ? row.id.slice(row.source.length + 1) : row.id;
    const root = reviewRoots.get(nid) ?? nid;
    const prev = newestReviewByRoot.get(root);
    if (!prev || (row.created_at || '') > prev.at) newestReviewByRoot.set(root, { id: row.id, at: row.created_at || '' });
  }
  for (const row of input.inboxRows) {
    if (row.source === 'task_review') {
      const nativeId = row.id.startsWith(`${row.source}:`) ? row.id.slice(row.source.length + 1) : row.id;
      const root = reviewRoots.get(nativeId) ?? nativeId;
      if (threadOwnedCodingIds.has(nativeId) || ownedRoots.has(root)) continue;
      if (newestReviewByRoot.get(root)?.id !== row.id) continue;
    }
    const missionId = `inbox:${row.id}`;
    const ctx = parseInboxContext(row.context_json);
    const company = findMatchingCompanyIndexed(companyIndex, ctx.companyId, row.agent_key, row.title);
    const { companyHint, roleHint } = splitTitleParts(row.title);
    const effectiveCompany = company?.name || companyHint;
    const isException =
      row.kind === 'exception' ||
      row.source === 'cron_failure' ||
      row.source === 'dead_letter' ||
      row.source === 'monitor_alert';
    const status: MissionStatus = isException ? 'alert' : 'watch';
    const { errorCode, cleanText } = extractSummaryParts(row.summary && row.summary !== row.title ? row.summary : '');
    const missionTraceKey = `mission:${missionId}`;

    const agents: MissionAgentNode[] = [];
    const agentMetas: BaseAgentMeta[] = [];
    const watchKeys: string[] = [missionTraceKey];

    if (company) {
      if (company.ceo) {
        const ceoNode = buildBoardAgentNode(
          missionId,
          company.ceo,
          effectiveCompany,
          'lead',
          input.agentById,
          EMPTY_TRACES,
        );
        ceoNode.status = isException ? 'alert' : ceoNode.status === 'idle' ? 'watch' : ceoNode.status;
        const ceoReason = ctx.reasons.find(
          (r) => r.includes(ceoNode.displayName) || r.includes('16:') || r.includes('07:'),
        );
        if (!ceoNode.activity) {
          ceoNode.activity = ceoReason ? stripRedundantCompany(ceoReason, effectiveCompany) : cleanText;
        }
        if (!ceoNode.reasoning) ceoNode.reasoning = cleanText || row.summary;
        const localKey = `mission-agent:${missionId}:${company.ceo.id}`;
        const tKey = `agent:${company.ceo.id}`;
        watchKeys.push(localKey, tKey);
        agents.push(ceoNode);
        agentMetas.push({ traceKeys: [localKey, tKey], isCeoLead: true });
      }

      // 将各部门负责人（dept.lead 或首名代表）纳入协同拓扑，使多个 Agent 的执行/在岗情况一目了然
      const deptEntries = company.depts
        .map((dept) => {
          const rep = dept.lead ?? dept.agents[0] ?? null;
          if (!rep || rep.id === company.ceo?.id) return null;
          const mentionedReason = ctx.reasons.find((r) => dept.name && r.includes(dept.name)) ?? '';
          const score =
            (rep.failed || rep.loop.stuck > 0 ? 10 : 0) +
            (rep.loop.running > 0 ? 8 : 0) +
            (rep.loop.waiting > 0 || rep.loop.review > 0 ? 5 : 0) +
            (mentionedReason ? 4 : 0) +
            (rep.ranToday ? 2 : 0);
          return { dept, rep, mentionedReason, score };
        })
        .filter((x): x is NonNullable<typeof x> => Boolean(x))
        .sort((a, b) => b.score - a.score)
        .slice(0, 4);

      for (const { dept, rep, mentionedReason } of deptEntries) {
        if (agents.some((existing) => existing.agentId === rep.id)) continue;
        const node = buildBoardAgentNode(
          missionId,
          rep,
          effectiveCompany,
          'dept_lead',
          input.agentById,
          EMPTY_TRACES,
          dept.name,
        );
        if (dept.name && !node.displayName.includes(dept.name)) {
          node.displayName = dept.name;
        }
        if (!node.activity && mentionedReason) {
          node.activity = dept.name ? mentionedReason.replace(dept.name, '').trim() : mentionedReason;
        }
        const localKey = `mission-agent:${missionId}:${rep.id}`;
        const tKey = `agent:${rep.id}`;
        watchKeys.push(localKey, tKey);
        agents.push(node);
        agentMetas.push({ traceKeys: [localKey, tKey] });
      }
    }

    if (agents.length === 0) {
      const fallbackRole = row.requester || roleHint || 'Agent';
      let resolved = humanizeAgentKey(row.agent_key, input.agentByKey, fallbackRole);
      // 若收件箱未给 agent_key，尝试按公司名在 Agent 名册中匹配真实总经理/负责人 Agent，支持直接发起中间对话
      if (!resolved.id && effectiveCompany) {
        const normCo = normOrgText(effectiveCompany);
        for (const { normName, entry } of getNormAgents()) {
          if (normName.includes(normCo)) {
            resolved = {
              id: entry.id,
              name: stripRedundantCompany(entry.name, effectiveCompany, fallbackRole),
              avatarIcon: entry.icon,
              toolLogoSrc: '',
              model: entry.model,
              contextWindow: entry.contextWindow,
              isCodingTool: false,
            };
            break;
          }
        }
      }
      const cleanName = stripRedundantCompany(resolved.name, effectiveCompany, fallbackRole);
      const primaryNodeId = `${missionId}:ag:primary`;
      const localKey = `mission-agent:${missionId}:${resolved.id || primaryNodeId}`;
      const tKeys = resolved.id ? [localKey, `agent:${resolved.id}`] : [localKey];
      watchKeys.push(...tKeys);

      agents.push({
        id: primaryNodeId,
        agentId: resolved.id,
        sessionId: '',
        codingTaskId: '',
        rawKey: row.agent_key,
        displayName: cleanName,
        deptName: '',
        avatarIcon: resolved.avatarIcon,
        toolLogoSrc: resolved.toolLogoSrc,
        role: resolved.isCodingTool ? 'coding_worker' : 'lead',
        model: resolved.model || '—',
        status,
        tokensPerSec: null,
        activity: cleanText,
        progressPct: isException ? 40 : 88,
        callsToday: null,
        costMicroUsd: null,
        contextRatio: null,
        contextUsedTokens: null,
        contextMaxTokens: resolved.contextWindow ?? null,
        reasoning: cleanText || ctx.note || '',
        streamLines: [],
        tools: [],
        messages: [],
      });
      agentMetas.push({ traceKeys: tKeys });
    }

    const diagKind: MissionDiagnosisKind = errorCode.includes('NOT_FOUND')
      ? 'cron_missing_org'
      : isException
        ? 'cron_failed'
        : row.source === 'gm_report'
          ? agents.some((a) => a.status === 'alert') || cleanText.includes('1')
            ? 'gm_briefing_alert'
            : 'gm_briefing'
          : 'approval_gate';

    const linkedSid = agents[0]?.sessionId || '';
    const linkedAid = agents[0]?.agentId || '';

    out.push({
      mission: {
        id: missionId,
        origin: 'inbox',
        title: row.title || row.summary,
        summary: cleanText,
        errorCode,
        diagnosisKind: diagKind,
        lineName: effectiveCompany,
        status,
        riskLevel: row.risk_level || 'medium',
        source: row.source,
        kind: row.kind,
        requester: row.requester,
        createdAt: row.created_at,
        dueAt: row.due_at,
        activeSince: row.created_at,
        link: row.link || (row.source === 'cron_failure' ? '/schedule' : ''),
        sessionLink:
          linkedSid && linkedAid
            ? `/chat?session=${encodeURIComponent(linkedSid)}&agent=${encodeURIComponent(linkedAid)}`
            : '',
        inboxRow: row,
        delegatedRow: null,
        reasons: ctx.reasons,
        writerMode: ctx.writerMode,
        note: ctx.note,
        agents,
      },
      treeKey: '',
      missionTraceKey,
      isException,
      cleanText,
      agentMetas,
      watchKeys,
    });
  }

  return out;
}

/**
 * 第二阶段：将 traces 增量叠加到基础任务列表上，并通过结构共享缓存复用未变化任务的原始对象引用。
 * 点击某条任务拉取 trace 时，仅受影响的那 1 条任务会生成新引用，其余 N-1 条零分配、零重渲染。
 */
export function applyMissionTraces(
  records: readonly BaseMissionRecord[],
  traces: ReadonlyMap<string, AgentTraceSnapshot>,
  cache?: MissionTraceApplyCache,
): MissionItem[] {
  const out: MissionItem[] = new Array(records.length);
  const nextIds = cache ? new Set<string>() : null;

  for (let i = 0; i < records.length; i += 1) {
    const rec = records[i]!;
    const id = rec.mission.id;
    nextIds?.add(id);

    // 收集该任务依赖的所有 trace 快照引用
    const snaps: Array<AgentTraceSnapshot | undefined> = new Array(rec.watchKeys.length);
    let anyTrace = false;
    for (let k = 0; k < rec.watchKeys.length; k += 1) {
      const snap = traces.get(rec.watchKeys[k]!);
      snaps[k] = snap;
      if (snap) anyTrace = true;
    }
    const treeSnap = rec.treeKey ? traces.get(rec.treeKey) : undefined;
    if (treeSnap?.childAgents?.length) {
      for (const ch of treeSnap.childAgents) {
        if (ch.sessionId) {
          const cs = traces.get(`session:${ch.sessionId}`);
          snaps.push(cs);
          if (cs) anyTrace = true;
        }
      }
    }

    if (cache) {
      const prev = cache.get(id);
      if (prev && prev.baseMission === rec.mission && prev.snaps.length === snaps.length) {
        let same = true;
        for (let k = 0; k < snaps.length; k += 1) {
          if (prev.snaps[k] !== snaps[k]) {
            same = false;
            break;
          }
        }
        if (same) {
          out[i] = prev.result;
          continue;
        }
      }
    }

    if (!anyTrace) {
      out[i] = rec.mission;
      cache?.set(id, { baseMission: rec.mission, snaps, result: rec.mission });
      continue;
    }

    let nextAgents: MissionAgentNode[];
    if (treeSnap?.childAgents && treeSnap.childAgents.length > 0) {
      nextAgents = treeSnap.childAgents.map((ch) => {
        const cs = ch.sessionId ? traces.get(`session:${ch.sessionId}`) : undefined;
        return cs ? applyTraceToAgent(ch, cs, undefined, { traceKeys: [] }, false) : ch;
      });
    } else {
      const missionTrace = rec.missionTraceKey ? traces.get(rec.missionTraceKey) : undefined;
      let changedAgent = false;
      nextAgents = rec.mission.agents.map((ag, idx) => {
        const meta = rec.agentMetas[idx] ?? { traceKeys: [] };
        const t = resolveMergedTrace(meta.traceKeys, traces);
        const mTraceForAg = idx === 0 ? missionTrace : undefined;
        if (!t && !mTraceForAg) return ag;
        changedAgent = true;
        return applyTraceToAgent(ag, t, mTraceForAg, meta, rec.isException);
      });
      if (!changedAgent) nextAgents = rec.mission.agents;
    }

    let nextMission: MissionItem = rec.mission;
    if (rec.mission.origin === 'inbox') {
      const missionTrace = rec.missionTraceKey ? traces.get(rec.missionTraceKey) : undefined;
      const diagKind: MissionDiagnosisKind = rec.mission.errorCode.includes('NOT_FOUND')
        ? 'cron_missing_org'
        : rec.isException
          ? 'cron_failed'
          : rec.mission.source === 'gm_report'
            ? nextAgents.some((a) => a.status === 'alert') || rec.cleanText.includes('1')
              ? 'gm_briefing_alert'
              : 'gm_briefing'
            : 'approval_gate';
      const linkedSid = missionTrace?.sessionId || nextAgents[0]?.sessionId || '';
      const linkedAid = nextAgents[0]?.agentId || '';
      const sessionLink = linkedSid
        ? linkedAid
          ? `/chat?session=${encodeURIComponent(linkedSid)}&agent=${encodeURIComponent(linkedAid)}`
          : `/chat?session=${encodeURIComponent(linkedSid)}`
        : '';
      nextMission = {
        ...rec.mission,
        diagnosisKind: diagKind,
        sessionLink,
        agents: nextAgents,
      };
    } else if (nextAgents !== rec.mission.agents) {
      // 统一优先级（左卡、表头、拓扑汇总门三处一致）：待拍板 > 异常 > 运行中 > 已完成
      const derivedStatus: MissionStatus = nextAgents.some((a) => a.status === 'watch')
        ? 'watch'
        : nextAgents.some((a) => a.status === 'alert')
          ? 'alert'
          : nextAgents.some((a) => a.status === 'running')
            ? 'running'
            : nextAgents.length > 0 && nextAgents.every((a) => a.status === 'ok')
              ? 'ok'
              : rec.mission.status;
      nextMission = { ...rec.mission, status: derivedStatus, agents: nextAgents };
    }

    out[i] = nextMission;
    cache?.set(id, { baseMission: rec.mission, snaps, result: nextMission });
  }

  if (cache && nextIds) {
    for (const k of cache.keys()) {
      if (!nextIds.has(k)) cache.delete(k);
    }
  }

  return out;
}

/** 聚合交办运行 + 统一收件箱 + 组织树为动态任务列表 */
export function buildMissionList(input: BuildMissionTreeInput): MissionItem[] {
  const base = buildBaseMissionList(input);
  return applyMissionTraces(base, input.traces);
}
