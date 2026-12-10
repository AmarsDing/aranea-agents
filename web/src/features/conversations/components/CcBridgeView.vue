<template>
  <!--
    编码工具桥（ACP / 运行台命令行工具）的执行与对话视图：
    - 用户输入：仅展示用户真实输入，彻底剥离 <coding_memory> 与后台长交接模板；接力背景或交付要求以轻量标签展示；
    - 工具输出：完整 Markdown 渲染（支持多级标题、无序/有序列表、表格、代码块）与一键复制；
    - 过程收敛：启动说明与工具调用合并为紧凑可展开步骤条，不喧宾夺主；
    - 常驻底部输入栏：运行中支持终端交互，结束后可直接回车追问续接（支持原生会话恢复与接力）。
  -->
  <div class="cc-xview" @keydown="onKey">
    <div v-if="backingTerminal" class="cc-bridge-bar">
      <div class="cc-bridge-tabs" role="tablist" aria-label="视图模式">
        <button
          type="button"
          role="tab"
          class="cc-bridge-tab"
          :class="{ 'cc-bridge-tab--on': viewMode === 'chat' }"
          :aria-selected="viewMode === 'chat'"
          @click="viewMode = 'chat'"
        >
          <q-icon name="chat_bubble_outline" size="14px" aria-hidden="true" />
          <span>对话视图</span>
        </button>
        <button
          type="button"
          role="tab"
          class="cc-bridge-tab"
          :class="{ 'cc-bridge-tab--on': viewMode === 'terminal' }"
          :aria-selected="viewMode === 'terminal'"
          @click="viewMode = 'terminal'"
        >
          <q-icon name="terminal" size="14px" aria-hidden="true" />
          <span>交互终端</span>
          <span v-if="terminalInteractive" class="cc-bridge-tab__dot" aria-hidden="true" />
        </button>
      </div>
      <button type="button" class="cc-bridge-jump" @click="openInFleet">
        <q-icon name="open_in_new" size="13px" aria-hidden="true" />
        <span>{{ t('cc.terminal.openInFleet') }}</span>
      </button>
    </div>

    <!-- 交互终端模式 -->
    <template v-if="viewMode === 'terminal' && backingTerminal">
      <FleetTerminalView
        :key="backingTerminal.id"
        class="cc-xview__term"
        :terminal-id="backingTerminal.id"
        :active="true"
        @restart="onRestartTerminal"
        @jump="openInFleet"
      />
    </template>

    <!-- 对话视图模式 -->
    <template v-else>
      <div ref="bodyEl" class="cc-xview__body">
        <div class="cc-xview__in">
          <!-- 用户真实输入卡片：清爽聚焦，零系统注入噪音 -->
          <article class="cc-user-card">
            <div class="cc-user-card__head">
              <span class="cc-glyph cc-glyph--me" aria-hidden="true">{{ t('cc.you')[0] }}</span>
              <b class="cc-user-card__who">{{ t('cc.you') }}</b>
              <span v-if="exec.project" class="cc-user-card__tag">
                <q-icon name="folder_open" size="12px" aria-hidden="true" />
                <span>{{ exec.project }}</span>
              </span>
              <span v-if="parsedPrompt.previousAsk" class="cc-user-card__tag" :title="`延续上一轮：${parsedPrompt.previousAsk}`">
                <q-icon name="subdirectory_arrow_right" size="12px" aria-hidden="true" />
                <span>接续：{{ parsedPrompt.previousAsk }}</span>
              </span>
              <span v-if="parsedPrompt.hasMemoryCue" class="cc-user-card__tag cc-user-card__tag--muted">
                已关联项目经验
              </span>
            </div>
            <div class="cc-user-card__body">{{ parsedPrompt.userText || exec.what }}</div>
            <div v-if="parsedPrompt.deliverable" class="cc-user-card__deliver">
              <q-icon name="assignment_turned_in" size="13px" aria-hidden="true" />
              <span>期望交付：{{ parsedPrompt.deliverable }}</span>
            </div>
          </article>

          <!-- ★ Antigravity / DeepSeek Harness 风格：单一可折叠执行轨迹 + 单一最终交付回复 ★ -->
          <section
            v-if="turnView.trajectory.length > 0"
            class="cc-traj"
            :class="{ 'cc-traj--live': live, 'cc-traj--open': trajOpen }"
          >
            <header class="cc-traj__bar">
              <button
                type="button"
                class="cc-traj__toggle"
                :aria-expanded="trajOpen"
                data-test="cc-traj-toggle"
                @click="trajOpen = !trajOpen"
              >
                <span v-if="live" class="cc-traj__spinner" aria-hidden="true" />
                <q-icon
                  v-else
                  :name="exec.status === 'failed' ? 'error_outline' : 'check_circle_outline'"
                  size="15px"
                  class="cc-traj__status-ico"
                  :class="exec.status === 'failed' ? 'cc-traj__status-ico--err' : 'cc-traj__status-ico--ok'"
                  aria-hidden="true"
                />
                <span class="cc-traj__headline">
                  <template v-if="live">
                    正在思考与执行<template v-if="turnView.latestHeadline"> · {{ turnView.latestHeadline }}</template>
                  </template>
                  <template v-else>已执行思考与工具过程</template>
                </span>
                <span class="cc-traj__badges">
                  <span v-if="turnView.thoughtCount > 0" class="cc-traj__pill">{{ turnView.thoughtCount }} 次进展</span>
                  <span v-if="turnView.toolCallCount > 0" class="cc-traj__pill">{{ turnView.toolCallCount }} 次工具</span>
                  <span v-if="!turnView.thoughtCount && !turnView.toolCallCount" class="cc-traj__pill">
                    {{ turnView.trajectory.length }} 步
                  </span>
                </span>
                <span class="cc-traj__chev">
                  <span>{{ trajOpen ? '收起' : '展开轨迹' }}</span>
                  <q-icon :name="trajOpen ? 'expand_less' : 'expand_more'" size="16px" aria-hidden="true" />
                </span>
              </button>
              <button
                v-if="live"
                type="button"
                class="cc-traj__stop"
                data-test="cc-traj-stop"
                :disabled="busy"
                @click.stop="run(stop)"
              >
                <q-icon name="stop" size="14px" aria-hidden="true" />
                <span>{{ t('cc.action.stop') }}</span>
              </button>
            </header>

            <!-- 运行中折叠态：仅滚动预览最近 2 条动态，既能实时感知进展又绝不撑爆对话框 -->
            <div v-if="live && !trajOpen && livePreviewSteps.length > 0" class="cc-traj__ticker">
              <div v-for="(st, pIdx) in livePreviewSteps" :key="`pv-${pIdx}`" class="cc-traj__tick-row">
                <span class="cc-traj__tag" :class="`cc-traj__tag--${st.kind}`">{{ stepKindLabel(st.kind) }}</span>
                <span class="cc-traj__tick-txt">{{ st.text ? `${st.label !== '思考进展' ? `${st.label} · ` : ''}${st.text}` : st.label }}</span>
                <span v-if="st.repeatCount > 1" class="cc-traj__rep">×{{ st.repeatCount }}</span>
              </div>
            </div>

            <!-- 展开态：定高内部滚动时间线（最高 300px，哪怕 200 步也不会把外层聊天框拉爆） -->
            <ol v-if="trajOpen" class="cc-traj__timeline">
              <li
                v-for="(step, j) in turnView.trajectory"
                :key="j"
                class="cc-traj__step"
                :class="`cc-traj__step--${step.kind}`"
              >
                <span class="cc-traj__rail-dot" aria-hidden="true" />
                <div class="cc-traj__step-body">
                  <div class="cc-traj__step-head">
                    <span class="cc-traj__tag" :class="`cc-traj__tag--${step.kind}`">{{ stepKindLabel(step.kind) }}</span>
                    <strong v-if="step.kind !== 'thought'" class="cc-traj__step-label">{{ step.label }}</strong>
                    <span v-if="step.repeatCount > 1" class="cc-traj__rep">×{{ step.repeatCount }}</span>
                  </div>
                  <p v-if="step.text" class="cc-traj__step-text">{{ step.text }}</p>
                </div>
              </li>
            </ol>
          </section>

          <!-- 唯一主回复卡片（支持完整 Markdown 列表/标题/表格/代码） -->
          <div v-if="finalAnswerHtml" class="cc-ai-card">
            <div class="cc-ai-card__head">
              <CcGlyph :executor="exec.executor" :name="exec.executorName" size="sm" />
              <b class="cc-ai-card__who">{{ exec.executorName }}</b>
              <span v-if="live" class="cc-ai-card__streaming">生成中…</span>
              <button
                type="button"
                class="cc-ai-card__act"
                :class="{ 'cc-ai-card__act--ok': copiedIndex === 0 }"
                @click="copyBlock(0, turnView.finalAnswer)"
              >
                <q-icon :name="copiedIndex === 0 ? 'check' : 'content_copy'" size="13px" aria-hidden="true" />
                <span>{{ copiedIndex === 0 ? '已复制' : '复制内容' }}</span>
              </button>
            </div>
            <!-- eslint-disable-next-line vue/no-v-html -- sanitized via DOMPurify in renderChatMarkdown -->
            <div class="cc-ai-card__md chat-message-prose" v-html="finalAnswerHtml" />
          </div>

          <div v-for="(errItem, eIdx) in turnView.errors" :key="`err-${eIdx}`" class="cc-err" role="alert">
            {{ errItem.title }} {{ errItem.text }}
          </div>

          <!-- 本轮追问或发往终端的即时输入回显 -->
          <article v-for="(sent, idx) in localInputs" :key="`in-${idx}`" class="cc-user-card cc-user-card--follow">
            <div class="cc-user-card__head">
              <span class="cc-glyph cc-glyph--me" aria-hidden="true">{{ t('cc.you')[0] }}</span>
              <b class="cc-user-card__who">{{ t('cc.you') }}</b>
            </div>
            <div class="cc-user-card__body">{{ sent }}</div>
          </article>

          <!-- 等你确认：就在对话里回答 -->
          <section
            v-if="asking"
            ref="askEl"
            class="cc-confirm"
            role="group"
            tabindex="-1"
            :aria-label="t('cc.bridge.askLabel', { who: exec.executorName })"
          >
            <div class="cc-confirm__h">
              <CcGlyph :executor="exec.executor" :name="exec.executorName" size="xs" />
              <b>{{ t('cc.bridge.askLabel', { who: exec.executorName }) }}</b>
            </div>
            <pre class="cc-confirm__what">{{ askBody }}</pre>
            <div class="cc-confirm__opts">
              <button
                v-for="(o, k) in OPTIONS"
                :key="o"
                type="button"
                class="cc-confirm__opt"
                :class="{ 'cc-confirm__opt--deny': o === 'deny' }"
                :disabled="busy || !pendingApprovalId"
                @click="decide(o)"
              >
                <kbd>{{ k + 1 }}</kbd
                >{{ t(`cc.bridge.decide.${o}`) }}
              </button>
            </div>
            <p class="cc-confirm__hint">{{ t('cc.bridge.decideHint') }}</p>
          </section>

          <div v-if="live && !asking" class="cc-live">
            <span class="cc-live__dot" aria-hidden="true" />
            <span class="cc-live__txt">{{ excerpt || t('cc.bridge.running') }}</span>
            <div class="cc-live__acts">
              <template v-if="terminalInteractive && needsYesNoQuickReply">
                <button type="button" class="cc-live__quick" :disabled="sendingInput" @click="sendQuickChoice('y')">
                  输入 Y
                </button>
                <button type="button" class="cc-live__quick" :disabled="sendingInput" @click="sendQuickChoice('n')">
                  输入 N
                </button>
              </template>
              <button
                v-if="backingTerminal"
                type="button"
                class="cc-live__quick"
                @click="viewMode = 'terminal'"
              >
                打开终端
              </button>
              <button type="button" class="cc-live__stop" :disabled="busy" @click="run(stop)">
                {{ t('cc.action.stop') }}
              </button>
            </div>
          </div>
          <p
            v-else-if="loaded && !hasRenderedContent && !live && exec.status !== 'failed'"
            class="cc-xview__empty"
          >
            {{ t('cc.bridge.noEvents') }}
          </p>
          <div v-if="exec.status === 'failed' && exec.detail" class="cc-err" role="alert">
            {{ friendlyFailureDetail }}
          </div>

          <!-- 结束了且需要换工具或从检查点重来 -->
          <details v-if="loaded && ended && agentKey" class="cc-bridge-more">
            <summary class="cc-bridge-more__sum">
              <q-icon name="swap_horiz" size="15px" aria-hidden="true" />
              <span>换其他工具接手 / 从检查点重做</span>
            </summary>
            <CcBridgeNext
              :task-id="exec.refId"
              :agent-key="agentKey"
              @continued="onContinuedTask"
            />
          </details>
        </div>
      </div>

      <!-- 常驻底部对话/终端输入栏：运行中始终在手边提供一键「停止」按钮 -->
      <form class="cc-bridge-composer" @submit.prevent="submitInput">
        <textarea
          ref="inputEl"
          v-model="inputText"
          rows="1"
          class="cc-bridge-composer__input"
          :placeholder="composerPlaceholder"
          :disabled="sendingInput || (live && !terminalInteractive && !canResumeSession)"
          @keydown.enter.exact.prevent="submitInput"
        />
        <button
          v-if="live"
          type="button"
          class="cc-bridge-composer__stop"
          data-test="cc-bridge-stop"
          :disabled="busy"
          :aria-label="t('cc.action.stop')"
          @click="run(stop)"
        >
          <q-icon name="stop" size="16px" aria-hidden="true" />
          <span>{{ t('cc.action.stop') }}</span>
        </button>
        <button
          v-if="!live || terminalInteractive || canResumeSession"
          type="submit"
          class="cc-bridge-composer__send"
          :disabled="!canSubmitInput"
          :aria-label="t('common.send', '发送')"
        >
          <q-icon name="send" size="15px" aria-hidden="true" />
          <span>{{ live && terminalInteractive ? '发往终端' : '发送' }}</span>
        </button>
      </form>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { Notify } from 'quasar';
