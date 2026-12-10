<template>
  <!--
    看板总览：一张图管全部公司。
      顶栏：左侧科技感动态核心图标，正中闭环四格卡片居中，右侧总花费
      公司卡：点击展开/收起下属部门并检视；右上角展示 Token 计数 + 花费 + 最严重状态指示灯
      下属层级：宽度收窄为公司卡一半并居中悬挂；全层级采用半透明毛玻璃与边缘流光
  -->
  <section ref="treeEl" class="kb-tree" :aria-label="t('company.treeLabel')">
    <svg class="kb-wires" aria-hidden="true">
      <template v-for="wire in wires" :key="wire.key">
        <path :d="wire.d" :style="{ stroke: wire.color }" />
        <circle v-for="dot in wire.dots" :key="dot.key" r="2.6" :style="{ fill: dot.color }">
          <animateMotion
            :dur="`${dot.dur}s`"
            :begin="`-${dot.delay}s`"
            repeatCount="indefinite"
            :keyPoints="dot.up ? '1;0' : '0;1'"
            keyTimes="0;1"
            calcMode="linear"
            :path="wire.d"
          />
        </circle>
      </template>
    </svg>

    <div class="kb-node kb-me kb-preview-root kb-glass-flow">
      <button
        type="button"
        class="kb-preview-identity"
        :aria-label="t('company.me.title')"
        :title="t('company.me.title')"
        :aria-pressed="selected === 'me'"
        @click="emit('select', 'me')"
      >
        <span class="kb-cyber-core" aria-hidden="true">
          <img src="/assets/board-command-core.png" alt="" class="kb-cyber-core__img" decoding="async" />
        </span>
      </button>

      <div class="kb-loop kb-preview-root-loop" role="group" :aria-label="t('company.attention.queueFilters')">
        <button
          v-for="entry in queueModes"
          :key="entry"
          type="button"
          class="kb-loop__cell kb-preview-cell"
          :class="`kb-loop__cell--${entry}`"
          :aria-label="t(`company.loop.${entry}`) + ' ' + queueCounts[entry]"
          :aria-pressed="activeQueue === entry"
          @click="emit('queue', entry)"
        >
          <span class="kb-preview-cell-label">{{ t(`company.loop.${entry}`) }}</span>
          <b class="kb-mono">{{ queueCounts[entry] }}</b>
        </button>
      </div>

      <span class="kb-me__cost kb-mono" :title="t('company.costToday')">
        <b>{{ money(board.me.costMicro) }}</b>
      </span>
    </div>

    <p v-if="board.companies.length === 0" class="kb-note">
      {{ t('company.noCompany') }}
      <router-link class="kb-link" to="/settings/organization">{{ t('company.goOrg') }}</router-link>
    </p>

    <div v-else class="kb-cols" :style="{ '--kb-cols': board.companies.length }">
      <div
        v-for="(co, ci) in board.companies"
        :key="co.id"
        class="kb-col"
        :style="{ '--kb-c': lineColor(ci) }"
        :data-company="co.id"
      >
        <div class="kb-lab kb-mono">
          <span>↓ {{ t('company.edge.work', { n: inFlight(co.loop) }) }}</span>
          <span :class="{ 'kb-lab__hot': co.loop.waiting > 0 }">
            ↑
            {{ co.loop.waiting > 0 ? t('company.edge.waiting', { n: co.loop.waiting }) : t('company.edge.noWaiting') }}
          </span>
        </div>

        <article class="kb-co" :class="[`kb-co--${co.state}`, { 'kb-co--folded': folded.has(co.id) }]">
          <button
            type="button"
            class="kb-node kb-co__body kb-glass-flow"
            :aria-pressed="selected === `co:${co.id}`"
            :aria-expanded="!folded.has(co.id)"
            @click="onClickCompany(co.id)"
          >
            <span class="kb-row kb-co__head">
              <span class="kb-co__mark" aria-hidden="true" />
              <span class="kb-node__name" :title="co.name">{{ co.name }}</span>
              <span class="kb-co__top-stats kb-mono">
                <span class="kb-co__top-tokens">{{ compactTokens(co.tokens) }}</span>
                <span class="kb-co__top-sep" aria-hidden="true">·</span>
                <span class="kb-co__top-spend" :title="t('company.costToday')">{{ money(co.costMicro) }}</span>
              </span>
              <span
                class="kb-status-lamp"
                :class="`kb-status-lamp--${companySeverity(co)}`"
                role="img"
                :title="companySeverityLabel(co)"
                :aria-label="companySeverityLabel(co)"
              />
            </span>
            <BoardLoop :loop="co.loop" small />
          </button>
        </article>

        <button
          v-if="folded.has(co.id)"
          type="button"
          class="kb-folded kb-glass-flow"
          :aria-label="t('company.unfoldCompany', { name: co.name })"
          @click="emit('toggleCompany', co.id)"
        >
          {{
            t('company.foldedNote', { n: co.depts.length, hot: co.depts.filter((d) => d.state === 'attention').length })
          }}
        </button>
        <ul v-else class="kb-spine">
          <li v-if="co.depts.length === 0" class="kb-branch kb-empty">{{ t('company.noDepts') }}</li>
          <li v-for="dept in co.depts" :key="dept.id" class="kb-branch">
            <div
              class="kb-dept kb-glass-flow"
              :class="[`kb-dept--${dept.state}`, { 'kb-dept--opened': opened.has(dept.id) }]"
            >
              <button
                type="button"
                class="kb-dept__body"
                :aria-pressed="selected === `dept:${co.id}:${dept.id}`"
                :aria-expanded="dept.agents.length ? opened.has(dept.id) : undefined"
                @click="onClickDept(co.id, dept)"
              >
                <span class="kb-dot" :class="`kb-dot--${dept.state}`" aria-hidden="true" />
                <span class="kb-dept__name" :title="dept.name">{{ dept.name }}</span>
                <span class="kb-sr">{{ t(`company.state.${dept.state}`) }}</span>
                <span class="kb-dept__badges"
                  ><span
                    v-for="badge in badges(dept)"
                    :key="badge.key"
                    class="kb-badge"
                    :class="`kb-badge--${badge.key}`"
                  >
                    {{ t(`company.badge.${badge.key}`, { n: badge.n }) }}
                  </span></span
                >
                <span class="kb-dept__fig kb-mono" :title="t('company.activeLabel')">
                  {{ dept.agentCount ? `${dept.activeToday}/${dept.agentCount}` : t('company.leaf.empty') }}
                </span>
              </button>
            </div>
            <ul v-if="opened.has(dept.id)" class="kb-spine kb-spine--agents">
              <li v-for="agent in dept.agents" :key="agent.id" class="kb-branch">
                <button
                  type="button"
                  class="kb-agent kb-glass-flow"
                  :class="`kb-agent--${agent.state}`"
                  :aria-pressed="selected === `agent:${co.id}:${dept.id}:${agent.id}`"
                  @click="emit('select', `agent:${co.id}:${dept.id}:${agent.id}`)"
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
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import BoardLoop from './BoardLoop.vue';
import {
  compactTokens,
  money,
  shortTime,
  type Board,
  type BoardAgent,
  type CompanyNode,
  type DeptNode,
  type Loop,
} from '../../features/company/tree';

