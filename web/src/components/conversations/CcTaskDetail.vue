<template>
  <!--
    任务详情：标题栏（任务名、工作目录、开始时间、轮次、进展、状态灯、继续）
    → 执行卡（谁做的、按什么顺序；并行的一组装在虚线框里）
    → 选中那次执行的栏（产品头像、名字、轮数 / Token / 花费 / 时长、对话 / 资料）→ 对话。
  -->
  <section class="cc-detail" :aria-label="task.title">
    <header class="cc-th">
      <div class="cc-th__row">
        <h2 class="cc-th__title" :title="task.title">{{ task.title }}</h2>
        <div class="cc-th__facts">
          <span v-if="task.project" :title="t('cc.meta.project')"
            ><q-icon name="folder_open" size="14px" aria-hidden="true" /><b>{{ task.project }}</b></span
          >
          <span v-if="start" :title="t('cc.meta.start')"
            ><q-icon name="schedule" size="14px" aria-hidden="true" /><b class="cc-num">{{ when(start) }}</b></span
          >
          <span v-if="turns" :title="t('cc.info.turns')">{{ t('cc.meta.turns', { n: turns }) }}</span>
          <span v-if="progress" class="cc-th__prog" :title="progress">{{ progress }}</span>
        </div>
        <!-- 五色状态灯：仅任务/编排显示；单纯对话已有列表运行转圈，不重复挂状态灯 -->
        <template v-if="!pureChat">
          <button
            v-if="light === 'done' && bucket === 'active'"
            type="button"
            class="cc-light-btn"
            :aria-label="t('cc.light.done')"
            :disabled="busy"
            @click="emit('approve')"
          >
            <span class="cc-light cc-light--done" aria-hidden="true" />
            <q-tooltip>{{ t('cc.light.done') }}</q-tooltip>
          </button>
          <span v-else class="cc-light" :class="`cc-light--${light}`" role="img" :aria-label="t(`cc.light.${light}`)">
            <q-tooltip>{{ t(`cc.light.${light}`) }}</q-tooltip>
          </span>
        </template>
        <div class="cc-th__acts">
          <q-btn-dropdown
            v-if="bucket === 'active'"
            flat
            dense
            no-caps
            icon="play_arrow"
            :label="t('cc.action.next')"
            class="cc-btn"
          >
            <q-list dense>
              <q-item v-close-popup clickable @click="emit('handover', 'spirit')">
                <q-item-section>{{ t('cc.handover.spirit') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="emit('handover', 'agent')">
                <q-item-section>{{ t('cc.handover.agent') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="emit('handover', 'tool')">
                <q-item-section>{{ t('cc.handover.tool') }}</q-item-section>
              </q-item>
            </q-list>
          </q-btn-dropdown>
          <q-btn
            v-if="hasSession && bucket !== 'deleted'"
            flat
            dense
            round
            :icon="pinned ? 'star' : 'star_border'"
            :aria-label="t(pinned ? 'cc.action.unpin' : 'cc.action.pin')"
            :disable="busy"
            @click="emit('pin')"
          >
            <q-tooltip>{{ t(pinned ? 'cc.action.unpin' : 'cc.action.pin') }}</q-tooltip>
          </q-btn>
          <q-btn
            v-if="bucket === 'active'"
            flat
            dense
            round
            icon="archive"
            :aria-label="t('cc.action.archive')"
            :disable="busy"
            @click="emit('archive')"
          >
            <q-tooltip>{{ t('cc.action.archiveKey') }}</q-tooltip>
          </q-btn>
          <q-btn
            v-else
            flat
            dense
            no-caps
            :icon="bucket === 'deleted' ? 'restore_from_trash' : 'unarchive'"
            :label="t(bucket === 'deleted' ? 'cc.action.restore' : 'cc.action.unarchive')"
            :disable="busy"
            @click="emit('restore')"
          />
        </div>
      </div>
    </header>

    <section class="cc-chain" :aria-label="t('cc.chain.title')">
      <div class="cc-track">
        <template v-for="(step, i) in task.chain" :key="i">
          <span v-if="i > 0 && !handOf(step)" class="cc-link" aria-hidden="true"
            ><q-icon name="east" size="16px"
          /></span>
          <!-- 两次执行之间：有交接单就挂一枚小标签，点开看当时发过去的原文 -->
          <span v-else-if="i > 0" class="cc-link cc-link--hand">
            <q-icon name="east" size="16px" aria-hidden="true" />
            <button
              type="button"
              class="cc-hand"
              :title="t('cc.chain.handTitle', { who: handOf(step)!.executorName })"
              @click="handExec = handOf(step)"
            >
              {{ t('cc.chain.hand', { n: matCount(handOf(step)!.hand) }) }}
            </button>
          </span>
          <div v-if="Array.isArray(step)" class="cc-par">
            <span class="cc-par__label">{{ t('cc.chain.parallel', { n: step.length }) }}</span>
            <button
              v-for="e in step"
              :key="e.id"
              type="button"
              class="cc-node cc-node--mini"
              :class="{ 'cc-node--on': e.id === execId }"
              :aria-pressed="e.id === execId"
              @click="emit('select-exec', e.id)"
              @contextmenu.prevent.stop="emit('exec-contextmenu', $event, e)"
            >
              <CcGlyph :executor="e.executor" :name="e.executorName" size="xs" />
              <span class="cc-node__who">{{ e.executorName }}</span>
              <span class="cc-light" :class="`cc-light--${execLight(e)}`" :title="t(`cc.light.${execLight(e)}`)" />
            </button>
          </div>
          <!-- 执行卡：头像 + 名字 + 状态灯（不写字）/ 做的事 / 开始时间 · 用时 -->
          <button
            v-else
            type="button"
            class="cc-node"
            :class="{ 'cc-node--on': step.id === execId }"
            :aria-pressed="step.id === execId"
            :aria-label="`${step.executorName} · ${t(`cc.light.${execLight(step)}`)}`"
            @click="emit('select-exec', step.id)"
            @contextmenu.prevent.stop="emit('exec-contextmenu', $event, step)"
          >
            <CcGlyph :executor="step.executor" :name="step.executorName" />
            <span class="cc-node__who"
              ><span>{{ step.executorName }}</span
              ><span
                v-if="!pureChat"
                class="cc-light"
                :class="`cc-light--${execLight(step)}`"
                :title="t(`cc.light.${execLight(step)}`)"
            /></span>
            <span class="cc-node__what" :title="step.what">{{ short(step.what) }}</span>
            <span class="cc-node__meta cc-num"
              >{{ when(step.last || step.start)
              }}<template v-if="step.turns"> · {{ t('cc.meta.turns', { n: step.turns }) }}</template></span
            >
          </button>
        </template>
      </div>
    </section>

    <div v-if="exec" class="cc-xbar">
      <div class="cc-xbar__who">
        <CcGlyph :executor="exec.executor" :name="exec.executorName" size="sm" />
        <b>{{ exec.executorName }}</b>
        <span v-if="exec.model && exec.model !== exec.executorName" class="cc-xbar__model cc-num">{{
          exec.model
        }}</span>
        <!-- 工作空间 / 工作目录选择器（与「工作台 › 资料」同源） -->
        <button
          v-if="libraries && libraries.length"
          type="button"
          class="cc-ws-pill"
          :class="{
            'cc-ws-pill--bound': Boolean(activeWorkspaceLabel) && !activeUnavailable,
            'cc-ws-pill--warn': activeUnavailable,
          }"
          :aria-label="t('cc.workspace.pick')"
        >
          <q-icon :name="activeUnavailable ? 'error_outline' : 'folder_open'" size="14px" aria-hidden="true" />
          <span class="ellipsis">{{ activeWorkspaceLabel || t('cc.workspace.choose') }}</span>
          <q-icon name="expand_more" size="14px" aria-hidden="true" />
          <q-tooltip>{{ activeWorkspaceTip }}</q-tooltip>
          <q-menu anchor="bottom left" self="top left" :offset="[0, 6]" class="cc-ws-menu">
            <div class="cc-ws-menu__head">
              <span>{{ t('cc.workspace.title') }}</span>
              <button type="button" class="cc-ws-menu__open" @click="emit('tab', 'files')">
                {{ t('cc.workspace.browseFiles') }}
              </button>
            </div>
            <q-list dense class="cc-ws-menu__list">
              <template v-if="mineLibraries.length">
                <q-item-label header class="cc-ws-menu__grp">{{ t('library.space.mine') }}</q-item-label>
                <q-item
                  v-for="lib in mineLibraries"
                  :key="lib.id"
                  v-close-popup
                  clickable
                  :disable="lib.root_path_unavailable && lib.id !== workspaceLibId"
                  :active="lib.id === workspaceLibId"
                  @click="emit('select-workspace', { libId: lib.id, dir: '', name: lib.name })"
                >
                  <q-item-section avatar><q-icon name="inventory_2" size="16px" /></q-item-section>
                  <q-item-section>
                    <q-item-label>{{ lib.name }}</q-item-label>
                    <q-item-label v-if="lib.root_path_unavailable" caption class="cc-ws-menu__warn">{{
                      t('cc.workspace.unavailable')
                    }}</q-item-label>
                    <q-item-label v-else-if="lib.root_path" caption class="cc-num ellipsis">{{
                      lib.root_path
                    }}</q-item-label>
                  </q-item-section>
                  <q-item-section v-if="lib.id === workspaceLibId" side>
                    <q-icon name="check" size="15px" color="accent" />
                  </q-item-section>
                </q-item>
              </template>
              <template v-if="companyLibraries.length">
                <q-item-label header class="cc-ws-menu__grp">{{ t('library.space.company') }}</q-item-label>
                <q-item
                  v-for="lib in companyLibraries"
                  :key="lib.id"
                  v-close-popup
                  clickable
                  :disable="lib.root_path_unavailable && lib.id !== workspaceLibId"
                  :active="lib.id === workspaceLibId"
                  @click="emit('select-workspace', { libId: lib.id, dir: '', name: lib.name })"
                >
                  <q-item-section avatar><q-icon name="groups" size="16px" /></q-item-section>
                  <q-item-section>
                    <q-item-label>{{ lib.name }}</q-item-label>
                    <q-item-label v-if="lib.root_path_unavailable" caption class="cc-ws-menu__warn">{{
                      t('cc.workspace.unavailable')
                    }}</q-item-label>
                    <q-item-label v-else-if="lib.root_path" caption class="cc-num ellipsis">{{
                      lib.root_path
                    }}</q-item-label>
                  </q-item-section>
                  <q-item-section v-if="lib.id === workspaceLibId" side>
                    <q-icon name="check" size="15px" color="accent" />
                  </q-item-section>
                </q-item>
              </template>
              <q-separator v-if="workspaceLibId" />
              <q-item
                v-if="workspaceLibId"
                v-close-popup
                clickable
                @click="emit('select-workspace', { libId: '', dir: '', name: '' })"
              >
                <q-item-section avatar><q-icon name="link_off" size="16px" /></q-item-section>
                <q-item-section>{{ t('cc.workspace.unbind') }}</q-item-section>
              </q-item>
            </q-list>
          </q-menu>
        </button>
      </div>
      <!-- 这次执行的丰富概览：轮数 · Token（悬停看输入/输出） · 上下文/工具 · 花费 · 资料数 · 最近活跃 -->
      <dl class="cc-xbar__kpis">
        <div>
          <dt>{{ t('cc.info.turns') }}</dt>
          <dd class="cc-num">{{ exec.turns || '—' }}</dd>
        </div>
        <div :title="tokenBreakdownTip || undefined">
          <dt>{{ t('cc.info.tokens') }}</dt>
          <dd class="cc-num">{{ exec.tokens ? fmtTok(exec.tokens) : '—' }}</dd>
          <q-tooltip v-if="tokenBreakdownTip">{{ tokenBreakdownTip }}</q-tooltip>
        </div>
        <div v-if="contextPctLabel">
          <dt>{{ t('cc.info.context') }}</dt>
          <dd class="cc-num">{{ contextPctLabel }}</dd>
        </div>
        <div v-if="exec.toolCalls">
          <dt>{{ t('cc.info.tools') }}</dt>
          <dd class="cc-num">{{ exec.toolCalls }}</dd>
        </div>
        <div>
          <dt>{{ t('cc.info.cost') }}</dt>
          <dd class="cc-num">{{ exec.costUsd ? `$${exec.costUsd.toFixed(2)}` : '—' }}</dd>
        </div>
        <div v-if="filesCount != null" class="cc-xbar__kpi-click" @click="emit('tab', 'files')">
          <dt>{{ t('cc.tab.files') }}</dt>
          <dd class="cc-num">{{ filesCount }}</dd>
          <q-tooltip>{{ t('cc.info.filesTip') }}</q-tooltip>
        </div>
        <div>
          <dt>{{ t('cc.info.lastActive') }}</dt>
          <dd class="cc-num">{{ recentActiveLabel }}</dd>
          <q-tooltip v-if="activityRangeTip">{{ activityRangeTip }}</q-tooltip>
        </div>
      </dl>
      <nav class="cc-dtabs" role="tablist">
        <button
          v-for="k in TABS"
          :key="k"
          type="button"
          role="tab"
          :aria-selected="tab === k"
          :class="{ 'cc-dtabs--on': tab === k }"
          @click="emit('tab', k)"
        >
          {{ t(`cc.tab.${k}`) }}
        </button>
      </nav>
    </div>

    <div v-show="tab === 'talk'" class="cc-detail__talk"><slot /></div>
    <slot v-if="tab === 'files'" name="files" />

    <q-dialog :model-value="Boolean(handExec)" @update:model-value="(v: boolean) => !v && (handExec = undefined)">
      <q-card v-if="handExec" class="cc-hand-dlg">
        <q-card-section>
          <h3>{{ t('cc.chain.handTitle', { who: handExec.executorName }) }}</h3>
          <p>{{ t('cc.chain.handSent', { at: when(handExec.start) }) }}</p>
          <pre>{{ handExec.hand }}</pre>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn v-close-popup flat no-caps :label="t('cc.compose.close')" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import CcGlyph from './CcGlyph.vue';
import {
  execLight,
  flat,
  isPureChat,
  sumOf,
  taskBucket,
  taskLight,
  taskPinned,
  taskStart,
  type ConvTask,
  type Execution,
} from '../../features/conversations/model';
import type { KnowledgeCollection } from '../../features/knowledge/types';
import { spaceOf } from '../../features/library/model';
import { dayOrClock } from '../../features/today/logic';

export type DetailTab = 'talk' | 'files';
const TABS: DetailTab[] = ['talk', 'files'];

const props = defineProps<{
  task: ConvTask;
  execId: string;
  tab: DetailTab;
  busy?: boolean;
  libraries?: KnowledgeCollection[];
  workspaceLibId?: string;
  workspaceDir?: string;
  workspaceName?: string;
  filesCount?: number;
}>();
const emit = defineEmits<{
  'select-exec': [id: string];
  tab: [tab: DetailTab];
  handover: [to: 'spirit' | 'agent' | 'tool'];
  approve: [];
  pin: [];
  archive: [];
  restore: [];
  delete: [];
  'select-workspace': [payload: { libId: string; dir: string; name: string }];
  'exec-contextmenu': [event: MouseEvent, exec: Execution];
}>();
const { t } = useI18n();
const pureChat = computed(() => isPureChat(props.task));

// 交接单只挂在单个执行前面（并行的一组由编排拆出来，不是交接）
const handOf = (step: Execution | Execution[]) => (!Array.isArray(step) && step.hand ? step : undefined);
const matCount = (hand: string) => (hand.match(/^\d+\. /gm) ?? []).length;
const handExec = ref<Execution>();

const execs = computed(() => flat(props.task));
const exec = computed(() => execs.value.find((e) => e.id === props.execId));
const light = computed(() => taskLight(props.task));
const bucket = computed(() => taskBucket(props.task));
const pinned = computed(() => taskPinned(props.task));
const hasSession = computed(() => execs.value.some((e) => e.kind === 'session'));
const start = computed(() => taskStart(props.task));
const turns = computed(() => sumOf(props.task, 'turns'));
// 进展：最近一次执行的那句话（失败原因 / 最近一句 / 摘要），没有就写它在做什么
const progress = computed(() => {
  const latest = [...execs.value].sort((a, b) => a.last.localeCompare(b.last)).pop();
  const text = (latest ? latest.detail || latest.what : '').split('\n')[0]?.trim() ?? '';
  return text === props.task.title ? '' : text;
});

const when = (iso: string) => (iso ? dayOrClock(iso, new Date()) : '—');
// 执行卡上的任务名：去掉交接单的「【任务】」前缀，只留一行
const short = (what: string) => what.replace(/^【[^】]*】\s*/, '').split('\n')[0] ?? '';
const fmtTok = (n: number) =>
  n >= 1e6 ? `${(n / 1e6).toFixed(1)}M` : n >= 1e3 ? `${Math.round(n / 1e3)}k` : String(n);

const mineLibraries = computed(() => (props.libraries ?? []).filter((c) => spaceOf(c) === 'mine'));
const companyLibraries = computed(() => (props.libraries ?? []).filter((c) => spaceOf(c) === 'company'));
const activeLibrary = computed(() => (props.libraries ?? []).find((c) => c.id === props.workspaceLibId));
/** B4：绑定的资料库目录后端访问不到时，不再显示「已同步」，而是告诉用户智能体实际在哪里。 */
const activeUnavailable = computed(() => Boolean(activeLibrary.value?.root_path_unavailable));
const activeWorkspaceLabel = computed(() => {
  const base = activeLibrary.value?.name || props.workspaceName || '';
  if (!base) return '';
  return props.workspaceDir ? `${base}/${props.workspaceDir}` : base;
});
const activeWorkspaceTip = computed(() => {
  if (!activeWorkspaceLabel.value) {
    return t('cc.workspace.chooseTipSync');
  }
  const root = activeLibrary.value?.root_path?.replace(/[\\/]+$/, '') ?? '';
  const fullPath = root && props.workspaceDir ? `${root}/${props.workspaceDir}` : root;
  const target = fullPath ? `${activeWorkspaceLabel.value} (${fullPath})` : activeWorkspaceLabel.value;
  if (activeUnavailable.value) return t('cc.workspace.unavailableTip', { path: fullPath || target });
  return t('cc.workspace.syncedTip', { path: target });
});

const tokenBreakdownTip = computed(() => {
  const e = exec.value;
  if (!e || (!e.inputTokens && !e.outputTokens)) return '';
  return `${t('chat.tokenInLabel')} ${fmtTok(e.inputTokens ?? 0)} · ${t('chat.tokenOutLabel')} ${fmtTok(e.outputTokens ?? 0)}`;
});

const contextPctLabel = computed(() => {
  const ratio = exec.value?.contextRatio ?? 0;
  if (!Number.isFinite(ratio) || ratio <= 0) return '';
  const pct = Math.min(100, ratio * 100);
  return `${pct < 1 ? pct.toFixed(1) : Math.round(pct)}%`;
});

function formatExactClock(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (v: number) => String(v).padStart(2, '0');
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

const recentActiveLabel = computed(() => {
  const iso = exec.value?.last || exec.value?.start || '';
  if (!iso) return '—';
  const ts = Date.parse(iso);
  if (!Number.isFinite(ts)) return '—';
  const diffMin = Math.floor((Date.now() - ts) / 60_000);
  if (diffMin >= 0 && diffMin < 1) return t('cc.info.justNow');
  if (diffMin >= 1 && diffMin < 60) return t('cc.info.minsAgo', { n: diffMin });
  return when(iso);
});

const activityRangeTip = computed(() => {
  const e = exec.value;
  if (!e) return '';
  const parts: string[] = [];
  if (e.start) parts.push(`${t('cc.meta.start')}: ${formatExactClock(e.start)}`);
  if (e.last) parts.push(`${t('cc.info.lastActive')}: ${formatExactClock(e.last)}`);
  return parts.join(' · ');
});
</script>