import CcGlyph from '../../../components/conversations/CcGlyph.vue';
import CcBridgeNext from './CcBridgeNext.vue';
import { renderChatMarkdown } from '../../chat/chatMessageMarkdown';
import FleetTerminalView from '../../fleet/components/FleetTerminalView.vue';
import { errText, restartTerminal, sendInput } from '../../fleet/api';
import { useFleet } from '../../fleet/useFleet';
import {
  cancelCodingTask,
  confirmCodingPermission,
  continueCodingTask,
  getCodingTask,
  listCodingTaskEvents,
  resumeCodingSession,
  type PermissionDecision,
} from '../../coding/api';
import {
  buildBridgeTurnView,
  extractUserPrompt,
  groupBridgeEvents,
  toolKey,
  type Execution,
  type TrajectoryStepKind,
} from '../model';
import type { CodingTaskEvent } from '../../../services/kratos/agentbridge/v1';
import { parseKratosApiError } from '../../../utils/kratosError';
import { randomUUID } from '../../../utils/uuid';

const OPTIONS: PermissionDecision[] = ['approve', 'always', 'deny'];

const props = defineProps<{ exec: Execution }>();
const emit = defineEmits<{
  changed: [];
  continued: [taskId: string];
}>();
const { t } = useI18n();
const router = useRouter();
const fleet = useFleet();