const LINE_COLORS = 6;

type QueueLane = 'waiting' | 'running' | 'stuck' | 'review';
type SeverityLamp = 'danger' | 'warn' | 'run' | 'ok' | 'idle';
const queueModes: QueueLane[] = ['waiting', 'running', 'stuck', 'review'];

const props = withDefaults(
  defineProps<{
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
  }>(),
  { activeQueue: null, queueCounts: () => ({ waiting: 0, running: 0, stuck: 0, review: 0 }) },
);
const emit = defineEmits<{
  select: [id: string];
  toggleCompany: [id: string];
  toggleDept: [id: string];
  queue: [lane: QueueLane];
}>();

const { t } = useI18n();

function lineColor(index: number): string {
  return `var(--nt-line-${(index % LINE_COLORS) + 1})`;
}

const inFlight = (loop: Loop) => loop.running + loop.stuck + loop.review;

/** 点击公司卡：单击切换展开/折叠并同步在右侧检视 */
function onClickCompany(companyId: string) {
  emit('select', `co:${companyId}`);
  emit('toggleCompany', companyId);
}

/** 点击部门卡：单击切换下属 Agent 展开/折叠并同步在右侧检视 */
function onClickDept(companyId: string, dept: DeptNode) {
  emit('select', `dept:${companyId}:${dept.id}`);
  if (dept.agents.length > 0) {
    emit('toggleDept', dept.id);
  }
}

/** 按严重程度取最重的一种作为右上角状态指示灯：卡住/失败 > 待拍板/需关注 > 运行/待验收 > 正常 > 空闲 */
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
    { key: 'waiting', n: dept.loop.waiting },
    { key: 'review', n: dept.loop.review },
    { key: 'stuck', n: dept.loop.stuck },
    { key: 'failed', n: dept.failed },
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

// ——— 我 → 各公司的连线 ———
type Dot = { key: string; color: string; up: boolean; dur: number; delay: number };
type Wire = { key: string; d: string; color: string; dots: Dot[] };
const treeEl = ref<HTMLElement | null>(null);
const wires = ref<Wire[]>([]);
const calm = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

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
    const co = props.board.companies[i];
    if (!lab || !card || !co) return;
    const color = lineColor(i);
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
    const dots: Dot[] = [];
    if (!calm && inFlight(co.loop) > 0) dots.push({ key: 'down', color, up: false, dur: 3.4, delay: i * 0.7 });
    if (!calm && co.loop.waiting > 0)
      dots.push({ key: 'up', color: 'var(--nt-warn)', up: true, dur: 3.8, delay: i * 0.9 });
    out.push({ key: `co-${co.id}`, d, color, dots });
    out.push({ key: `lab-${co.id}`, d: `M${lab.cx},${lab.b} L${lab.cx},${card.t}`, color, dots: [] });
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
  () => [props.board, props.folded, props.opened],
  () => void nextTick(draw),
);
</script>
