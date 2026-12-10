<template>
  <section
    ref="treeEl"
    class="kb-tree"
    :data-perspective="perspective"
    :aria-label="t('company.treeLabel')"
  >
    <svg class="kb-wires" aria-hidden="true">
      <path v-for="wire in wires" :key="wire.key" :d="wire.d" :style="{ stroke: wire.color }" />
    </svg>

    <!-- 集团顶层指挥枢纽：我的拍板/在办闭环 + 个人待办 + 今日总投入 -->
    <div
      class="kb-node kb-me kb-preview-root kb-glass"
      @contextmenu.stop.prevent="emit('context', { kind: 'me', event: $event })"
    >
      <button
        type="button"
        class="kb-preview-identity"
        :aria-label="t('company.me.title')"
        :title="t('company.me.title')"
        :aria-pressed="selected === 'me'"
        @click="emit('select', 'me')"
      >
        <span class="kb-cyber-core" aria-hidden="true">
          <img src="/assets/board-command-core.png" alt="" width="36" height="36" />
        </span>
        <span class="kb-root-title">
          <strong>{{ t('company.overview.myDesk') }}</strong>
          <small class="kb-mono">
            {{ t('company.overview.companyCount', { n: board.companies.length }) }}
          </small>
        </span>
      </button>

      <div class="kb-loop kb-preview-root-loop" role="group" :aria-label="t('company.attention.queueFilters')">
        <button
          v-for="entry in queueModes"
          :key="entry"
          type="button"
          class="kb-loop__cell kb-preview-cell"
          :class="`kb-loop__cell--${entry}`"
          :aria-label="t(`company.loop.${entry}`) + ' ' + queueValue(entry)"
          :title="isIncompleteLane(entry, partial) ? t('company.overview.queueIncomplete') : undefined"
          :aria-pressed="activeQueue === entry"
          @click="emit('queue', entry)"
        >
          <b class="kb-mono">{{ queueValue(entry) }}</b>
          <span class="kb-preview-cell-label">{{ t(`company.loop.${entry}`) }}</span>
        </button>
      </div>

      <div class="kb-command-root-meta">
        <router-link
          v-if="personalTodoCount !== undefined"
          class="kb-root-stat"
          :to="{ name: 'tasks' }"
        >
          <strong class="kb-mono">{{ personalTodoCount }}</strong>
          <span>{{ t('company.command.myTodoShort') }}</span>
        </router-link>
        <span class="kb-root-stat kb-command-root-spend" :title="t('company.costToday')">
          <strong class="kb-mono">{{ partial.includes('usage') ? '—' : money(board.me.costMicro) }}</strong>
          <span>{{ t('company.command.organizationSpend') }}</span>
        </span>
      </div>
    </div>

    <p v-if="board.companies.length === 0" class="kb-note">
      {{ t('company.noCompany') }}
      <router-link class="kb-link" to="/settings/organization">{{ t('company.goOrg') }}</router-link>
    </p>

    <nav v-if="board.companies.length > PAGE_SIZE" class="kb-tree-pages" :aria-label="t('company.command.orgPages')">
      <button
        type="button"
        :disabled="start === 0"
        :aria-label="t('company.command.prevCompanies')"
        @click="pageBy(-1)"
      >
        <q-icon name="chevron_left" size="16px" />
      </button>
      <span class="kb-mono" aria-live="polite">
        {{ start + 1 }}–{{ start + visibleCompanies.length }} / {{ board.companies.length }}
      </span>
      <button
        type="button"
        :disabled="start >= lastStart"
        :aria-label="t('company.command.nextCompanies')"
        @click="pageBy(1)"
      >
        <q-icon name="chevron_right" size="16px" />
      </button>
    </nav>

    <div v-if="board.companies.length" class="kb-cols" :style="{ '--kb-cols': visibleCompanies.length }">
      <div
        v-for="(co, ci) in visibleCompanies"
        :key="co.id"
        class="kb-col"
        :style="{ '--kb-c': lineColor(start + ci) }"
        :data-company="co.id"
      >
        <div class="kb-lab kb-mono">
          <span>↓ {{ t('company.edge.work', { n: partial.includes('delegated') ? '—' : inFlight(co.loop) }) }}</span>
          <span :class="{ 'kb-lab__hot': co.loop.waiting > 0 }">
            ↑
            {{
              partial.includes('inbox')
                ? '—'
                : co.loop.waiting > 0
                  ? t('company.edge.waiting', { n: co.loop.waiting })
                  : t('company.edge.noWaiting')
            }}
          </span>
        </div>

        <article
          class="kb-co kb-glass"
          :class="[`kb-co--${co.state}`, { 'kb-co--folded': folded.has(co.id) }]"
          @contextmenu.stop.prevent="emit('context', { kind: 'co', companyId: co.id, event: $event })"
        >
          <button
            type="button"
            class="kb-node kb-co__body"
            :aria-pressed="selected === `co:${co.id}`"
            @click="emit('select', `co:${co.id}`)"
          >
            <span class="kb-row kb-co__head">
              <span class="kb-co__mark" aria-hidden="true" />
              <span class="kb-node__name" :title="co.name">{{ co.name }}</span>
              <span
                class="kb-co__top-stats kb-mono"
                :title="t(partial.includes('usage') ? 'company.overview.usageUnavailable' : 'company.costToday')"
              >
                <span class="kb-co__top-tokens">{{ partial.includes('usage') ? '—' : compactTokens(co.tokens) }}</span>
                <span class="kb-co__top-sep" aria-hidden="true">·</span>
                <span class="kb-co__top-spend">{{ partial.includes('usage') ? '—' : money(co.costMicro) }}</span>
              </span>
              <span
                class="kb-status-lamp"
                :class="`kb-status-lamp--${companySeverity(co)}`"
                role="img"
                :title="companySeverityLabel(co)"
                :aria-label="companySeverityLabel(co)"
              />
            </span>
            <BoardLoop :loop="co.loop" :partial="partial" small />
          </button>

          <button
            type="button"
            class="kb-company-fold"
            :aria-expanded="!folded.has(co.id)"
            :aria-label="
              t(folded.has(co.id) ? 'company.unfoldCompany' : 'company.command.foldCompany', { name: co.name })
            "
            @click="emit('toggleCompany', co.id)"
          >
            <q-icon :name="folded.has(co.id) ? 'chevron_right' : 'expand_more'" size="16px" />
          </button>

          <!-- 子公司经营、项目进度偏差与总经理巡视状态条 -->
          <div
            v-if="hasCompanyOpsStrip(co) && !folded.has(co.id)"
            class="kb-co-projects"
          >
            <button
              v-if="projectsByCompany && (projectsByCompany.get(co.id)?.length || projectsCapped)"
              type="button"
              class="kb-co-projects__count"
              :aria-label="t('company.command.companyProjects', { name: co.name })"
              @click="emit('projects', co.id, $event)"
            >
              <q-icon name="folder_open" size="15px" />
              <span>{{
                t('company.command.projectsCount', {
                  n: String(projectsByCompany.get(co.id)?.length ?? 0) + (projectsCapped ? '+' : ''),
                })
              }}</span>
              <span v-if="companyAvgProgress(co.id) !== null" class="kb-co-projects__avg kb-mono">
                {{ companyAvgProgress(co.id) }}%
              </span>
              <q-icon name="chevron_right" size="14px" />
            </button>

            <button
              v-if="co.gm?.lastReport && !co.gm.lastReport.acked"
              type="button"
              class="kb-gm-pill kb-gm-pill--unread"
              @click="emit('select', `co:${co.id}`)"
            >
              <q-icon name="radar" size="13px" aria-hidden="true" />
              <span>{{ t('company.command.gmUnreadBadge') }}</span>
            </button>

            <router-link
              v-for="project in projectsByCompany?.get(co.id)?.slice(0, 1)"
              :key="project.id"
              class="kb-co-projects__lead"
              :class="`kb-co-projects__lead--${project.effective_health}`"
              :title="project.name"
              :to="{ name: 'projects', query: { project: project.id } }"
            >
              <span>{{ project.name }}</span>
              <small class="kb-mono">{{ projectLeadBadge(project) }}</small>
            </router-link>
          </div>

          <button
            v-if="folded.has(co.id)"
            type="button"
            class="kb-folded"
            :aria-label="t('company.unfoldCompany', { name: co.name })"
            @click="unfoldCompany(co.id, $event)"
          >
            {{
              t('company.foldedNote', {
                n: co.depts.length,
                hot: co.depts.filter((d) => d.state === 'attention').length,
              })
            }}
          </button>

          <ul v-else class="kb-spine">
            <li v-if="co.depts.length === 0" class="kb-branch kb-empty">{{ t('company.noDepts') }}</li>
            <li v-for="dept in co.depts" :key="dept.id" class="kb-branch">
              <div
                class="kb-dept"
                :class="[`kb-dept--${dept.state}`, { 'kb-dept--opened': opened.has(dept.id) }]"
                @contextmenu.stop.prevent="
                  emit('context', { kind: 'dept', companyId: co.id, deptId: dept.id, event: $event })
                "
              >
                <button
                  type="button"
                  class="kb-dept__body"
                  :aria-pressed="selected === `dept:${co.id}:${dept.id}`"
                  :aria-expanded="dept.agents.length ? opened.has(dept.id) : undefined"
                  @click="onClickDept(co.id, dept)"
                >
                  <q-icon
                    class="kb-dept__icon"
                    :class="`kb-dept__icon--${dept.state}`"
                    :name="dept.state === 'attention' ? 'flag' : departmentIcon(dept.name)"
                    size="16px"
                    aria-hidden="true"
                  />
                  <span class="kb-dept__summary">
                    <span class="kb-dept__name" :title="dept.name">{{ dept.name }}</span>
                    <span
                      v-for="badge in badges(dept).slice(0, 1)"
                      :key="badge.key"
                      class="kb-badge"
                      :class="`kb-badge--${badge.key}`"
                    >
                      {{ t(`company.badge.${badge.key}`, { n: badge.n }) }}
                    </span>
                  </span>
                  <span class="kb-sr">{{ t(`company.state.${dept.state}`) }}</span>
                  <span class="kb-dept__meter kb-command-track" aria-hidden="true">
                    <i
                      :style="{
                        width: deptMeterWidth(dept),
                      }"
                    />
                  </span>
                  <span class="kb-dept__fig kb-mono" :title="t('company.activeLabel')">
                    {{ deptFigure(dept) }}
                  </span>
                  <q-icon
                    v-if="dept.agents.length"
                    class="kb-dept__chevron"
                    :name="opened.has(dept.id) ? 'expand_more' : 'keyboard_arrow_right'"
                    size="16px"
                    aria-hidden="true"
                  />
                </button>
              </div>
              <ul v-if="opened.has(dept.id)" class="kb-spine kb-spine--agents">
                <li v-for="agent in dept.agents" :key="agent.id" class="kb-branch">
                  <button
                    type="button"
                    class="kb-agent"
                    :class="`kb-agent--${agent.state}`"
                    :aria-pressed="selected === `agent:${co.id}:${dept.id}:${agent.id}`"
                    @click="emit('select', `agent:${co.id}:${dept.id}:${agent.id}`)"
                    @contextmenu.stop.prevent="
                      emit('context', {
                        kind: 'agent',
                        companyId: co.id,
                        deptId: dept.id,
                        agentId: agent.id,
                        event: $event,
                      })
                    "
                  >
                    <span class="kb-dot" :class="`kb-dot--${agent.state}`" aria-hidden="true" />
                    <span class="kb-agent__main">
                      <span class="kb-agent__name" :title="agent.name">{{ agent.name }}</span>
                      <span v-if="agent.id === dept.lead?.id" class="kb-agent__pos">{{ t('company.deptLead') }}</span>
                      <span v-else-if="agent.position && agent.position !== agent.name" class="kb-agent__pos">{{
                        agent.position
                      }}</span>
                    </span>
                    <span class="kb-agent__val kb-mono" :class="{ 'kb-agent__val--hot': agent.state === 'attention' }">
                      {{ agentValue(agent) }}
                    </span>
                  </button>
                </li>
              </ul>
            </li>
          </ul>
        </article>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import BoardLoop from './BoardLoop.vue';