const viewMode = ref<'chat' | 'terminal'>('chat');
const prompt = ref('');
const excerpt = ref('');
const taskStatus = ref('');
const agentKey = ref('');
const canResumeSession = ref(false);
const copiedIndex = ref(-1);
let copyTimer: ReturnType<typeof setTimeout> | null = null;

const ended = computed(
  () => ['done', 'failed', 'cancelled'].includes(taskStatus.value) || ['done', 'failed'].includes(props.exec.status),
);
const pendingApprovalId = ref('');
const events = ref<CodingTaskEvent[]>([]);
const localInputs = ref<string[]>([]);
const inputText = ref('');
const sendingInput = ref(false);
const loaded = ref(false);
const busy = ref(false);
const askEl = ref<HTMLElement | null>(null);
const bodyEl = ref<HTMLElement | null>(null);
const inputEl = ref<HTMLTextAreaElement | null>(null);

const parsedPrompt = computed(() => extractUserPrompt(prompt.value || props.exec.what));
const blocks = computed(() => groupBridgeEvents(events.value));
const live = computed(
  () =>
    !ended.value &&
    (props.exec.status === 'running' ||
      props.exec.status === 'waiting' ||
      taskStatus.value === 'running' ||
      taskStatus.value === 'dispatched'),
);

// 还挂着的确认请求：任务在等批准时，最后一个确认块
const waiting = computed(() => taskStatus.value === 'awaiting_approval' || props.exec.status === 'waiting');
const pendingAsk = computed(() => {
  if (!waiting.value) return -1;
  for (let i = blocks.value.length - 1; i >= 0; i--) if (blocks.value[i]!.kind === 'ask') return i;
  return -1;
});
const asking = computed(() => pendingAsk.value >= 0);
const askBody = computed(() => {
  const b = blocks.value[pendingAsk.value];
  const text = b && b.kind === 'ask' ? b.text : '';
  return text.split('\n').slice(1).join('\n').trim() || text;
});
const trajOpen = ref(false);

