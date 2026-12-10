/**
 * 工作台「实时动态任务面板」状态编排层：
 * - 接入 GlobalWsHub 监听实时运行事件；
 * - 聚合收件箱 + 交办中 + 组织树 + Agent 名册（含真实头像 icon、模型与上下文窗口）；
 * - 选中具体任务 / Agent / 工具时按需拉取真实会话时间轴或 ACP 编码步骤；
 * - 提供演练沙箱预览多 Agent 并发流效果。
 */
import { computed, onMounted, onUnmounted, ref, shallowRef, watch, type Ref } from 'vue';
import { listAgentsPaged } from '../agents/api';
import { fetchOrgGraph } from '../ceoboard/company';
import { sendMessage } from '../chat/api';
import type {
  MemberSessionEventPayload,
  StepCreatedPayload,
  StepStreamingPayload,
  StepUpdatedPayload,
  TurnEventPayload,
  V2WsEnvelope,
} from '../chat/v2Types';
import {
  confirmCodingPermission,
  getCodingTask,
  listCodingTaskEvents,
  listCodingTasks,
  resumeCodingSession,
  type CodingTask,
} from '../coding/api';
import type { Board } from '../company/tree';
import { toolIcon } from '../fleet/toolIcons';
import {
  createSession,
  getSession,
  getSessionTimeline,
  getSessionTree,
  listSessionChatMessages,
  searchSessions,
} from '../session/api';
import { acquireGlobalWsConsumer, globalWsHubConnected, releaseGlobalWsConsumer } from '../../realtime/globalWsHub';
import { useNavStore } from '../../stores/nav';
import { parseKratosApiError } from '../../utils/kratosError';
import { randomUUID } from '../../utils/uuid';
import type { InboxItemRow } from '../approval/api';
import type { DelegatedRow } from './logic';
import {
  applyMissionTraces,
  buildBaseMissionList,
  codingEventsToTrace,
  estimateTextTokens,
  sessionTreeToAgents,
  timelineToTrace,
  v2StepToToolSpan,
  type AgentDirectoryEntry,
  type AgentTraceSnapshot,
  type MissionAgentNode,
  type MissionChatTurn,
  type MissionItem,
  type MissionToolSpan,
  type MissionTraceApplyCache,
} from './liveMission';

const CODING_REFRESH_MS = 30_000;
const DIRECTORY_REFRESH_MS = 120_000;
const WS_DEBOUNCE_MS = 2_500;
const TRACE_TTL_IDLE_MS = 30_000;
const TRACE_TTL_RUNNING_MS = 5_000;
const INSPECT_DEBOUNCE_MS = 60;
const TRACE_LOADING_DELAY_MS = 120;