import type { CommandPerspective, ProjectVarianceRow } from '../../features/company/commandFacts';
import {
  compactTokens,
  isIncompleteLane,
  money,
  shortTime,
  type Board,
  type BoardAgent,
  type CompanyNode,
  type DeptNode,
  type Loop,
  type PartialSource,
} from '../../features/company/tree';
import type { OfficeProjectRow } from '../../features/office/types';

export interface TreeContextEvent {
  kind: 'me' | 'co' | 'dept' | 'agent';
  companyId?: string;
  deptId?: string;
  agentId?: string;
  event: MouseEvent;
}

const departments: [RegExp, string][] = [
  [/总经|综合|office/i, 'work_outline'], // i18n-exempt
  [/策划|创意/, 'lightbulb_outline'], // i18n-exempt
  [/美术|品牌|设计/, 'palette'], // i18n-exempt
  [/音频|声音/, 'graphic_eq'], // i18n-exempt
  [/内容|创作/, 'layers'], // i18n-exempt
  [/商务|销售|市场/, 'trending_up'], // i18n-exempt
  [/媒介|媒体|推广|投放/, 'campaign'], // i18n-exempt
  [/财务/, 'account_balance_wallet'], // i18n-exempt
  [/客服|支持/, 'headset_mic'], // i18n-exempt
  [/社区|运营/, 'groups'], // i18n-exempt
  [/Godot|Unity|Unreal|引擎|工程|技术/i, 'code'], // i18n-exempt
  [/数据/, 'storage'], // i18n-exempt
  [/创新|研究/, 'science'], // i18n-exempt
  [/医学|医疗|临床|健康/, 'health_and_safety'], // i18n-exempt
];
const departmentIcon = (name: string) => departments.find(([pattern]) => pattern.test(name))?.[1] ?? 'account_tree';