const turnView = computed(() =>
  buildBridgeTurnView(blocks.value, {
    live: live.value,
    pendingAskIndex: pendingAsk.value,
  }),
);

const finalAnswerHtml = computed(() =>
  turnView.value.finalAnswer ? renderChatMarkdown(turnView.value.finalAnswer) : '',
);

const livePreviewSteps = computed(() => turnView.value.trajectory.slice(-2));

const hasRenderedContent = computed(
  () =>
    turnView.value.trajectory.length > 0 ||
    Boolean(turnView.value.finalAnswer) ||
    turnView.value.errors.length > 0,
);

function stepKindLabel(kind: TrajectoryStepKind): string {
  switch (kind) {
    case 'thought':
      return '思考';
    case 'tool':
      return '工具';
    case 'plan':
      return '计划';
    case 'perm':
      return '权限';
    default:
      return '环境';
  }
}

const friendlyFailureDetail = computed(() => {
  const raw = props.exec.detail || '';
  if (raw.includes('service_restart: provider session unavailable')) {
    return '后端服务已重启，旧执行连接已断开；可在下方输入框直接发送消息继续执行。';
  }
  return raw;
});

const backingTerminal = computed(() => {
  const exact = fleet.state.terminals.find((term) => term.taskId === props.exec.refId);
  if (exact) return exact;
  const head = (parsedPrompt.value.headline || props.exec.what || '').trim().slice(0, 16);
  return (
    fleet.state.terminals.find(
      (term) =>
        term.role === 'coding' &&
        toolKey(term.agent) === props.exec.executor &&
        term.status !== 'exited' &&
        term.status !== 'failed' &&
        (!head || term.title.includes(head)),
    ) ?? null
  );
});

