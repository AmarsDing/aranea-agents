// 运行台状态中心（单例）：数据轮询、当前 worktree、每个 worktree 的分屏布局、通知。
import { i18n as workflowI18n } from '../../i18n';
import { computed, reactive, watch } from 'vue';
import { Notify } from 'quasar';
import * as api from './api';
import type { AgentPreset, AgentUsage, FleetEvent, Project, Terminal, Workspace } from './api';
import { emptyLayout, newTab, openTab, sanitize, syncTerminals, type Layout, type TabKind } from './layout';

export type FleetView = 'workspace' | 'feed' | 'board' | 'runs' | 'automations' | 'checkpoints';

interface FileDraft {
  path: string;
  revision: string;
  saved: string;
  content: string;
}

const LAYOUT_KEY = 'fleet:layouts:v1';
const CURRENT_KEY = 'fleet:current:v1';
const NOTIFY_KINDS = new Set([
  'agent_done',
  'needs_input',
  'worker_done',
  'question',
  'worktree_failed',
  'automation',
  'exited', // agent 启动失败或自己退出（用户主动关闭的不会产生这类事件）
]);

function readJSON<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key);
    return raw ? (JSON.parse(raw) as T) : fallback;
  } catch {
    return fallback;
  }
}

function writeJSON(key: string, v: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(v));
  } catch {
    /* 隐私模式等存不了就算了，布局只是便利项 */
  }
}

const state = reactive({
  presets: [] as AgentPreset[],
  projects: [] as Project[],
  workspaces: [] as Workspace[],
  terminals: [] as Terminal[],
  events: [] as FleetEvent[],
  unread: 0,
  usage: [] as AgentUsage[],
  view: 'workspace' as FleetView,
  currentWs: readJSON<string>(CURRENT_KEY, ''),
  layouts: {} as Record<string, Layout>,
  fileDrafts: new Map<string, FileDraft>(),
  previewURLs: new Map<string, string>(),
  loaded: false,
  error: '',
  jumpOpen: false,
  createOpen: false,
  createProjectId: '',
  lastEventId: '',
});

{
  const stored = readJSON<Record<string, unknown>>(LAYOUT_KEY, {});
  for (const [k, v] of Object.entries(stored)) state.layouts[k] = sanitize(v);
}

let saveTimer: ReturnType<typeof setTimeout> | null = null;
function saveLayouts() {
  if (saveTimer) clearTimeout(saveTimer);
  saveTimer = setTimeout(() => writeJSON(LAYOUT_KEY, state.layouts), 300);
}

// ---------- 刷新 ----------

async function refreshProjects() {
  const [presets, projects] = await Promise.all([api.listPresets(), api.listProjects()]);
  state.presets = presets;
  state.projects = projects;
}

async function refreshWorkspaces() {
  state.workspaces = await api.listWorkspaces();
  const visible = new Set(state.workspaces.map(({ id }) => id));
  for (const id of state.fileDrafts.keys()) if (!visible.has(id)) state.fileDrafts.delete(id);
  for (const id of state.previewURLs.keys()) if (!visible.has(id)) state.previewURLs.delete(id);
  if (!state.workspaces.some((w) => w.id === state.currentWs)) {
    state.currentWs = state.workspaces[0]?.id ?? '';
  }
}

async function refreshTerminals() {
  state.terminals = await api.listTerminals();
  let changed = false;
  for (const [wsId, layout] of Object.entries(state.layouts)) {
    const ids = state.terminals.filter((t) => t.workspaceId === wsId).map((t) => t.id);
    if (syncTerminals(layout, ids)) changed = true;
  }
  if (changed) saveLayouts();
}

async function refreshEvents() {
  const res = await api.listEvents(150);
  const prevTop = state.lastEventId;
  state.events = res.items;
  state.unread = res.unread;
  const top = res.items[0]?.id ?? '';
  if (prevTop && top && top !== prevTop) {
    const fresh = res.items.filter((e) => e.id > prevTop && !e.read && NOTIFY_KINDS.has(e.kind));
    fresh.slice(0, 3).forEach(notifyEvent);
  }
  state.lastEventId = top || prevTop;
}

async function refreshUsage() {
  state.usage = await api.getUsage();
}