const LINE_COLORS = [1, 2, 5, 6, 3, 4];

type QueueLane = 'waiting' | 'running' | 'stuck' | 'review';
type SeverityLamp = 'danger' | 'warn' | 'run' | 'ok' | 'idle';
const queueModes: QueueLane[] = ['waiting', 'running', 'stuck', 'review'];

type ProjectItem = OfficeProjectRow & Partial<Pick<ProjectVarianceRow, 'deviation_pct'>>;

const props = withDefaults(
  defineProps<{
    perspective?: CommandPerspective;
    personalTodoCount?: number;
    projectsByCompany?: ReadonlyMap<string, ProjectItem[]>;
    projectsCapped?: boolean;
    activeQueue?: QueueLane | null;
    queueCounts?: Record<QueueLane, number>;
    board: Board;
    now: Date;
    /** '' / me / co:<id> / dept:<coId>:<deptId> / agent:<coId>:<deptId>:<agentId> */
    selected: string;
    /** 收起了部门的公司 id */
    folded: ReadonlySet<string>;
    /** 展开了 Agent 的部门 id */
    opened: ReadonlySet<string>;
    partial?: readonly PartialSource[];
  }>(),
  {
    perspective: 'all',
    personalTodoCount: undefined,
    projectsByCompany: undefined,
    activeQueue: null,
    queueCounts: () => ({ waiting: 0, running: 0, stuck: 0, review: 0 }),
    partial: () => [],
  },
);
const emit = defineEmits<{
  select: [id: string];
  projects: [company: string, event: MouseEvent];
  toggleCompany: [id: string];
  toggleDept: [id: string];
  queue: [lane: QueueLane];
  context: [payload: TreeContextEvent];
}>();