export function useLiveMission(opts: {
  inboxRows: Ref<InboxItemRow[]>;
  delegatedRows: Ref<DelegatedRow[]>;
  refreshUpstream: () => Promise<unknown>;
  t: (key: string) => string;
}) {
  const nav = useNavStore();
  const can = (code: string) => nav.permissions.includes('*') || nav.permissions.includes(code);

  // 大对象/大 Map 全部用 shallowRef，消除 Vue 深层 Proxy 递归包装与 getter 追踪开销
  const orgBoard = shallowRef<Board | null>(null);
  const codingTasks = shallowRef<CodingTask[]>([]);
  const agentByKey = shallowRef<Map<string, AgentDirectoryEntry>>(new Map());
  const agentById = shallowRef<Map<string, AgentDirectoryEntry>>(new Map());
  const traces = shallowRef<Map<string, AgentTraceSnapshot>>(new Map());

  const wsConnected = ref(globalWsHubConnected());
  const streamPaused = ref(false);
  const demoMode = ref(false);
  const pulseTick = ref(0);
  const lastSyncIso = ref('');
  const traceLoadingKey = ref('');

  const simItems = ref<MissionItem[]>([]);

  let wsConsumerId = '';
  let pollTimer: ReturnType<typeof setInterval> | null = null;
  let dirTimer: ReturnType<typeof setInterval> | null = null;
  let clockTimer: ReturnType<typeof setInterval> | null = null;
  let wsDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  let inspectDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  let loadingDelayTimer: ReturnType<typeof setTimeout> | null = null;
  let inspectSeq = 0;

  let lastAgentsSig = '';
  let lastBoardSig = '';
  let lastCodingSig = '';

  const inflightKeys = new Set<string>();
  const traceFetchedAt = new Map<string, number>();
  const traceApplyCache: MissionTraceApplyCache = new Map();

  // 实时流式速率计与 Step 归属会话映射（将 WS step.streaming 转化为真实 tok/s 与流式行）
  interface SessionStreamMeter {
    buckets: Array<{ ts: number; tokens: number }>;
    lastEmitMs: number;
    lastChunkMs: number;
    stepText: Map<string, string>;
  }
  const streamMeters = new Map<string, SessionStreamMeter>();
  const stepSessionMap = new Map<string, string>();
  const prefetchedRunningIds = new Set<string>();

  function putTrace(key: string, patch: AgentTraceSnapshot) {
    const next = new Map(traces.value);
    const prev = next.get(key) ?? {};
    next.set(key, { ...prev, ...patch });
    traces.value = next;
  }

  function isTraceFresh(key: string, isRunning: boolean): boolean {
    const at = traceFetchedAt.get(key);
    if (!at) return false;
    const ttl = isRunning ? TRACE_TTL_RUNNING_MS : TRACE_TTL_IDLE_MS;
    return Date.now() - at < ttl;
  }

  function beginTraceLoading(key: string, seq: number, hasExisting: boolean) {
    if (loadingDelayTimer) {
      clearTimeout(loadingDelayTimer);
      loadingDelayTimer = null;
    }
    // 已有缓存数据时静默刷新，不闪烁加载态；首次加载延迟 120ms 才展示，快请求零整页重渲染
    if (hasExisting) return;
    loadingDelayTimer = setTimeout(() => {
      loadingDelayTimer = null;
      if (inspectSeq === seq && inflightKeys.has(key)) {
        traceLoadingKey.value = key;
      }
    }, TRACE_LOADING_DELAY_MS);
  }

  function endTraceLoading(key: string) {
    if (loadingDelayTimer) {
      clearTimeout(loadingDelayTimer);
      loadingDelayTimer = null;
    }
    if (traceLoadingKey.value === key) {
      traceLoadingKey.value = '';
    }
  }

  async function loadCodingTasksOnly(): Promise<void> {
    try {
      const rows = await listCodingTasks(60);
      const sig = rows
        .map((r) => `${r.id}|${r.status}|${r.progressCount}|${r.lastExcerpt}|${r.error}|${r.summary}`)
        .join('\n');
      if (sig !== lastCodingSig) {
        lastCodingSig = sig;
        codingTasks.value = rows;
      }
    } catch (err: unknown) {
      console.warn('[live-mission] coding tasks load failed', err);
    }
  }

  async function loadDirectoryAndBoard(): Promise<void> {
    const jobs: Promise<void>[] = [];

    jobs.push(
      listAgentsPaged({ limit: 300 })
        .then((res) => {
          const sigParts: string[] = [];
          const byKey = new Map<string, AgentDirectoryEntry>();
          const byId = new Map<string, AgentDirectoryEntry>();
          for (const ag of res.items) {
            if (!ag.id) continue;
            const entry: AgentDirectoryEntry = {
              id: ag.id,
              key: ag.agent_key || '',
              name: (ag.display_name || '').trim(),
              icon: ag.icon || '',
              model: ag.model || '',
              contextWindow: ag.context_window > 0 ? ag.context_window : null,
            };
            if (ag.agent_key) byKey.set(ag.agent_key, entry);
            byId.set(ag.id, entry);
            sigParts.push(`${entry.id}|${entry.key}|${entry.name}|${entry.icon}|${entry.model}|${entry.contextWindow}`);
          }
          const sig = sigParts.join('\n');
          if (sig !== lastAgentsSig) {
            lastAgentsSig = sig;
            agentByKey.value = byKey;
            agentById.value = byId;
          }
        })
        .catch((err: unknown) => {
          console.warn('[live-mission] agent directory load failed', err);
        }),
    );

    if (can('ceoboard.view')) {
      jobs.push(
        fetchOrgGraph()
          .then((res) => {
            const sig = res.companies
              .map((c) => {
                const ceoSig = c.ceo
                  ? `${c.ceo.id}:${c.ceo.calls}:${c.ceo.failed}:${c.ceo.loop.running}:${c.ceo.loop.waiting}:${c.ceo.loop.stuck}:${c.ceo.ranToday}`
                  : '';
                const dSig = c.depts
                  .map((d) => {
                    const rep = d.lead ?? d.agents[0];
                    return rep
                      ? `${d.name}:${rep.id}:${rep.calls}:${rep.failed}:${rep.loop.running}:${rep.loop.waiting}:${rep.loop.stuck}:${rep.ranToday}`
                      : d.name;
                  })
                  .join(',');
                return `${c.id}|${c.name}|${ceoSig}|${dSig}`;
              })
              .join('\n');
            if (sig !== lastBoardSig) {
              lastBoardSig = sig;
              orgBoard.value = { companies: res.companies, me: res.me };
            }
          })
          .catch((err: unknown) => {
            console.warn('[live-mission] org graph load failed', err);
          }),
      );
    }

    jobs.push(loadCodingTasksOnly());

    await Promise.all(jobs);
    lastSyncIso.value = new Date().toISOString();
  }

  function traceKeyForAgent(mission: MissionItem, agent: MissionAgentNode): string {
    if (agent.codingTaskId) return `coding:${agent.codingTaskId}`;
    if (agent.sessionId) return `session:${agent.sessionId}`;
    if (agent.agentId) return `agent:${agent.agentId}`;
    return `mission:${mission.id}`;
  }

  async function fetchSessionMessages(sessionId: string, fallbackSpeaker: string): Promise<MissionChatTurn[]> {
    if (!sessionId) return [];
    try {
      const page = await listSessionChatMessages(sessionId, 16);
      return page.items
        .filter((m) => (m.role === 'user' || m.role === 'assistant') && Boolean((m.content_markdown ?? '').trim()))
        .slice(-10)
        .map((m, idx) => ({
          id: m.id || `${sessionId}:m:${idx}`,
          role: m.role === 'user' ? 'user' : 'assistant',
          speaker: m.role === 'user' ? 'Me' : fallbackSpeaker,
          content: (m.content_markdown ?? '').trim(),
          createdAt: m.created_at || '',
        }));
    } catch {
      // 会话刚建立尚未落库消息时忽略
      return [];
    }
  }

  async function runInspectNode(mission: MissionItem, agent: MissionAgentNode | null, seq: number): Promise<void> {
    if (mission.delegatedRow?.sessionId) {
      const rootSid = mission.delegatedRow.sessionId;
      const treeKey = `tree:${rootSid}`;
      if (!inflightKeys.has(treeKey) && !isTraceFresh(treeKey, mission.status === 'running')) {
        inflightKeys.add(treeKey);
        getSessionTree(rootSid)
          .then((root) => {
            traceFetchedAt.set(treeKey, Date.now());
            const childAgents = sessionTreeToAgents(mission.id, root, agentByKey.value, agentById.value, traces.value);
            if (childAgents.length > 0) {
              putTrace(treeKey, { childAgents });
            }
          })
          .catch(() => {})
          .finally(() => inflightKeys.delete(treeKey));
      }
    }

    const target = agent ?? mission.agents[0] ?? null;
    if (!target) return;

    const isRunning = target.status === 'running' || mission.status === 'running';

    if (target.codingTaskId) {
      const key = `coding:${target.codingTaskId}`;
      if (inflightKeys.has(key) || isTraceFresh(key, isRunning)) return;
      inflightKeys.add(key);
      beginTraceLoading(key, seq, traces.value.has(key));
      try {
        const [detail, events] = await Promise.all([
          getCodingTask(target.codingTaskId, { skipErrorNotify: true }).catch(() => null),
          listCodingTaskEvents(target.codingTaskId, 0, 80).catch(() => []),
        ]);
        traceFetchedAt.set(key, Date.now());
        putTrace(key, codingEventsToTrace(detail, events));
      } finally {
        inflightKeys.delete(key);
        endTraceLoading(key);
      }
      return;
    }

    if (target.sessionId) {
      const key = `session:${target.sessionId}`;
      if (inflightKeys.has(key) || isTraceFresh(key, isRunning)) return;
      inflightKeys.add(key);
      beginTraceLoading(key, seq, traces.value.has(key));
      try {
        // 三个请求完全并发，最终合并为单次 putTrace，避免重复触发重算
        const [sess, tl, turns] = await Promise.all([
          getSession(target.sessionId).catch(() => null),
          getSessionTimeline(target.sessionId, { limit: 40 }).catch(() => null),
          fetchSessionMessages(target.sessionId, target.displayName),
        ]);
        traceFetchedAt.set(key, Date.now());
        if (sess || tl || turns.length > 0) {
          const patch: AgentTraceSnapshot = {
            sessionId: target.sessionId,
            ...(sess || tl ? timelineToTrace(sess, tl?.items ?? []) : {}),
            ...(turns.length > 0 ? { messages: turns } : {}),
          };
          putTrace(key, patch);
        }
      } finally {
        inflightKeys.delete(key);
        endTraceLoading(key);
      }
      return;
    }

    if (target.agentId) {
      const key = `agent:${target.agentId}`;
      if (inflightKeys.has(key) || isTraceFresh(key, isRunning)) return;
      inflightKeys.add(key);
      beginTraceLoading(key, seq, traces.value.has(key));
      try {
        const page = await searchSessions({ agent_id: target.agentId, limit: 1 });
        const latest = page.items[0] ?? null;
        traceFetchedAt.set(key, Date.now());
        if (latest?.id) {
          // timeline 与 messages 并发拉取，合并为单次 putTrace
          const [tl, turns] = await Promise.all([
            getSessionTimeline(latest.id, { limit: 30 }).catch(() => null),
            fetchSessionMessages(latest.id, target.displayName),
          ]);
          putTrace(key, {
            sessionId: latest.id,
            ...timelineToTrace(latest, tl?.items ?? []),
            ...(turns.length > 0 ? { messages: turns } : {}),
          });
        }
      } catch (err) {
        console.warn('[live-mission] agent session trace load failed', err);
      } finally {
        inflightKeys.delete(key);
        endTraceLoading(key);
      }
    }
  }

  /** 按需拉取选中 Agent 或任务的真实执行明细与最近对话（带短防抖合并与 TTL 缓存，不阻塞点击瞬时切换） */
  function inspectNode(mission: MissionItem | null, agent: MissionAgentNode | null): Promise<void> {
    if (!mission || mission.origin === 'sim') return Promise.resolve();
    inspectSeq += 1;
    const seq = inspectSeq;
    if (inspectDebounceTimer) {
      clearTimeout(inspectDebounceTimer);
      inspectDebounceTimer = null;
    }
    return new Promise((resolve) => {
      inspectDebounceTimer = setTimeout(() => {
        inspectDebounceTimer = null;
        if (seq !== inspectSeq) {
          resolve();
          return;
        }
        void runInspectNode(mission, agent, seq).finally(resolve);
      }, INSPECT_DEBOUNCE_MS);
    });
  }

  function resolveFallbackAgentEntry(mission: MissionItem, agent: MissionAgentNode): AgentDirectoryEntry | null {
    if (agent.agentId) {
      const exact = agentById.value.get(agent.agentId);
      if (exact) return exact;
    }
    if (agent.rawKey) {
      const byKey = agentByKey.value.get(agent.rawKey);
      if (byKey) return byKey;
    }
    if (mission.lineName) {
      const normLine = mission.lineName.replace(/\s+/g, '').toLowerCase();
      for (const entry of agentById.value.values()) {
        if (entry.name && entry.name.replace(/\s+/g, '').toLowerCase().includes(normLine)) {
          return entry;
        }
      }
    }
    return agentById.value.values().next().value ?? null;
  }

  /** 支持对任意任务下的任意 Agent 原位发起/继续中间对话（无活跃会话时自动建会话并注入任务上下文） */
  async function steerAgent(
    mission: MissionItem,
    agent: MissionAgentNode,
    instruction: string,
  ): Promise<{ ok: boolean; message: string }> {
    const content = instruction.trim();
    if (!content) return { ok: false, message: '' };
    const nowIso = new Date().toISOString();

    if (mission.origin === 'sim') {
      const userTurn: MissionChatTurn = {
        id: `sim-u-${Date.now()}`,
        role: 'user',
        speaker: 'Me',
        content,
        createdAt: nowIso,
      };
      const pendingTurn: MissionChatTurn = {
        id: `sim-a-${Date.now()}`,
        role: 'assistant',
        speaker: agent.displayName,
        content: '…',
        createdAt: nowIso,
        pending: true,
      };
      agent.messages = [...agent.messages, userTurn, pendingTurn];
      agent.streamLines = [...agent.streamLines, `❯ ${content}`];
      agent.status = 'running';
      agent.tokensPerSec = 64;
      agent.activity = content;
      setTimeout(() => {
        agent.messages = agent.messages.map((m) =>
          m.id === pendingTurn.id
            ? {
                ...m,
                content: `${opts.t('today.mission.simReplyPrefix')}${content}`,
                pending: false,
              }
            : m,
        );
      }, 850);
      return { ok: true, message: '' };
    }

    const tKey = traceKeyForAgent(mission, agent);
    const prevMessages = traces.value.get(tKey)?.messages ?? agent.messages ?? [];
    const optimisticUser: MissionChatTurn = {
      id: `u-${Date.now()}`,
      role: 'user',
      speaker: 'Me',
      content,
      createdAt: nowIso,
    };
    const optimisticPending: MissionChatTurn = {
      id: `p-${Date.now()}`,
      role: 'assistant',
      speaker: agent.displayName,
      content: '…',
      createdAt: nowIso,
      pending: true,
    };

    if (agent.codingTaskId) {
      try {
        putTrace(tKey, { messages: [...prevMessages, optimisticUser] });
        await resumeCodingSession(agent.codingTaskId, content);
        setTimeout(() => {
          traceFetchedAt.delete(`coding:${agent.codingTaskId}`);
          const next = new Map(traces.value);
          next.delete(`coding:${agent.codingTaskId}`);
          traces.value = next;
          void inspectNode(mission, agent);
        }, 1_500);
        return { ok: true, message: '' };
      } catch (err) {
        return { ok: false, message: parseKratosApiError(err).message || 'error' };
      }
    }

    let sessionId =
      agent.sessionId ||
      mission.delegatedRow?.sessionId ||
      traces.value.get(tKey)?.sessionId ||
      traces.value.get(`mission:${mission.id}`)?.sessionId ||
      '';
    let targetKey = agent.rawKey || '';
    let createdFreshSession = false;

    if (!sessionId) {
      const dirEntry = resolveFallbackAgentEntry(mission, agent);
      if (!dirEntry?.id) {
        return { ok: false, message: opts.t('today.mission.steerUnsupported') };
      }
      try {
        const created = await createSession({
          owner_type: 'agent',
          agent_id: dirEntry.id,
          title: mission.title.slice(0, 60),
        });
        sessionId = created.id;
        targetKey = targetKey || dirEntry.key;
        createdFreshSession = true;
      } catch (err) {
        return { ok: false, message: parseKratosApiError(err).message || 'error' };
      }
    }

    const promptBody = createdFreshSession
      ? `[${mission.title}] ${mission.summary ? `(${mission.summary}) ` : ''}\n${content}`
      : content;

    putTrace(tKey, {
      sessionId,
      status: 'running',
      messages: [...prevMessages, optimisticUser, optimisticPending],
    });
    if (tKey !== `mission:${mission.id}`) {
      putTrace(`mission:${mission.id}`, { sessionId });
    }

    try {
      await sendMessage({
        session_id: sessionId,
        agent_key: targetKey || undefined,
        content: promptBody,
        request_id: `pending-user-${randomUUID()}`,
      });
      for (const delay of [1_800, 4_200, 8_000]) {
        setTimeout(() => {
          void Promise.all([
            fetchSessionMessages(sessionId, agent.displayName),
            getSessionTimeline(sessionId, { limit: 30 }).catch(() => null),
          ]).then(([turns, tl]) => {
            if (!tl && turns.length === 0) return;
            putTrace(tKey, {
              sessionId,
              ...(tl ? timelineToTrace(null, tl.items ?? []) : {}),
              ...(turns.length > 0 ? { messages: turns } : {}),
            });
          });
        }, delay);
      }
      return { ok: true, message: '' };
    } catch (err) {
      putTrace(tKey, { sessionId, messages: prevMessages });
      return { ok: false, message: parseKratosApiError(err).message || 'error' };
    }
  }

  function buildDemoMissions(): MissionItem[] {
    const nowIso = new Date().toISOString();
    const tr = opts.t;
    return [
      {
        id: 'sim:m-01',
        origin: 'sim',
        title: tr('today.mission.demo.t1Title'),
        summary: tr('today.mission.demo.t1Summary'),
        errorCode: 'HTTP 429',
        diagnosisKind: 'gm_briefing_alert',
        lineName: tr('today.mission.demo.t1Line'),
        status: 'watch',
        riskLevel: 'medium',
        source: 'gm_report',
        kind: 'decide',
        requester: tr('today.mission.demo.t1Lead'),
        createdAt: nowIso,
        dueAt: '',
        activeSince: new Date(Date.now() - 142_000).toISOString(),
        link: '/ceo/company',
        sessionLink: '',
        inboxRow: null,
        delegatedRow: null,
        reasons: [tr('today.mission.demo.t1Reason1'), tr('today.mission.demo.t1Reason2')],
        writerMode: 'model',
        note: '',
        agents: [
          {
            id: 'sim:ag-lead',
            agentId: '',
            sessionId: '',
            codingTaskId: '',
            rawKey: 'lead.digital_media',
            displayName: tr('today.mission.demo.t1Lead'),
            deptName: '',
            avatarIcon: '🎬',
            toolLogoSrc: '',
            role: 'lead',
            model: 'claude-sonnet-4',
            status: 'watch',
            tokensPerSec: null,
            activity: tr('today.mission.demo.a1Act'),
            progressPct: 86,
            callsToday: 12,
            costMicroUsd: 84_000,
            contextRatio: 0.36,
            contextUsedTokens: 46_000,
            contextMaxTokens: 128_000,
            reasoning: tr('today.mission.demo.a1Cot'),
            streamLines: [
              '[09:40:04] orchestrator.decompose -> 3 parallel sub-agents',
              '[09:41:12] inbox.request_decision -> awaiting operator confirmation',
            ],
            tools: [
              {
                id: 'sim:tl-1',
                name: 'orchestrator.decompose_mission',
                kind: 'step',
                status: 'ok',
                durationMs: 320,
                occurredAt: nowIso,
                inputJson:
                  '{\n  "parallel_agents": ["trend_scout", "media_creator", "social_publisher"],\n  "priority": "high"\n}',
                outputText: '3 sub-agent sessions initialized on shared memory scope.',
                tags: ['parallel'],
              },
              {
                id: 'sim:tl-2',
                name: 'inbox.request_human_decision',
                kind: 'gate',
                status: 'watch',
                durationMs: 410,
                occurredAt: nowIso,
                inputJson:
                  '{\n  "risk_level": "medium",\n  "failed_nodes": 1,\n  "fallback": "publish_wechat_and_retry_xhs"\n}',
                outputText: tr('today.mission.demo.a1Act'),
                tags: ['hitl'],
              },
            ],
            messages: [],
          },
          {
            id: 'sim:ag-creator',
            agentId: '',
            sessionId: '',
            codingTaskId: '',
            rawKey: 'agent.media_creator',
            displayName: tr('today.mission.demo.a2Name'),
            deptName: '',
            avatarIcon: '🎨',
            toolLogoSrc: '',
            role: 'specialist',
            model: 'gemini-2.5-pro',
            status: 'running',
            tokensPerSec: 68,
            activity: tr('today.mission.demo.a2Act'),
            progressPct: 72,
            callsToday: 9,
            costMicroUsd: 52_000,
            contextRatio: 0.3,
            contextUsedTokens: 38_400,
            contextMaxTokens: 128_000,
            reasoning: tr('today.mission.demo.a2Cot'),
            streamLines: [
              '[Shot 01 00:00-00:03] Blueprint tactical HUD zoom-in hook',
              '[Shot 02 00:03-00:09] Live multi-agent topology & tool JSON inspection',
              '[Shot 03 00:09-00:15] Streaming storyboard SRT captions...',
            ],
            tools: [
              {
                id: 'sim:tl-3',
                name: 'skill:short_video_hook_scorer',
                kind: 'skill',
                status: 'ok',
                durationMs: 540,
                occurredAt: nowIso,
                inputJson: '{\n  "aspect_ratio": "9:16",\n  "target_retention": 0.85\n}',
                outputText: 'Hook retention score: 89.4 / 100 (+24% vs baseline)',
                tags: ['skill'],
              },
              {
                id: 'sim:tl-4',
                name: 'mcp:media_gen.storyboard_stream',
                kind: 'mcp',
                status: 'running',
                durationMs: 14_200,
                occurredAt: nowIso,
                inputJson: '{\n  "shots": 6,\n  "style": "blueprint_command_center"\n}',
                outputText: '00:00:09,120 --> 00:00:15,800 [STREAMING SHOT 4/6]',
                tags: ['mcp', 'streaming'],
              },
            ],
            messages: [],
          },
          {
            id: 'sim:ag-scout',
            agentId: '',
            sessionId: '',
            codingTaskId: '',
            rawKey: 'agent.trend_scout',
            displayName: tr('today.mission.demo.a3Name'),
            deptName: '',
            avatarIcon: '📡',
            toolLogoSrc: '',
            role: 'specialist',
            model: 'deepseek-v3',
            status: 'ok',
            tokensPerSec: null,
            activity: tr('today.mission.demo.a3Act'),
            progressPct: 100,
            callsToday: 6,
            costMicroUsd: 19_000,
            contextRatio: 0.45,
            contextUsedTokens: 28_800,
            contextMaxTokens: 64_000,
            reasoning: tr('today.mission.demo.a3Act'),
            streamLines: ['[09:40:18] 42 topics scanned -> top 3 ranked artifacts saved'],
            tools: [
              {
                id: 'sim:tl-5',
                name: 'mcp:trend_radar.fetch_hotlist',
                kind: 'mcp',
                status: 'ok',
                durationMs: 1_420,
                occurredAt: nowIso,
                inputJson: '{\n  "sources": ["github_trending", "tech_news"],\n  "limit": 50\n}',
                outputText: 'Fetched 42 items, deduplicated into 3 high-ROI briefs.',
                tags: ['mcp'],
              },
            ],
            messages: [],
          },
          {
            id: 'sim:ag-pub',
            agentId: '',
            sessionId: '',
            codingTaskId: '',
            rawKey: 'agent.social_publisher',
            displayName: tr('today.mission.demo.a4Name'),
            deptName: '',
            avatarIcon: '🚀',
            toolLogoSrc: '',
            role: 'specialist',
            model: 'gpt-4o-mini',
            status: 'alert',
            tokensPerSec: null,
            activity: tr('today.mission.demo.a4Act'),
            progressPct: 50,
            callsToday: 4,
            costMicroUsd: 11_000,
            contextRatio: 0.28,
            contextUsedTokens: 18_000,
            contextMaxTokens: 64_000,
            reasoning: tr('today.mission.demo.a4Act'),
            streamLines: [
              '[09:40:52] wechat_mp.push_draft -> draft_9928174 OK',
              '[09:41:07] xiaohongshu.schedule_post -> HTTP 429 Rate Limit',
            ],
            tools: [
              {
                id: 'sim:tl-6',
                name: 'mcp:wechat_mp.push_draft',
                kind: 'mcp',
                status: 'ok',
                durationMs: 890,
                occurredAt: nowIso,
                inputJson: '{\n  "only_draft": true\n}',
                outputText: '{"ok": true, "draft_media_id": "wx_9928174"}',
                tags: ['mcp'],
              },
              {
                id: 'sim:tl-7',
                name: 'mcp:xiaohongshu.schedule_post',
                kind: 'mcp',
                status: 'alert',
                durationMs: 640,
                occurredAt: nowIso,
                inputJson: '{\n  "publish_at": "11:30",\n  "idempotency_key": "xhs_1206_m01"\n}',
                outputText: 'ERROR 429: {"code": 42901, "message": "API rate limit exceeded, retry after 30s"}',
                tags: ['http_429', 'retryable'],
              },
            ],
            messages: [],
          },
        ],
      },
      {
        id: 'sim:m-02',
        origin: 'sim',
        title: tr('today.mission.demo.t2Title'),
        summary: tr('today.mission.demo.t2Summary'),
        errorCode: '',
        diagnosisKind: 'delegated_running',
        lineName: tr('today.mission.demo.t2Line'),
        status: 'running',
        riskLevel: 'low',
        source: 'coding_task',
        kind: 'running',
        requester: 'Claude Code',
        createdAt: nowIso,
        dueAt: '',
        activeSince: new Date(Date.now() - 95_000).toISOString(),
        link: '/tasks',
        sessionLink: '',
        inboxRow: null,
        delegatedRow: null,
        reasons: [],
        writerMode: '',
        note: '',
        agents: [
          {
            id: 'sim:ag-cc',
            agentId: '',
            sessionId: '',
            codingTaskId: '',
            rawKey: 'cc:wt/auth-fix',
            displayName: 'Claude Code',
            deptName: '',
            avatarIcon: '',
            toolLogoSrc: toolIcon('claude'),
            role: 'coding_worker',
            model: 'claude-sonnet-4',
            status: 'running',
            tokensPerSec: 54,
            activity: 'go test -tags pgvector -race ./internal/server/middleware/...',
            progressPct: 78,
            callsToday: 14,
            costMicroUsd: 126_000,
            contextRatio: 0.32,
            contextUsedTokens: 64_000,
            contextMaxTokens: 200_000,
            reasoning: tr('today.mission.demo.t2Summary'),
            streamLines: [
              '$ go test -tags pgvector -race ./internal/server/middleware/...',
              '--- PASS: TestForceResetHTTPFilter_BlocksCustomRoutes (0.04s)',
              '=== RUN   TestPermissionRegistry_AllSensitiveDomainsCovered',
            ],
            tools: [
              {
                id: 'sim:tl-8',
                name: 'acp:edit_file("force_reset_test.go")',
                kind: 'diff',
                status: 'ok',
                durationMs: 430,
                occurredAt: nowIso,
                inputJson:
                  '{\n  "path": "internal/server/middleware/force_reset_test.go",\n  "additions": 28,\n  "deletions": 6\n}',
                outputText: '+ t.Run("custom_http_route_blocked_on_force_reset", ...)',
                tags: ['worktree'],
              },
              {
                id: 'sim:tl-9',
                name: 'pty:bash("go test -tags pgvector -race ...")',
                kind: 'pty',
                status: 'running',
                durationMs: 9_100,
                occurredAt: nowIso,
                inputJson: '{\n  "cwd": "~/.aranea/worktrees/wt-auth-fix"\n}',
                outputText: 'PASS 12/14 packages · running race detector...',
                tags: ['pty'],
              },
            ],
            messages: [],
          },
          {
            id: 'sim:ag-cx',
            agentId: '',
            sessionId: '',
            codingTaskId: '',
            rawKey: 'cx:wt/contract',
            displayName: 'Codex',
            deptName: '',
            avatarIcon: '',
            toolLogoSrc: toolIcon('codex'),
            role: 'coding_worker',
            model: 'codex-mini',
            status: 'watch',
            tokensPerSec: null,
            pendingApprovalId: 'sim-perm-make-api',
            activity: 'permission_gate: make api',
            progressPct: 48,
            callsToday: 5,
            costMicroUsd: 31_000,
            contextRatio: 0.19,
            contextUsedTokens: 24_000,
            contextMaxTokens: 128_000,
            reasoning: 'make api codegen check requires workspace write confirmation.',
            streamLines: ['[09:42:01] awaiting operator approval for: make api'],
            tools: [
              {
                id: 'sim:tl-10',
                name: 'permission_gate("make api")',
                kind: 'gate',
                status: 'watch',
                durationMs: null,
                occurredAt: nowIso,
                inputJson: '{\n  "command": "make api",\n  "worktree": "wt/contract"\n}',
                outputText: 'Waiting for one-time execution approval.',
                tags: ['approval'],
              },
            ],
            messages: [],
          },
        ],
      },
    ];
  }

  function toggleDemoMode(force?: boolean) {
    const next = force ?? !demoMode.value;
    demoMode.value = next;
    if (next) simItems.value = buildDemoMissions();
  }

  async function confirmGateDecision(
    mission: MissionItem,
    agent: MissionAgentNode,
    decision: 'approve' | 'deny',
  ): Promise<{ ok: boolean; message: string }> {
    if (mission.origin === 'sim') {
      const m = simItems.value.find((x) => x.id === mission.id);
      const ag = m?.agents.find((a) => a.id === agent.id);
      if (!ag) return { ok: false, message: '' };
      ag.pendingApprovalId = '';
      if (decision === 'deny') {
        ag.status = 'idle';
        ag.tokensPerSec = null;
        ag.activity = opts.t('today.mission.gateDenied');
        for (const tl of ag.tools) {
          if (tl.kind === 'gate' && tl.status === 'watch') {
            tl.status = 'alert';
            tl.outputText = 'Denied by operator.';
          }
        }
        return { ok: true, message: opts.t('today.mission.gateDenied') };
      }

      ag.status = 'running';
      ag.tokensPerSec = 46;
      ag.progressPct = 76;
      ag.activity = 'make api -> protoc-gen-aranea-auth';
      for (const tl of ag.tools) {
        if (tl.kind === 'gate' && tl.status === 'watch') {
          tl.status = 'running';
          tl.outputText = 'Running make api...';
        }
      }
      setTimeout(() => {
        ag.status = 'ok';
        ag.tokensPerSec = null;
        ag.progressPct = 100;
        ag.activity = 'make api: permission_registry_gen.go verified (0 drift)';
        ag.streamLines = [...ag.streamLines, '[OK] make api completed · 0 permission drift'];
        for (const tl of ag.tools) {
          if (tl.kind === 'gate' && tl.status === 'running') {
            tl.status = 'ok';
            tl.durationMs = 780;
            tl.outputText = 'make api succeeded: permission_registry_gen.go is up to date.';
          }
        }
      }, 1_300);
      return { ok: true, message: opts.t('today.mission.gateApproved') };
    }

    if (!agent.codingTaskId || !agent.pendingApprovalId) {
      return { ok: false, message: opts.t('today.mission.steerUnsupported') };
    }
    try {
      await confirmCodingPermission(agent.codingTaskId, agent.pendingApprovalId, decision);
      const key = `coding:${agent.codingTaskId}`;
      traceFetchedAt.delete(key);
      putTrace(key, {
        pendingApprovalId: '',
        status: decision === 'approve' ? 'running' : 'idle',
      });
      setTimeout(() => {
        void loadCodingTasksOnly();
        void inspectNode(mission, agent);
      }, 900);
      return {
        ok: true,
        message: opts.t(decision === 'approve' ? 'today.mission.gateApproved' : 'today.mission.gateDenied'),
      };
    } catch (err) {
      return { ok: false, message: parseKratosApiError(err).message || 'error' };
    }
  }

  function retrySimNode(missionId: string) {
    const m = simItems.value.find((x) => x.id === missionId);
    if (!m) return;
    for (const ag of m.agents) {
      if (ag.status === 'alert') {
        ag.status = 'running';
        ag.tokensPerSec = 42;
        for (const tl of ag.tools) {
          if (tl.status === 'alert') {
            tl.status = 'running';
            tl.outputText = 'Retrying with idempotency key...';
          }
        }
        setTimeout(() => {
          ag.status = 'ok';
          ag.tokensPerSec = null;
          ag.progressPct = 100;
          for (const tl of ag.tools) {
            if (tl.status === 'running') {
              tl.status = 'ok';
              tl.durationMs = 710;
              tl.outputText = '{"ok": true, "scheduled": "11:30"}';
            }
          }
        }, 1_400);
      }
    }
  }

  // 两阶段构建：基础结构层不依赖 traces；trace 叠加层按需结构共享，未变化任务保持完全相同对象引用
  const baseMissions = computed(() =>
    buildBaseMissionList({
      inboxRows: opts.inboxRows.value,
      delegatedRows: opts.delegatedRows.value,
      codingTasks: codingTasks.value,
      orgBoard: orgBoard.value,
      agentByKey: agentByKey.value,
      agentById: agentById.value,
    }),
  );

  const realMissions = computed(() => applyMissionTraces(baseMissions.value, traces.value, traceApplyCache));

  const missions = computed(() => (demoMode.value ? simItems.value : realMissions.value));

  const hasRunningMission = computed(() =>
    missions.value.some((m) => m.status === 'running' || m.origin === 'sim' || m.agents.some((a) => a.status === 'running')),
  );

  function scheduleWsRefresh(delayMs = WS_DEBOUNCE_MS) {
    if (streamPaused.value || document.hidden) return;
    if (wsDebounceTimer) return;
    wsDebounceTimer = setTimeout(() => {
      wsDebounceTimer = null;
      void opts.refreshUpstream();
      void loadCodingTasksOnly();
    }, delayMs);
  }

  function refreshSessionTreeLive(rootSid: string) {
    if (!rootSid) return;
    const rec = baseMissions.value.find(
      (r) => r.mission.delegatedRow?.sessionId === rootSid || r.mission.agents.some((a) => a.sessionId === rootSid),
    );
    if (!rec) return;
    const treeKey = `tree:${rootSid}`;
    traceFetchedAt.delete(treeKey);
    if (inflightKeys.has(treeKey)) return;
    inflightKeys.add(treeKey);
    getSessionTree(rootSid)
      .then((root) => {
        traceFetchedAt.set(treeKey, Date.now());
        const childAgents = sessionTreeToAgents(rec.mission.id, root, agentByKey.value, agentById.value, traces.value);
        if (childAgents.length > 0) {
          putTrace(treeKey, { childAgents });
        }
      })
      .catch(() => {})
      .finally(() => inflightKeys.delete(treeKey));
  }

  function handleV2Event(envelope: V2WsEnvelope) {
    if (streamPaused.value) return;
    const kind = envelope.kind;
    const rootSid = (envelope.session_id ?? '').trim();
    const now = Date.now();

    if (kind === 'step.streaming') {
      const p = envelope.payload as StepStreamingPayload;
      const chunk = p?.DeltaChunk ?? '';
      if (!chunk) return;
      const targetSid = (p.StepID && stepSessionMap.get(p.StepID)) || rootSid;
      if (!targetSid) return;

      let meter = streamMeters.get(targetSid);
      if (!meter) {
        meter = { buckets: [], lastEmitMs: 0, lastChunkMs: now, stepText: new Map() };
        streamMeters.set(targetSid, meter);
      }
      meter.lastChunkMs = now;
      meter.buckets.push({ ts: now, tokens: estimateTextTokens(chunk) });
      const cutoff = now - 2_500;
      while (meter.buckets.length > 1 && (meter.buckets[0]?.ts ?? now) < cutoff) {
        meter.buckets.shift();
      }
      if (p.StepID) {
        const prevText = meter.stepText.get(p.StepID) ?? '';
        const merged = (prevText + chunk).slice(-480);
        meter.stepText.set(p.StepID, merged);
        if (meter.stepText.size > 16) {
          const oldestKey = meter.stepText.keys().next().value;
          if (oldestKey) meter.stepText.delete(oldestKey);
        }
      }

      if (now - meter.lastEmitMs >= 240) {
        meter.lastEmitMs = now;
        const sumTokens = meter.buckets.reduce((acc, b) => acc + b.tokens, 0);
        const spanSec = Math.max(0.45, (now - (meter.buckets[0]?.ts ?? now)) / 1000);
        const tps = Math.max(1, Math.min(180, Math.round(sumTokens / spanSec)));
        const key = `session:${targetSid}`;
        const prevSnap = traces.value.get(key);
        const liveBuf = p.StepID ? (meter.stepText.get(p.StepID) ?? '').trim() : '';
        const tailLines = liveBuf
          ? liveBuf
              .split(/\r?\n/)
              .map((l) => l.trim())
              .filter(Boolean)
              .slice(-6)
              .map((l) => l.slice(0, 140))
          : undefined;
        putTrace(key, {
          sessionId: targetSid,
          status: 'running',
          tokensPerSec: tps,
          ...(liveBuf ? { reasoning: liveBuf.slice(0, 360) } : {}),
          ...(tailLines && tailLines.length > 0
            ? { streamLines: [...(prevSnap?.streamLines ?? []).slice(-4), ...tailLines].slice(-8) }
            : {}),
        });
      }
      return;
    }

    if (kind === 'step.created' || kind === 'step.updated' || kind === 'step.completed' || kind === 'step.failed') {
      const step = (envelope.payload as StepCreatedPayload | StepUpdatedPayload)?.Step;
      if (!step) return;
      const targetSid = (step.SessionID || rootSid).trim();
      if (step.ID && targetSid) {
        stepSessionMap.set(step.ID, targetSid);
        if (stepSessionMap.size > 256) {
          const firstKey = stepSessionMap.keys().next().value;
          if (firstKey) stepSessionMap.delete(firstKey);
        }
      }
      if (!targetSid) return;
      const key = `session:${targetSid}`;
      const prev = traces.value.get(key);
      const span = v2StepToToolSpan(step);
      if (span) {
        const prevTools = prev?.tools ? [...prev.tools] : [];
        const idx = prevTools.findIndex((t) => t.id === span.id);
        if (idx >= 0) prevTools[idx] = span;
        else prevTools.push(span);
        const nextTools: MissionToolSpan[] = prevTools.slice(-12);
        const agStatus = span.status === 'alert' ? 'alert' : span.status === 'watch' ? 'watch' : 'running';
        putTrace(key, {
          sessionId: targetSid,
          status: agStatus,
          activity: span.name,
          tools: nextTools,
        });
      } else {
        const body = (step.Content || step.Reasoning || '').trim();
        if (body) {
          const firstLine = body.split(/\r?\n/)[0]?.slice(0, 140) ?? '';
          const nextLines = firstLine ? [...(prev?.streamLines ?? []), firstLine].slice(-8) : prev?.streamLines;
          putTrace(key, {
            sessionId: targetSid,
            reasoning: body.slice(0, 360),
            ...(nextLines ? { streamLines: nextLines } : {}),
          });
        }
      }
      if (kind === 'step.completed' || kind === 'step.failed') {
        scheduleWsRefresh();
      }
      return;
    }

    if (
      kind === 'member_session.created' ||
      kind === 'member_session.updated' ||
      kind === 'team_stage.created' ||
      kind === 'team_stage.updated'
    ) {
      const ms = (envelope.payload as MemberSessionEventPayload)?.MemberSession;
      const treeSid = rootSid || (ms as unknown as { ParentSessionID?: string })?.ParentSessionID || '';
      if (treeSid) refreshSessionTreeLive(treeSid);
      scheduleWsRefresh(800);
      return;
    }

    if (kind === 'turn.started') {
      const turn = (envelope.payload as TurnEventPayload)?.Turn;
      const sid = (turn?.SessionID || rootSid).trim();
      if (sid) {
        putTrace(`session:${sid}`, { sessionId: sid, status: 'running' });
      }
      if (rootSid && turn?.ParentTurnID) refreshSessionTreeLive(rootSid);
      scheduleWsRefresh(800);
      return;
    }

    if (
      kind === 'turn.completed' ||
      kind === 'turn.failed' ||
      kind === 'task.completed' ||
      kind === 'task.failed' ||
      kind === 'task.cancelled'
    ) {
      const turn = (envelope.payload as TurnEventPayload)?.Turn;
      const sid = (turn?.SessionID || rootSid).trim();
      if (sid) {
        streamMeters.delete(sid);
        const endStatus = kind.endsWith('.failed') ? 'alert' : 'ok';
        putTrace(`session:${sid}`, {
          sessionId: sid,
          status: endStatus,
          tokensPerSec: null,
          ...(endStatus === 'ok' ? { progressPct: 100 } : {}),
        });
      }
      scheduleWsRefresh(450);
      return;
    }

    scheduleWsRefresh();
  }

  // 对当前处于「运行中」的真实任务自动预热一次工具链与子会话拓扑，使左卡无需点击即可直接浮现真实工具列表
  watch(
    baseMissions,
    (records) => {
      let prefetched = 0;
      for (const rec of records) {
        if (rec.mission.status !== 'running') continue;
        if (prefetched >= 4) break;
        prefetched += 1;
        if (prefetchedRunningIds.has(rec.mission.id)) continue;
        prefetchedRunningIds.add(rec.mission.id);
        for (const ag of rec.mission.agents) {
          void runInspectNode(rec.mission, ag, inspectSeq);
        }
      }
    },
    { immediate: true },
  );

  async function refreshActiveCodingTraces(): Promise<void> {
    const active = codingTasks.value.filter((c) => c.id && (c.status === 'running' || c.status === 'dispatched'));
    if (active.length === 0) return;
    await loadCodingTasksOnly();
    await Promise.all(
      active.slice(0, 4).map(async (ct) => {
        if (!ct.id) return;
        const key = `coding:${ct.id}`;
        if (inflightKeys.has(key)) return;
        inflightKeys.add(key);
        try {
          const [detail, events] = await Promise.all([
            getCodingTask(ct.id, { skipErrorNotify: true }).catch(() => ct),
            listCodingTaskEvents(ct.id, 0, 80).catch(() => []),
          ]);
          traceFetchedAt.set(key, Date.now());
          putTrace(key, codingEventsToTrace(detail, events));
        } finally {
          inflightKeys.delete(key);
        }
      }),
    );
  }

  async function refreshNow(): Promise<void> {
    await Promise.all([opts.refreshUpstream(), loadDirectoryAndBoard()]);
  }

  onMounted(() => {
    void loadDirectoryAndBoard();

    wsConsumerId = acquireGlobalWsConsumer({
      channels: ['monitor', 'chat', 'system'],
      logEnabled: false,
      onConnected: () => {
        wsConnected.value = true;
      },
      onDisconnected: () => {
        wsConnected.value = false;
      },
      onMonitorEvent: () => scheduleWsRefresh(),
      onV2Event: (envelope) => handleV2Event(envelope),
    });

    pollTimer = setInterval(() => {
      if (!document.hidden && !streamPaused.value) void loadCodingTasksOnly();
    }, CODING_REFRESH_MS);

    dirTimer = setInterval(() => {
      if (!document.hidden && !streamPaused.value) void loadDirectoryAndBoard();
    }, DIRECTORY_REFRESH_MS);

    clockTimer = setInterval(() => {
      if (streamPaused.value || document.hidden) return;
      // 仅在真正有运行中任务、流式计量器未归零或演练沙箱时才推进秒级时钟，静止态零重渲染
      if (!demoMode.value && !hasRunningMission.value && streamMeters.size === 0) return;
      pulseTick.value += 1;
      if (demoMode.value) {
        for (const m of simItems.value) {
          for (const ag of m.agents) {
            if (ag.status === 'running' && ag.tokensPerSec !== null) {
              const delta = Math.floor(Math.random() * 7) - 3;
              ag.tokensPerSec = Math.max(28, Math.min(88, ag.tokensPerSec + delta));
            }
          }
        }
        return;
      }

      // 真实流：超过 2.6 秒无新增量时自动将 tok/s 清零，避免流暂停后残留旧速率
      const now = Date.now();
      for (const [sid, meter] of streamMeters.entries()) {
        if (now - meter.lastChunkMs > 2_600) {
          streamMeters.delete(sid);
          const key = `session:${sid}`;
          if (traces.value.get(key)?.tokensPerSec != null) {
            putTrace(key, { tokensPerSec: null });
          }
        }
      }

      // 真实运行中的 ACP 编码工具（Claude Code / Codex）每 3 秒增量同步工具步骤与速率
      if (pulseTick.value % 3 === 0) {
        void refreshActiveCodingTraces();
      }
    }, 1_000);
  });

  watch(
    () => nav.permissions.join(','),
    () => void loadDirectoryAndBoard(),
  );

  onUnmounted(() => {
    if (wsConsumerId) releaseGlobalWsConsumer(wsConsumerId);
    if (pollTimer) clearInterval(pollTimer);
    if (dirTimer) clearInterval(dirTimer);
    if (clockTimer) clearInterval(clockTimer);
    if (wsDebounceTimer) clearTimeout(wsDebounceTimer);
    if (inspectDebounceTimer) clearTimeout(inspectDebounceTimer);
    if (loadingDelayTimer) clearTimeout(loadingDelayTimer);
  });

  return {
    missions,
    wsConnected,
    streamPaused,
    demoMode,
    pulseTick,
    lastSyncIso,
    traceLoadingKey,
    inspectNode,
    steerAgent,
    confirmGateDecision,
    toggleDemoMode,
    retrySimNode,
    refreshNow,
  };
}