const terminalInteractive = computed(() => {
  const st = backingTerminal.value?.status;
  return Boolean(st && st !== 'exited' && st !== 'failed');
});

const needsYesNoQuickReply = computed(() => {
  const text = `${excerpt.value}\n${backingTerminal.value?.preview ?? ''}`.toLowerCase();
  return text.includes('[y/n]') || text.includes('(y/n)') || text.includes('请输入 y');
});

const composerPlaceholder = computed(() => {
  if (canResumeSession.value) {
    return `原会话可恢复，输入补充说明后继续让 ${props.exec.executorName} 执行（回车发送）…`;
  }
  if (live.value) {
    if (terminalInteractive.value) {
      return `向正在运行的 ${props.exec.executorName} 终端发送输入或确认字符（回车发送）…`;
    }
    return `${props.exec.executorName} 正在生成回复…`;
  }
  return `继续向 ${props.exec.executorName} 追问或安排下一步（回车发送，Shift+Enter 换行）…`;
});

const canSubmitInput = computed(() => {
  if (sendingInput.value || !inputText.value.trim()) return false;
  if (live.value) return terminalInteractive.value || canResumeSession.value;
  return true;
});

let timer: ReturnType<typeof setInterval> | null = null;
async function loadMore() {
  const after = events.value[events.value.length - 1]?.seq ?? 0;
  const [more, task] = await Promise.all([
    listCodingTaskEvents(props.exec.refId, after),
    getCodingTask(props.exec.refId, { skipErrorNotify: true }),
  ]);
  if (more.length) events.value = [...events.value, ...more];
  pendingApprovalId.value = task.pendingApprovalId ?? '';
  canResumeSession.value = Boolean(task.sessionResumeAvailable);
  excerpt.value = (task.lastExcerpt ?? '').split('\n').filter(Boolean).pop() ?? '';
  if (task.status !== taskStatus.value) {
    taskStatus.value = task.status ?? '';
    emit('changed');
  }
}
async function load(id: string) {
  events.value = [];
  localInputs.value = [];
  agentKey.value = '';
  pendingApprovalId.value = '';
  canResumeSession.value = false;
  viewMode.value = 'chat';
  trajOpen.value = false;
  loaded.value = false;
  try {
    const [task] = await Promise.all([getCodingTask(id), loadMore()]);
    prompt.value = task.prompt ?? '';
    taskStatus.value = task.status ?? '';
    agentKey.value = task.agentKey ?? '';
    canResumeSession.value = Boolean(task.sessionResumeAvailable);
  } catch (err) {
    Notify.create({ type: 'negative', message: parseKratosApiError(err).message });
  } finally {
    loaded.value = true;
  }
}
watch(
  () => props.exec.refId,
  (id) => void load(id),
  { immediate: true },
);
watch(
  live,
  (on) => {
    if (timer) clearInterval(timer);
    timer = on ? setInterval(() => void loadMore().catch(() => undefined), 2000) : null;
  },
  { immediate: true },
);
watch(asking, async (on) => {
  if (!on) return;
  await nextTick();
  askEl.value?.scrollIntoView({ block: 'nearest' });
  askEl.value?.focus({ preventScroll: true });
});
onBeforeUnmount(() => {
  if (timer) clearInterval(timer);
  if (copyTimer) clearTimeout(copyTimer);
});

async function copyBlock(idx: number, rawText: string) {
  try {
    await navigator.clipboard.writeText(rawText);
    copiedIndex.value = idx;
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      copiedIndex.value = -1;
    }, 1800);
  } catch {
    /* clipboard blocked */
  }
}

const stop = () => cancelCodingTask(props.exec.refId);

async function decide(d: PermissionDecision) {
  if (!pendingApprovalId.value) return;
  await run(() => confirmCodingPermission(props.exec.refId, pendingApprovalId.value, d));
}

async function sendQuickChoice(choice: 'y' | 'n') {
  if (!backingTerminal.value || sendingInput.value) return;
  sendingInput.value = true;
  try {
    await sendInput(backingTerminal.value.id, `${choice}\r`, false, true);
    localInputs.value.push(choice.toUpperCase());
    setTimeout(() => void loadMore().catch(() => undefined), 600);
  } catch (err) {
    Notify.create({ type: 'negative', message: errText(err) });
  } finally {
    sendingInput.value = false;
  }
}