const { t } = useI18n();
const PAGE_SIZE = 3;
const start = ref(0);
const lastStart = computed(() => Math.max(0, props.board.companies.length - PAGE_SIZE));
const visibleCompanies = computed(() => props.board.companies.slice(start.value, start.value + PAGE_SIZE));
function pageBy(direction: number) {
  start.value = Math.min(lastStart.value, Math.max(0, start.value + direction * PAGE_SIZE));
}
watch(lastStart, (end) => {
  start.value = Math.min(start.value, end);
});
watch(
  () => [props.selected, props.board.companies] as const,
  ([selected, companies]) => {
    const id = selected.split(':')[1];
    if (!id) return;
    const index = companies.findIndex((co) => co.id === id);
    if (index >= 0 && (index < start.value || index >= start.value + PAGE_SIZE)) {
      start.value = Math.min(index, lastStart.value);
    }
  },
  { immediate: true },
);

function queueValue(lane: QueueLane): string | number {
  const count = props.queueCounts[lane];
  return isIncompleteLane(lane, props.partial) ? (count ? `${count}+` : '—') : count;
}

function lineColor(index: number): string {
  return `var(--nt-line-${LINE_COLORS[index % LINE_COLORS.length]})`;
}

const inFlight = (loop: Loop) => loop.running + loop.stuck + loop.review;