function notifyEvent(e: FleetEvent) {
  const urgent = ['needs_input', 'question', 'worktree_failed', 'exited'].includes(e.kind);
  Notify.create({
    type: urgent ? 'warning' : 'info',
    message: e.title,
    caption: e.body ? e.body.split('\n').slice(-1)[0] : undefined,
    timeout: urgent ? 8000 : 4000,
    actions: e.workspaceId ? [{ label: workflowI18n.global.t('fleet.status.view'), color: 'white', handler: () => jumpToEvent(e) }] : [],
  });
  if (typeof Notification !== 'undefined' && Notification.permission === 'granted' && document.hidden) {
    const n = new Notification(e.title, { body: e.body.slice(0, 160), tag: e.id });
    n.onclick = () => {
      window.focus();
      jumpToEvent(e);
    };
  }
}

async function refreshAll() {
  try {
    await refreshProjects();
    await Promise.all([refreshWorkspaces(), refreshTerminals(), refreshEvents()]);
    state.error = '';
  } catch (e) {
    state.error = api.errText(e);
  } finally {
    state.loaded = true;
  }
  void refreshUsage().catch(() => undefined);
}

// ---------- 轮询（页面挂载期间） ----------
//
// C4（2026-12-08）：
// - 页面隐藏（document.hidden）时暂停全部计时器，可见时立即刷新一次并恢复；
// - 已加载且一个终端都没有时，终端 / 事件 / 工作区统一降到 30 秒；终端一出现立刻回到快档。
// 引用计数语义不变：第一个使用者启动、最后一个使用者离开才停。

export const FLEET_POLL_INTERVALS = {
  terminals: 2000,
  events: 3000,
  workspaces: 5000,
  usage: 60000,
  idle: 30000,
} as const;

let users = 0;
let fastTimers: ReturnType<typeof setInterval>[] = [];
let usageTimer: ReturnType<typeof setInterval> | null = null;
let visibilityBound = false;

const safe = (fn: () => Promise<unknown>) => () => void fn().catch(() => undefined);

function pageHidden(): boolean {
  return typeof document !== 'undefined' && document.hidden;
}

/** 已加载且没有任何终端：轮询降档。 */
function fleetIdle(): boolean {
  return state.loaded && state.terminals.length === 0;
}

function clearFastTimers() {
  fastTimers.splice(0).forEach(clearInterval);
}

function clearAllTimers() {
  clearFastTimers();
  if (usageTimer) {
    clearInterval(usageTimer);
    usageTimer = null;
  }
}

function armFastTimers() {
  clearFastTimers();
  const idle = fleetIdle();
  const every = (fast: number) => (idle ? FLEET_POLL_INTERVALS.idle : fast);
  fastTimers = [
    setInterval(safe(refreshTerminals), every(FLEET_POLL_INTERVALS.terminals)),
    setInterval(safe(refreshEvents), every(FLEET_POLL_INTERVALS.events)),
    setInterval(safe(refreshWorkspaces), every(FLEET_POLL_INTERVALS.workspaces)),
  ];
}

function armAllTimers() {
  armFastTimers();
  if (!usageTimer) usageTimer = setInterval(safe(refreshUsage), FLEET_POLL_INTERVALS.usage);
}

function onVisibilityChange() {
  if (users === 0) return;
  if (pageHidden()) {
    clearAllTimers();
    return;
  }
  safe(refreshTerminals)();
  safe(refreshEvents)();
  safe(refreshWorkspaces)();
  armAllTimers();
}

// 终端从无到有（或反之）时立刻重排节奏，不等下一个 30 秒。
watch(
  fleetIdle,
  () => {
    if (users > 0 && !pageHidden()) armFastTimers();
  },
  { flush: 'sync' },
);

function startPolling() {
  users++;
  if (users > 1) return;
  if (typeof document !== 'undefined' && !visibilityBound) {
    document.addEventListener('visibilitychange', onVisibilityChange);
    visibilityBound = true;
  }
  void refreshAll();
  if (!pageHidden()) armAllTimers();
}

function stopPolling() {
  users = Math.max(0, users - 1);
  if (users > 0) return;
  clearAllTimers();
  if (visibilityBound) {
    document.removeEventListener('visibilitychange', onVisibilityChange);
    visibilityBound = false;
  }
}

// ---------- 导航与布局 ----------

function layoutFor(wsId: string): Layout {
  let l = state.layouts[wsId];
  if (!l) {
    l = emptyLayout();
    state.layouts[wsId] = l;
  }
  const ids = state.terminals.filter((t) => t.workspaceId === wsId).map((t) => t.id);
  if (syncTerminals(l, ids)) saveLayouts();
  return l;
}

function selectWorkspace(wsId: string) {
  state.currentWs = wsId;
  state.view = 'workspace';
  writeJSON(CURRENT_KEY, wsId);
  layoutFor(wsId);
}