async function submitInput() {
  const raw = inputText.value.trim();
  if (!raw || !canSubmitInput.value) return;

  sendingInput.value = true;
  try {
    if (live.value && backingTerminal.value && terminalInteractive.value) {
      const isSingleFlag = /^[yn]$/i.test(raw);
      if (isSingleFlag) {
        await sendInput(backingTerminal.value.id, `${raw}\r`, false, true);
      } else {
        await sendInput(backingTerminal.value.id, raw, true, false);
      }
      localInputs.value.push(raw);
      inputText.value = '';
      await nextTick();
      if (bodyEl.value) bodyEl.value.scrollTop = bodyEl.value.scrollHeight;
      setTimeout(() => void loadMore().catch(() => undefined), 700);
      return;
    }

    // 若任务处于重启后待恢复态（sessionCanResume），走原生 ACP session/load 无缝恢复
    if (canResumeSession.value) {
      const resumed = await resumeCodingSession(props.exec.refId, raw).catch(() => null);
      if (resumed?.id && resumed.status !== 'failed' && resumed.status !== 'cancelled') {
        localInputs.value.push(raw);
        inputText.value = '';
        taskStatus.value = resumed.status ?? 'running';
        canResumeSession.value = Boolean(resumed.sessionResumeAvailable);
        emit('changed');
        await loadMore().catch(() => undefined);
        return;
      }
    }

    const cont = await continueCodingTask({
      id: props.exec.refId,
      prompt: raw,
      agentKey: agentKey.value || props.exec.model || undefined,
      requestId: randomUUID(),
    });
    inputText.value = '';
    emit('changed');
    if (cont.task?.id) {
      emit('continued', cont.task.id);
    }
  } catch (err) {
    Notify.create({ type: 'negative', message: parseKratosApiError(err).message });
  } finally {
    sendingInput.value = false;
    inputEl.value?.focus();
  }
}

function onContinuedTask(newTaskId: string) {
  emit('changed');
  if (newTaskId) emit('continued', newTaskId);
}

function openInFleet() {
  if (!backingTerminal.value) return;
  fleet.focusTerminal(backingTerminal.value.id);
  void router.push('/fleet');
}

async function onRestartTerminal() {
  if (!backingTerminal.value) return;
  try {
    await restartTerminal(backingTerminal.value.id);
  } catch (e) {
    Notify.create({ type: 'negative', message: errText(e) });
  }
}

function onKey(e: KeyboardEvent) {
  const target = e.target as HTMLElement | null;
  if (target && /INPUT|TEXTAREA|SELECT/.test(target.tagName)) return;
  if (!asking.value || !pendingApprovalId.value || busy.value || e.ctrlKey || e.metaKey || e.altKey) return;
  const pick = e.key === 'Escape' ? 'deny' : OPTIONS[Number(e.key) - 1];
  if (!pick) return;
  e.preventDefault();
  void decide(pick);
}

async function run(fn: () => Promise<unknown>) {
  busy.value = true;
  try {
    await fn();
    await loadMore();
    emit('changed');
  } catch (err) {
    Notify.create({ type: 'negative', message: parseKratosApiError(err).message });
    await loadMore().catch(() => undefined);
  } finally {
    busy.value = false;
  }
}
</script>

<style lang="scss" scoped>
.cc-bridge-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 20px;
  border-bottom: 1px solid var(--nt-border-0);
  background: var(--nt-bg-1);
}

.cc-bridge-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px;
  border: 1px solid var(--nt-border-0);
  border-radius: 8px;
  background: var(--nt-data-bg, var(--nt-bg-0));
}

.cc-bridge-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 10px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition:
    background-color 140ms ease,
    color 140ms ease;
}

.cc-bridge-tab__dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: var(--nt-up-alt, var(--nt-success, var(--nt-accent)));
}

.cc-bridge-tab:hover {
  color: var(--nt-text-0);
}

.cc-bridge-tab--on {
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
  font-weight: 600;
}

.cc-bridge-jump {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--nt-border-0);
  border-radius: 6px;
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}

.cc-bridge-jump:hover {
  border-color: var(--nt-border-strong);
  color: var(--nt-text-0);
}

/* 用户真实输入卡片 */
.cc-user-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 14px;
  padding: 12px 16px;
  border: 1px solid var(--nt-border-accent);
  border-radius: 12px;
  background: var(--nt-accent-soft);
}

.cc-user-card--follow {
  margin-top: 12px;
}

.cc-user-card__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.cc-user-card__who {
  color: var(--nt-text-0);
  font-size: 13px;
}

.cc-user-card__tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 280px;
  height: 20px;
  padding: 0 8px;
  overflow: hidden;
  border: 1px solid var(--nt-border-0);
  border-radius: 999px;
  background: var(--nt-data-bg, var(--nt-bg-1));
  color: var(--nt-text-2);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cc-user-card__tag--muted {
  color: var(--nt-text-3);
}