function hasCompanyOpsStrip(co: CompanyNode): boolean {
  const hasProjects = Boolean(props.projectsByCompany && (props.projectsByCompany.get(co.id)?.length || props.projectsCapped));
  const hasUnreadGm = Boolean(co.gm?.lastReport && !co.gm.lastReport.acked);
  return hasProjects || hasUnreadGm;
}

function companyAvgProgress(coId: string): number | null {
  const list = (props.projectsByCompany?.get(coId) ?? []).filter((p) => p.stage !== 'completed');
  if (!list.length) return null;
  return Math.round(list.reduce((sum, p) => sum + p.effective_progress_pct, 0) / list.length);
}

function projectLeadBadge(project: ProjectItem): string {
  if (project.overdue_days > 0) return t('company.command.overdueDays', { n: project.overdue_days });
  if (typeof project.deviation_pct === 'number' && project.deviation_pct <= -15) {
    return t('company.command.deviationLag', { n: Math.abs(project.deviation_pct) });
  }
  if (project.effective_health !== 'on_track') return t(`projects.health.${project.effective_health}`);
  return `${project.effective_progress_pct}%`;
}

function deptMeterWidth(dept: DeptNode): string {
  if (!dept.agentCount) return '0%';
  if (props.perspective === 'manager') {
    const busy = Math.min(dept.agentCount, dept.activeToday + dept.loop.running + dept.loop.stuck);
    return `${Math.min(100, Math.round((100 * busy) / dept.agentCount))}%`;
  }
  return `${Math.min(100, (100 * dept.activeToday) / dept.agentCount)}%`;
}

function deptFigure(dept: DeptNode): string {
  if (!dept.agentCount) return t('company.leaf.empty');
  if (props.perspective === 'ai' && dept.tokens > 0) return compactTokens(dept.tokens);
  return `${dept.activeToday}/${dept.agentCount}`;
}

function unfoldCompany(companyId: string, event: MouseEvent) {
  const column = (event.currentTarget as HTMLElement).closest('.kb-col');
  emit('toggleCompany', companyId);
  void nextTick(() => column?.querySelector<HTMLElement>('.kb-co__body')?.focus());
}

function onClickDept(companyId: string, dept: DeptNode) {
  emit('select', `dept:${companyId}:${dept.id}`);
  if (dept.agents.length > 0) {
    emit('toggleDept', dept.id);
  }
}

function companySeverity(co: CompanyNode): SeverityLamp {
  if (co.loop.stuck > 0 || co.failed > 0) return 'danger';
  if (co.loop.waiting > 0 || co.state === 'attention') return 'warn';
  if (co.loop.running > 0 || co.loop.review > 0) return 'run';
  if (co.state === 'ok') return 'ok';
  return 'idle';
}

function companySeverityLabel(co: CompanyNode): string {
  return t(`company.state.${co.state}`);
}