function focusTerminal(terminalId: string) {
  const t = state.terminals.find((x) => x.id === terminalId);
  if (!t) return;
  selectWorkspace(t.workspaceId);
  openTab(layoutFor(t.workspaceId), newTab('terminal', t.id));
  saveLayouts();
}

function openPanel(kind: Exclude<TabKind, 'terminal'>, wsId = state.currentWs) {
  if (!wsId) return;
  selectWorkspace(wsId);
  openTab(layoutFor(wsId), newTab(kind, kind));
  saveLayouts();
}

function jumpToEvent(e: FleetEvent) {
  if (e.terminalId && state.terminals.some((t) => t.id === e.terminalId)) focusTerminal(e.terminalId);
  else if (e.workspaceId && state.workspaces.some((w) => w.id === e.workspaceId)) selectWorkspace(e.workspaceId);
  if (!e.read) {
    void api
      .markEventsRead([e.id])
      .then(refreshEvents)
      .catch(() => undefined);
  }
}

async function newTerminal(wsId: string, agent: string, opts: { fullAccess?: boolean; prompt?: string } = {}) {
  try {
    const t = await api.createTerminal({
      workspaceId: wsId,
      agent,
      fullAccess: opts.fullAccess ?? false,
      prompt: opts.prompt ?? '',
    });
    state.terminals = [...state.terminals, t];
    focusTerminal(t.id);
    return t;
  } catch (e) {
    Notify.create({ type: 'negative', message: api.errText(e) });
    return null;
  }
}

function requestDesktopNotifications() {
  if (typeof Notification !== 'undefined' && Notification.permission === 'default') {
    void Notification.requestPermission();
  }
}

// ---------- 派生 ----------

const currentWorkspace = computed(() => state.workspaces.find((w) => w.id === state.currentWs) ?? null);
const currentProject = computed(() => state.projects.find((p) => p.id === currentWorkspace.value?.projectId) ?? null);
const availableAgents = computed(() => state.presets.filter((p) => p.available && p.id !== 'shell'));

/** worktree 的聚合状态：有人等你 > 有人在干活 > 有完成 > 空闲。 */
function workspaceStatus(wsId: string): string {
  const ts = state.terminals.filter((t) => t.workspaceId === wsId);
  if (ts.some((t) => t.status === 'needs_input')) return 'needs_input';
  if (ts.some((t) => t.status === 'working' || t.status === 'starting')) return 'working';
  if (ts.some((t) => t.status === 'failed')) return 'failed';
  if (ts.some((t) => t.status === 'done')) return 'done';
  if (ts.some((t) => t.status === 'idle')) return 'idle';
  return '';
}

function agentLabel(id: string): string {
  return state.presets.find((p) => p.id === id)?.label ?? (id === 'shell' ? workflowI18n.global.t('fleet.terminal.title') : id);
}

export function useFleet() {
  return {
    state,
    currentWorkspace,
    currentProject,
    availableAgents,
    refreshAll,
    refreshWorkspaces,
    refreshTerminals,
    refreshEvents,
    refreshUsage,
    startPolling,
    stopPolling,
    layoutFor,
    saveLayouts,
    selectWorkspace,
    focusTerminal,
    openPanel,
    jumpToEvent,
    newTerminal,
    workspaceStatus,
    agentLabel,
    requestDesktopNotifications,
  };
}

/** 相对时间：刚刚 / 3 分 / 2 时 / 5 天。 */
export function ago(iso: string): string {
  if (!iso) return '';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return '';
  const sec = Math.max(0, (Date.now() - t) / 1000);
  if (sec < 45) return workflowI18n.global.t('fleet.status.justNow');
  if (sec < 3600) return workflowI18n.global.t('fleet.status.minutesAgo', { minutes: Math.round(sec / 60) });
  if (sec < 86400) return workflowI18n.global.t('fleet.status.hoursAgo', { hours: Math.round(sec / 3600) });
  return workflowI18n.global.t('fleet.status.daysAgo', { days: Math.round(sec / 86400) });
}

const STATUS_LABEL_KEYS: Record<string, string> = {
  starting: 'fleet.status.starting',
  working: 'fleet.board.working',
  needs_input: 'fleet.board.needsYou',
  done: 'fleet.board.finished',
  idle: 'fleet.board.idle',
  exited: 'fleet.status.exited',
  failed: 'fleet.status.failedExit',
  shell: 'fleet.terminal.title',
  creating: 'fleet.status.creating',
};

export function fleetStatusLabel(status: string): string {
  const key = STATUS_LABEL_KEYS[status];
  return key ? workflowI18n.global.t(key) : status;
}