.cc-user-card__body {
  color: var(--nt-text-0);
  font-size: 14px;
  line-height: 1.6;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.cc-user-card__deliver {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding-top: 6px;
  border-top: 1px dashed var(--nt-border-0);
  color: var(--nt-text-2);
  font-size: 12px;
}

/* Antigravity / DeepSeek Harness 风格单一执行轨迹箱 */
.cc-traj {
  margin-bottom: 14px;
  overflow: hidden;
  border: 1px solid var(--nt-border-0);
  border-radius: 12px;
  background: var(--nt-data-bg, var(--nt-bg-1));
}

.cc-traj--live {
  border-color: var(--nt-border-accent);
}

.cc-traj__bar {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 36px;
  padding: 4px 10px 4px 12px;
}

.cc-traj__toggle {
  display: flex;
  flex: 1 1 auto;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 4px 0;
  border: 0;
  background: transparent;
  color: var(--nt-text-1);
  font: inherit;
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
}

.cc-traj__spinner {
  flex: none;
  width: 12px;
  height: 12px;
  border: 2px solid var(--nt-accent-soft);
  border-top-color: var(--nt-accent);
  border-radius: 999px;
  animation: cc-spin 0.85s linear infinite;
}

@keyframes cc-spin {
  to {
    transform: rotate(360deg);
  }
}

.cc-traj__status-ico--ok {
  color: var(--nt-up-alt, var(--nt-success, var(--nt-accent)));
}

.cc-traj__status-ico--err {
  color: var(--nt-down, var(--nt-danger));
}

.cc-traj__headline {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  color: var(--nt-text-1);
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cc-traj__badges {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 5px;
}

.cc-traj__pill {
  height: 20px;
  padding: 0 7px;
  border: 1px solid var(--nt-border-0);
  border-radius: 999px;
  background: var(--nt-bg-1);
  color: var(--nt-text-2);
  font-family: var(--nt-font-mono);
  font-size: 11px;
  line-height: 18px;
}

.cc-traj__chev {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 2px;
  color: var(--nt-text-2);
  font-size: 11.5px;
}

.cc-traj__stop {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--nt-down, var(--nt-border-strong));
  border-radius: 6px;
  background: var(--nt-down-soft, transparent);
  color: var(--nt-down, var(--nt-text-0));
  font: inherit;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

.cc-traj__ticker {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 6px 12px 8px;
  border-top: 1px solid var(--nt-border-0);
  background: var(--nt-bg-1);
}

.cc-traj__tick-row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 12px;
}

.cc-traj__tick-txt {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  color: var(--nt-text-2);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cc-traj__timeline {
  max-height: 300px;
  margin: 0;
  padding: 8px 14px 10px;
  overflow-y: auto;
  list-style: none;
  border-top: 1px solid var(--nt-border-0);
}

.cc-traj__step {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 5px 0 7px;
}

.cc-traj__step + .cc-traj__step {
  border-top: 1px dashed var(--nt-border-0);
}

.cc-traj__rail-dot {
  flex: none;
  width: 7px;
  height: 7px;
  margin-top: 6px;
  border-radius: 999px;
  background: var(--nt-text-3);
}

.cc-traj__step--tool .cc-traj__rail-dot {
  background: var(--nt-accent);
}

.cc-traj__step--plan .cc-traj__rail-dot,
.cc-traj__step--perm .cc-traj__rail-dot {
  background: var(--nt-warn);
}

.cc-traj__step-body {
  flex: 1 1 auto;
  min-width: 0;
}

.cc-traj__step-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.cc-traj__tag {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: 6px;
  background: var(--nt-bg-2);
  color: var(--nt-text-2);
  font-size: 11px;
  font-weight: 600;
}

.cc-traj__tag--tool {
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.cc-traj__step-label {
  color: var(--nt-text-1);
  font-family: var(--nt-font-mono);
  font-size: 12px;
  font-weight: 600;
  overflow-wrap: anywhere;
}

.cc-traj__rep {
  color: var(--nt-text-3);
  font-family: var(--nt-font-mono);
  font-size: 11px;
}

.cc-traj__step-text {
  margin: 3px 0 0;
  color: var(--nt-text-2);
  font-size: 12.5px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.cc-ai-card__streaming {
  padding: 0 7px;
  border-radius: 999px;
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-size: 11px;
}

/* AI 回复卡片与 Markdown 列表增强排版 */
.cc-ai-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-bottom: 16px;
  padding: 14px 18px;
  border: 1px solid var(--nt-border-0);
  border-radius: 12px;
  background: var(--nt-glass-bg, var(--nt-bg-1));
}

.cc-ai-card__head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cc-ai-card__who {
  color: var(--nt-text-0);
  font-size: 13.5px;
}

.cc-ai-card__act {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  margin-left: auto;
  padding: 0 8px;
  border: 1px solid var(--nt-border-0);
  border-radius: 6px;
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
}

.cc-ai-card__act:hover {
  border-color: var(--nt-border-strong);
  color: var(--nt-text-0);
}

.cc-ai-card__act--ok {
  border-color: var(--nt-border-accent);
  color: var(--nt-accent);
}

.cc-ai-card__md {
  color: var(--nt-text-1);
  font-size: 13.5px;
  line-height: 1.68;
  overflow-wrap: anywhere;

  :deep(p) {
    margin: 0 0 10px;
  }

  :deep(p:last-child) {
    margin-bottom: 0;
  }

  :deep(h1),
  :deep(h2),
  :deep(h3),
  :deep(h4) {
    margin: 14px 0 8px;
    color: var(--nt-text-0);
    font-weight: 600;
    line-height: 1.35;
  }

  :deep(h1:first-child),
  :deep(h2:first-child),
  :deep(h3:first-child),
  :deep(h4:first-child) {
    margin-top: 0;
  }

  :deep(ul),
  :deep(ol) {
    margin: 6px 0 12px;
    padding-left: 22px;
  }

  :deep(ul) {
    list-style-type: disc;
  }

  :deep(ol) {
    list-style-type: decimal;
  }

  :deep(li) {
    margin: 4px 0;
    padding-left: 2px;
  }

  :deep(li > ul),
  :deep(li > ol) {
    margin: 4px 0 6px;
  }

  :deep(strong) {
    color: var(--nt-text-0);
    font-weight: 600;
  }

  :deep(code) {
    padding: 1px 5px;
    border-radius: 6px;
    background: var(--nt-data-bg, var(--nt-bg-0));
    color: var(--nt-accent);
    font-family: var(--nt-font-mono);
    font-size: 12.5px;
  }

  :deep(pre) {
    margin: 8px 0 12px;
    padding: 10px 12px;
    overflow-x: auto;
    border: 1px solid var(--nt-border-0);
    border-radius: 8px;
    background: var(--nt-data-bg, var(--nt-bg-0));
  }

  :deep(pre code) {
    padding: 0;
    background: transparent;
    color: var(--nt-text-1);
  }
}

.cc-live {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
  padding: 8px 12px;
  border: 1px solid var(--nt-border-accent);
  border-radius: 8px;
  background: var(--nt-accent-soft);
  color: var(--nt-text-1);
  font-size: 12.5px;
}

.cc-live__stop {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--nt-down, var(--nt-border-strong));
  border-radius: 6px;
  background: var(--nt-down-soft, transparent);
  color: var(--nt-down, var(--nt-text-0));
  font: inherit;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.cc-live__dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 999px;
  background: var(--nt-accent);
}

.cc-live__txt {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cc-live__acts {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}

.cc-live__quick {
  height: 26px;
  padding: 0 10px;
  border: 1px solid var(--nt-border-accent);
  border-radius: 6px;
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
}

.cc-live__quick:hover:not(:disabled) {
  border-color: var(--nt-accent);
}

.cc-bridge-more {
  margin-top: 12px;
  border: 1px solid var(--nt-border-0);
  border-radius: 8px;
  background: var(--nt-bg-1);
}

.cc-bridge-more__sum {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
  color: var(--nt-text-2);
  font-size: 12.5px;
  cursor: pointer;
  user-select: none;
}

.cc-bridge-more__sum:hover {
  color: var(--nt-text-0);
}

.cc-bridge-composer {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  padding: 10px 20px 12px;
  border-top: 1px solid var(--nt-border-0);
  background: var(--nt-glass-bg, var(--nt-bg-1));
}

.cc-bridge-composer__input {
  flex: 1 1 auto;
  min-width: 0;
  min-height: 36px;
  max-height: 112px;
  padding: 7px 12px;
  border: 1px solid var(--nt-border-0);
  border-radius: 8px;
  background: var(--nt-data-bg, var(--nt-bg-0));
  color: var(--nt-text-0);
  font: inherit;
  font-size: 13px;
  line-height: 1.45;
  resize: none;
  outline: none;
}

.cc-bridge-composer__input::placeholder {
  color: var(--nt-text-3);
}

.cc-bridge-composer__input:focus {
  border-color: var(--nt-border-accent);
}

.cc-bridge-composer__input:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.cc-bridge-composer__stop {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  height: 36px;
  padding: 0 14px;
  border: 1px solid var(--nt-down, var(--nt-border-strong));
  border-radius: 8px;
  background: var(--nt-down-soft, var(--nt-bg-2));
  color: var(--nt-down, var(--nt-text-0));
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.cc-bridge-composer__stop:hover:not(:disabled) {
  border-color: var(--nt-down, var(--nt-accent));
}

.cc-bridge-composer__stop:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.cc-bridge-composer__send {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 5px;
  height: 36px;
  padding: 0 14px;
  border: 1px solid var(--nt-border-accent);
  border-radius: 8px;
  background: var(--nt-accent);
  color: var(--nt-bg-0);
  font: inherit;
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.cc-bridge-composer__send:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.cc-bridge-tab:focus-visible,
.cc-bridge-jump:focus-visible,
.cc-ai-card__act:focus-visible,
.cc-live__quick:focus-visible,
.cc-bridge-composer__send:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}
</style>