function badges(dept: DeptNode): { key: string; n: number }[] {
  const list = [
    { key: 'stuck', n: dept.loop.stuck },
    { key: 'failed', n: dept.failed },
    { key: 'waiting', n: dept.loop.waiting },
    { key: 'review', n: dept.loop.review },
    { key: 'running', n: dept.loop.running },
  ];
  return list.filter((b) => b.n > 0 && (!props.activeQueue || b.key === props.activeQueue));
}

function agentValue(agent: BoardAgent): string {
  if (agent.loop.waiting > 0) return t('company.badge.waiting', { n: agent.loop.waiting });
  if (agent.loop.stuck > 0) return t('company.badge.stuck', { n: agent.loop.stuck });
  if (agent.failed) return t('company.agentFailed');
  if (agent.loop.review > 0) return t('company.badge.review', { n: agent.loop.review });
  if (agent.loop.running > 0) return t('company.badge.running', { n: agent.loop.running });
  if ((agent.tokens ?? 0) > 0) return compactTokens(agent.tokens);
  if (agent.calls > 0) return t('company.calls', { n: agent.calls });
  return shortTime(agent.lastRunAt, props.now) || t('company.neverRan');
}

// ——— 指挥台 → 各子公司连线 ———
type Wire = { key: string; d: string; color: string };
const treeEl = ref<HTMLElement | null>(null);
const wires = ref<Wire[]>([]);

function draw() {
  const el = treeEl.value;
  if (!el || !el.offsetParent) return;
  const box = el.getBoundingClientRect();
  const at = (node: Element | null | undefined) => {
    if (!node) return null;
    const r = node.getBoundingClientRect();
    return { cx: (r.left + r.right) / 2 - box.left, t: r.top - box.top, b: r.bottom - box.top };
  };
  const me = at(el.querySelector('.kb-me'));
  if (!me) return;
  const cols = Array.from(el.querySelectorAll<HTMLElement>('.kb-col'));
  const count = cols.length;
  const mid = (count - 1) / 2;
  const levels = Math.ceil(count / 2);
  const gap = Math.min(14, 280 / Math.max(count, 1));
  const out: Wire[] = [];
  cols.forEach((col, i) => {
    const lab = at(col.querySelector('.kb-lab'));
    const card = at(col.querySelector('.kb-co'));
    const co = visibleCompanies.value[i];
    if (!lab || !card || !co) return;
    const color = lineColor(start.value + i);
    const sx = me.cx + (i - mid) * gap;
    const dir = Math.sign(lab.cx - sx) || 1;
    const k = Math.floor(mid - Math.abs(i - mid));
    const span = lab.t - me.b;
    const level = me.b + span * (0.28 + (levels > 1 ? (0.44 * k) / (levels - 1) : 0));
    const r = Math.max(0, Math.min(14, Math.abs(lab.cx - sx) / 2, level - me.b, lab.t - level));
    const d =
      Math.abs(lab.cx - sx) < 1
        ? `M${sx},${me.b} L${lab.cx},${lab.t}`
        : `M${sx},${me.b} L${sx},${level - r} Q${sx},${level} ${sx + dir * r},${level} L${lab.cx - dir * r},${level} Q${lab.cx},${level} ${lab.cx},${level + r} L${lab.cx},${lab.t}`;
    out.push({ key: `co-${co.id}`, d, color });
    out.push({ key: `lab-${co.id}`, d: `M${lab.cx},${lab.b} L${lab.cx},${card.t}`, color });
  });
  wires.value = out;
}

let observer: ResizeObserver | null = null;
onMounted(() => {
  void nextTick(draw);
  if (typeof ResizeObserver !== 'undefined' && treeEl.value) {
    observer = new ResizeObserver(draw);
    observer.observe(treeEl.value);
  }
  void document.fonts?.ready.then(draw);
});
onBeforeUnmount(() => observer?.disconnect());
watch(
  () => [props.board, props.folded, props.opened, start.value],
  () => void nextTick(draw),
);
</script>
