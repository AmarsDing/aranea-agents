<!-- web/src/components/chat/v2/ClarifyBlock.vue
  设计：docs/development/1-chat.design.md §B.10.18.4
  澄清门卡片：标题「提问」带图标，标题栏按状态配色（等待=accent 淡底+呼吸 / 完成=成功绿淡底）。
  等待态可人工折叠；分页问答（上一页/下一页/完成），提交后自动折叠为只读摘要，展开可核对已记录的作答。
  留空 = 按 LLM 推荐执行；推荐项带「推荐」chip 高亮。
-->
<template>
  <div v-if="envelope && questions.length > 0" :data-step-id="step.ID" tabindex="-1">
    <!-- 交互态：等待用户作答（默认收起，点击标题栏展开填写，草稿自动持久化，提交后默认收起） -->
    <div v-if="step.Status === 'awaiting_input' && !expired" class="clarify-block clarify-block--awaiting">
      <button type="button" class="clarify-block__header" :aria-expanded="!collapsed" @click="collapsed = !collapsed">
        <span class="clarify-block__icon">
          <q-icon name="help_outline" size="13px" />
        </span>
        <span class="clarify-block__label">{{ t('chat.clarify.title') }}</span>
        <span v-if="collapsed && firstQuestionPreview" class="clarify-block__preview ellipsis">
          {{ firstQuestionPreview }}
        </span>
        <span v-if="collapsed && totalSuggestionCount > 0" class="clarify-block__opt-count">
          {{ t('chat.clarify.optionCount', { count: totalSuggestionCount }, `${totalSuggestionCount} 项建议`) }}
        </span>
        <span v-if="collapsed" class="clarify-block__pending">{{ t('chat.clarify.pending') }}</span>
        <span v-else-if="questions.length > 1" class="clarify-block__page">{{ page + 1 }}/{{ questions.length }}</span>
        <q-icon
          name="expand_more"
          size="18px"
          class="clarify-block__chevron"
          :class="{ 'clarify-block__chevron--expanded': !collapsed }"
          aria-hidden="true"
        />
      </button>

      <div v-show="!collapsed" class="clarify-block__body">
        <div class="clarify-block__question">
          <span class="clarify-block__question-text">{{ currentQuestion.question }}</span>
          <span class="clarify-block__mode-hint">
            {{ currentQuestion.mode === 'multi' ? t('chat.clarify.multiHint') : t('chat.clarify.singleHint') }}
          </span>
        </div>

        <div
          v-if="currentOptionItems.length > 0"
          class="clarify-block__options"
          :role="currentQuestion.mode === 'multi' ? 'group' : 'radiogroup'"
        >
          <div
            v-for="(item, optIdx) in currentOptionItems"
            :key="item.value"
            class="clarify-block__option"
            :class="{ 'clarify-block__option--selected': isSelected(page, item.value) }"
            role="option"
            :aria-selected="isSelected(page, item.value)"
            tabindex="0"
            @click="toggleOption(page, item.value)"
            @keydown.enter.space.prevent="toggleOption(page, item.value)"
          >
            <span
              class="clarify-block__option-box clarify-block__option-num"
              :class="{ 'clarify-block__option-box--radio': currentQuestion.mode !== 'multi' }"
            >
              <span v-if="isSelected(page, item.value)" class="clarify-block__option-tick">✓</span>
              <span v-else class="clarify-block__option-idx">{{ optIdx + 1 }}</span>
            </span>
            <span class="clarify-block__option-label">
              <span class="clarify-block__option-title">{{ item.title }}</span>
              <span v-if="item.description" class="clarify-block__option-desc">{{ item.description }}</span>
            </span>
            <span v-if="isRecommended(currentQuestion, item.value)" class="clarify-block__recommended">
              {{ t('chat.clarify.recommended') }}
            </span>
          </div>
        </div>

        <input
          v-model="others[page]"
          type="text"
          class="clarify-block__other"
          :placeholder="t('chat.clarify.otherPlaceholder')"
          :disabled="submitting"
        />

        <div class="clarify-block__nav">
          <button
            v-if="questions.length > 1"
            class="clarify-block__btn clarify-block__btn--nav"
            :disabled="page === 0 || submitting"
            @click="prevPage"
          >
            {{ t('chat.clarify.prev') }}
          </button>
          <button
            v-if="!isLastPage"
            class="clarify-block__btn clarify-block__btn--nav clarify-block__btn--next"
            :disabled="submitting"
            @click="nextPage"
          >
            {{ t('chat.clarify.next') }}
          </button>
          <button v-else class="clarify-block__btn clarify-block__btn--finish" :disabled="submitting" @click="onFinish">
            {{ submitting ? t('chat.clarify.submitting') : t('chat.clarify.finish') }}
          </button>
        </div>
      </div>
    </div>

    <!-- 只读摘要态：已提交（默认收起，点击标题栏展开查看问题、已选项与填写内容） -->
    <div v-else-if="step.Status === 'completed'" class="clarify-block clarify-block--completed">
      <button
        type="button"
        class="clarify-block__header"
        :aria-expanded="summaryExpanded"
        @click="summaryExpanded = !summaryExpanded"
      >
        <span class="clarify-block__icon clarify-block__icon--done">
          <q-icon name="check" size="13px" />
        </span>
        <span class="clarify-block__label">{{ t('chat.clarify.title') }}</span>
        <span v-if="!summaryExpanded && completedSummaryPreview" class="clarify-block__preview ellipsis">
          {{ completedSummaryPreview }}
        </span>
        <q-icon
          name="expand_more"
          size="18px"
          class="clarify-block__chevron"
          :class="{ 'clarify-block__chevron--expanded': summaryExpanded }"
          aria-hidden="true"
        />
      </button>
      <div v-show="summaryExpanded" class="clarify-block__qa-list">
        <div v-if="freeTextReply" class="clarify-block__qa">
          <div class="clarify-block__q">
            <span>{{ t('chat.clarify.freeTextLabel', '对话中直接补充') }}</span>
          </div>
          <div class="clarify-block__a">
            <div class="clarify-block__a-other">
              <span class="clarify-block__a-tag">{{ t('chat.clarify.filledLabel', '填写') }}</span>
              <span>{{ freeTextReply }}</span>
            </div>
          </div>
        </div>
        <div v-for="(q, i) in questions" :key="i" class="clarify-block__qa">
          <div class="clarify-block__q">
            <span class="clarify-block__q-idx">{{ i + 1 }}.</span>
            <span>{{ q.question }}</span>
          </div>
          <div class="clarify-block__a">
            <template v-if="answerDetail(i).selected.length || answerDetail(i).other">
              <div v-if="answerDetail(i).selected.length" class="clarify-block__a-chips">
                <span v-for="sel in answerDetail(i).selected" :key="sel" class="clarify-block__a-chip">
                  <q-icon name="check" size="12px" aria-hidden="true" />
                  <span>{{ sel }}</span>
                </span>
              </div>
              <div v-if="answerDetail(i).other" class="clarify-block__a-other">
                <span class="clarify-block__a-tag">{{ t('chat.clarify.filledLabel', '填写') }}</span>
                <span>{{ answerDetail(i).other }}</span>
              </div>
            </template>
            <span v-else class="clarify-block__a-fallback">{{ answerDisplay(i) }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- 已跳过/失效/取消：只读折叠条，不可再提交，展开可回顾原问题 -->
    <div v-else class="clarify-block clarify-block--closed">
      <button
        type="button"
        class="clarify-block__header"
        :aria-expanded="summaryExpanded"
        @click="summaryExpanded = !summaryExpanded"
      >
        <span class="clarify-block__icon clarify-block__icon--closed">
          <q-icon :name="expired ? 'skip_next' : 'close'" size="13px" />
        </span>
        <span class="clarify-block__label">{{ t('chat.clarify.title') }}</span>
        <span v-if="firstQuestionPreview" class="clarify-block__preview ellipsis">
          {{ firstQuestionPreview }}
        </span>
        <span class="clarify-block__expired-tag">
          {{ expired ? t('chat.clarify.expired', '已跳过') : t('chat.clarify.cancelled') }}
        </span>
        <q-icon
          name="expand_more"
          size="18px"
          class="clarify-block__chevron"
          :class="{ 'clarify-block__chevron--expanded': summaryExpanded }"
          aria-hidden="true"
        />
      </button>
      <div v-show="summaryExpanded" class="clarify-block__qa-list">
        <div v-if="freeTextReply" class="clarify-block__qa">
          <div class="clarify-block__q">
            <span>{{ t('chat.clarify.freeTextLabel', '对话中直接补充') }}</span>
          </div>
          <div class="clarify-block__a">
            <div class="clarify-block__a-other">
              <span class="clarify-block__a-tag">{{ t('chat.clarify.filledLabel', '填写') }}</span>
              <span>{{ freeTextReply }}</span>
            </div>
          </div>
        </div>
        <div v-for="(q, i) in questions" :key="i" class="clarify-block__qa">
          <div class="clarify-block__q">
            <span class="clarify-block__q-idx">{{ i + 1 }}.</span>
            <span>{{ q.question }}</span>
          </div>
          <div class="clarify-block__a">
            <span class="clarify-block__a-fallback">
              {{
                expired
                  ? t('chat.clarify.expiredDetail', '后续已有新对话，此提问已自动跳过')
                  : t('chat.clarify.cancelled')
              }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onUnmounted } from 'vue';
import { useI18n } from 'vue-i18n';
import type {
  Step,
  ClarificationEnvelope,
  ClarificationQuestion,
  ClarificationAnswer,
} from '../../../features/chat/v2Types';
import type { SubmitClarificationPayload } from '../../../features/chat/types';
import {
  extractClarifySuggestionsFromReply,
  parseClarifyOptionDisplay,
  type ClarifyOptionDisplay,
} from '../../../features/chat/clarifyOptions';

// Safe i18n wrapper — falls back to the fallback/key when the i18n plugin isn't
// installed (e.g., during unit tests without app.use(i18n)).
function useSafeI18n() {
  try {
    return useI18n();
  } catch {
    return {
      t: (key: string, paramsOrFallback?: string | Record<string, unknown>, fallback?: string) => {
        if (typeof fallback === 'string') return fallback;
        if (typeof paramsOrFallback === 'string') return paramsOrFallback;
        return key;
      },
    };
  }
}

const props = defineProps<{ step: Step; expired?: boolean; replyContext?: string }>();
const emit = defineEmits<{
  'submit-clarification': [payload: SubmitClarificationPayload];
}>();

const { t } = useSafeI18n();

// --- Content envelope parsing (fail-open: render nothing on bad JSON) ---
const envelope = computed<ClarificationEnvelope | null>(() => {
  try {
    const parsed = JSON.parse(props.step.Content) as ClarificationEnvelope;
    if (parsed && Array.isArray(parsed.questions)) return parsed;
  } catch {
    /* ignore malformed content */
  }
  return null;
});

const fallbackReplyOptions = computed<string[]>(() => extractClarifySuggestionsFromReply(props.replyContext));

const questions = computed<ClarificationQuestion[]>(() => {
  const raw = envelope.value?.questions ?? [];
  if (!raw.length) return [];
  return raw.map((q, idx) => {
    const hasOpts = Array.isArray(q.options) && q.options.length > 0;
    if (hasOpts || idx !== 0 || fallbackReplyOptions.value.length === 0) {
      return { ...q, options: Array.isArray(q.options) ? q.options : [] };
    }
    return { ...q, options: fallbackReplyOptions.value };
  });
});
const totalSuggestionCount = computed(() =>
  questions.value.reduce((acc, q) => acc + (Array.isArray(q.options) ? q.options.length : 0), 0),
);
const submittedAnswers = computed<ClarificationAnswer[] | null>(() => envelope.value?.answers ?? null);

// --- Interactive state ---
const page = ref(0);
const selections = ref<string[][]>([]);
const others = ref<string[]>([]);
const submitting = ref(false);
// 等待态：默认收起，点击展开填写
const collapsed = ref(true);
// 完成态摘要：默认收起，点击标题栏展开查看问题、选择与填写内容
const summaryExpanded = ref(false);
const SUBMIT_TIMEOUT_MS = 15_000;
let submitTimer: ReturnType<typeof setTimeout> | null = null;

function draftStorageKey(stepId: string): string {
  return `aranea:clarify-draft:${stepId}`;
}

function loadDraft(stepId: string, count: number): { page: number; selections: string[][]; others: string[] } | null {
  if (!stepId || typeof sessionStorage === 'undefined') return null;
  try {
    const raw = sessionStorage.getItem(draftStorageKey(stepId));
    if (!raw) return null;
    const parsed = JSON.parse(raw) as { page?: number; selections?: string[][]; others?: string[] };
    if (!Array.isArray(parsed.selections) || parsed.selections.length !== count) return null;
    if (!Array.isArray(parsed.others) || parsed.others.length !== count) return null;
    return {
      page: typeof parsed.page === 'number' ? Math.max(0, Math.min(parsed.page, count - 1)) : 0,
      selections: parsed.selections.map((row) => (Array.isArray(row) ? row.map(String) : [])),
      others: parsed.others.map((row) => (typeof row === 'string' ? row : '')),
    };
  } catch {
    return null;
  }
}

function saveDraft() {
  if (props.step.Status !== 'awaiting_input' || props.expired || typeof sessionStorage === 'undefined') return;
  const stepId = props.step.ID;
  if (!stepId || !questions.value.length) return;
  const hasContent =
    selections.value.some((row) => row.length > 0) || others.value.some((text) => text.trim().length > 0);
  try {
    if (!hasContent) {
      sessionStorage.removeItem(draftStorageKey(stepId));
      return;
    }
    sessionStorage.setItem(
      draftStorageKey(stepId),
      JSON.stringify({ page: page.value, selections: selections.value, others: others.value }),
    );
  } catch {
    /* ignore storage quota errors */
  }
}

function clearDraft(stepId = props.step.ID) {
  if (!stepId || typeof sessionStorage === 'undefined') return;
  try {
    sessionStorage.removeItem(draftStorageKey(stepId));
  } catch {
    /* ignore */
  }
}

// Initialize per-question answer state once questions are known, restoring persisted draft if any.
watch(
  [() => props.step.ID, questions],
  ([stepId, qs]) => {
    const restored = props.step.Status === 'awaiting_input' && !props.expired ? loadDraft(stepId, qs.length) : null;
    if (restored) {
      selections.value = restored.selections;
      others.value = restored.others;
      page.value = restored.page;
    } else if (selections.value.length !== qs.length) {
      selections.value = qs.map(() => []);
      others.value = qs.map(() => '');
      page.value = 0;
    }
  },
  { immediate: true },
);

watch([selections, others, page], saveDraft, { deep: true });

watch(
  () => props.expired,
  (isExpired) => {
    if (isExpired) clearDraft();
  },
);

const currentQuestion = computed<ClarificationQuestion>(() => {
  const qs = questions.value;
  const idx = Math.min(page.value, Math.max(0, qs.length - 1));
  return qs[idx] ?? { question: '', mode: 'single', options: [], recommended: [] };
});

const currentOptionItems = computed<ClarifyOptionDisplay[]>(() =>
  (currentQuestion.value.options ?? []).map((opt) => parseClarifyOptionDisplay(opt)),
);

const isLastPage = computed(() => page.value >= questions.value.length - 1);

function isSelected(qIdx: number, opt: string): boolean {
  return selections.value[qIdx]?.includes(opt) ?? false;
}

function isRecommended(q: ClarificationQuestion, opt: string): boolean {
  return Array.isArray(q.recommended) && q.recommended.includes(opt);
}

function toggleOption(qIdx: number, opt: string) {
  if (submitting.value) return;
  const q = questions.value[qIdx];
  if (!q) return;
  const current = selections.value[qIdx] ?? [];
  if (q.mode === 'multi') {
    selections.value[qIdx] = current.includes(opt) ? current.filter((o) => o !== opt) : [...current, opt];
  } else {
    // single：再次点击已选项可取消（恢复「留空 = 按推荐」）
    selections.value[qIdx] = current.includes(opt) ? [] : [opt];
  }
}

function prevPage() {
  if (page.value > 0) page.value -= 1;
}

function nextPage() {
  if (page.value < questions.value.length - 1) page.value += 1;
}

function onFinish() {
  if (submitting.value) return;
  submitting.value = true;
  // 提交后默认收起，清理未提交草稿，等待状态切换为 completed
  clearDraft();
  collapsed.value = true;
  summaryExpanded.value = false;
  submitTimer = setTimeout(() => {
    submitting.value = false;
  }, SUBMIT_TIMEOUT_MS);
  emit('submit-clarification', {
    sessionId: props.step.SessionID,
    stepId: props.step.ID,
    answers: questions.value.map((_, i) => ({
      selected: [...(selections.value[i] ?? [])],
      other: (others.value[i] ?? '').trim(),
    })),
  });
}

// Reset submitting state when the step flips (WS step.updated arrives).
watch(
  () => props.step.Status,
  (nextStatus) => {
    submitting.value = false;
    if (nextStatus !== 'awaiting_input') {
      clearDraft();
    }
    if (nextStatus === 'completed') {
      summaryExpanded.value = false;
      collapsed.value = true;
    }
    if (submitTimer) {
      clearTimeout(submitTimer);
      submitTimer = null;
    }
  },
);

onUnmounted(() => {
  if (submitTimer) {
    clearTimeout(submitTimer);
    submitTimer = null;
  }
});

const firstQuestionPreview = computed(() => questions.value[0]?.question?.trim() ?? '');
const freeTextReply = computed(() => (envelope.value?.free_text ?? '').trim());
const completedSummaryPreview = computed(() => {
  if (freeTextReply.value) return freeTextReply.value;
  if (!questions.value.length) return '';
  const firstAns = answerDisplay(0);
  return questions.value.length > 1 ? `${firstAns} · +${questions.value.length - 1}` : firstAns;
});

function answerDetail(i: number): { selected: string[]; other: string } {
  const ans = submittedAnswers.value?.[i];
  return {
    selected: (ans?.selected ?? []).filter((item) => Boolean(item && item.trim())),
    other: (ans?.other ?? '').trim(),
  };
}

// --- Summary rendering ---
function answerDisplay(i: number): string {
  const q = questions.value[i];
  const ans = submittedAnswers.value?.[i];
  // 跳过的问题后端回写 selected=null（Go nil slice），必须空值安全。
  const selected = ans?.selected ?? [];
  const other = (ans?.other ?? '').trim();
  if (selected.length > 0 || other !== '') {
    const parts = [...selected];
    if (other) parts.push(other);
    return parts.join('、');
  }
  const recommended = q?.recommended ?? [];
  if (recommended.length > 0) {
    return t('chat.clarify.asRecommended', { value: recommended.join('、') });
  }
  return t('chat.clarify.noPreference');
}
</script>

<style lang="sass" scoped>
@keyframes clarify-breathe
  0%, 100%
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--color-accent) 16%, transparent)
  50%
    box-shadow: 0 0 12px 0 color-mix(in srgb, var(--color-accent) 10%, transparent)

.clarify-block
  border-radius: 12px
  overflow: hidden
  font-size: var(--nt-fs-panel)
  background: var(--glass-surface)

  &--awaiting
    border: 1px solid color-mix(in srgb, var(--color-accent) 35%, transparent)
    animation: clarify-breathe 2.4s ease-in-out infinite

  &--completed
    border: 1px solid var(--glass-border)

  &--closed
    border: 1px solid var(--glass-border)
    opacity: 0.78

    > .clarify-block__header
      background: var(--nt-tile-bg)

      &:hover
        background: var(--nt-tile-hover)

  // ---- 标题栏（状态配色：等待=accent 淡底 / 完成=成功绿淡底） ----
  &__header
    display: flex
    align-items: center
    gap: var(--nt-space-2)
    width: 100%
    margin: 0
    padding: var(--nt-space-2) var(--nt-space-3)
    border: none
    cursor: pointer
    font: inherit
    text-align: left
    transition: background 0.15s ease

    &:focus-visible
      outline: var(--focus-ring)
      outline-offset: -2px

    .clarify-block--awaiting > &
      background: color-mix(in srgb, var(--color-accent) 10%, transparent)

      &:hover
        background: color-mix(in srgb, var(--color-accent) 16%, transparent)

    .clarify-block--completed > &
      background: color-mix(in srgb, var(--color-success) 10%, transparent)

      &:hover
        background: color-mix(in srgb, var(--color-success) 16%, transparent)

  &__icon
    flex-shrink: 0
    width: 20px
    height: 20px
    border-radius: 50%
    display: flex
    align-items: center
    justify-content: center
    color: var(--color-on-accent)
    background: var(--color-accent)

    &--done
      background: var(--color-success)

    &--closed
      background: var(--nt-bg-3)
      color: var(--nt-text-3)

  &__expired-tag
    margin-left: auto
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
    border-radius: var(--nt-radius-pill)
    background: var(--nt-tile-hover)
    color: var(--nt-text-3)

  &__label
    flex-shrink: 0
    font-weight: 600
    color: var(--color-text-heading)

  &__preview
    flex: 1
    min-width: 0
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-2)

  &__opt-count
    margin-left: auto
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
    border-radius: var(--nt-radius-pill)
    color: var(--nt-accent)
    background: var(--nt-accent-soft)
    border: 1px solid var(--nt-accent-border)

  &__pending
    margin-left: auto
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
    border-radius: 999px
    color: var(--color-text-tertiary)
    border: 1px solid var(--glass-border)

    .clarify-block__opt-count + &
      margin-left: 0

  &__page
    margin-left: auto
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    color: var(--color-text-tertiary)
    font-variant-numeric: tabular-nums

  &__chevron
    flex-shrink: 0
    color: var(--color-text-tertiary)
    transition: transform 0.18s ease, color 0.15s ease

    &--expanded
      transform: rotate(180deg)

    .clarify-block__header:hover &
      color: var(--color-text-primary)

  // ---- 作答区 ----
  &__body
    padding: var(--nt-space-3) var(--nt-space-4)
    border-top: 1px solid var(--glass-border)

  &__question
    display: flex
    align-items: baseline
    gap: var(--nt-space-2)
    margin-bottom: var(--nt-space-3)

  &__question-text
    color: var(--color-text-primary)
    line-height: 1.5
    font-weight: 600

  &__mode-hint
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    color: var(--color-text-tertiary)

  &__options
    display: flex
    flex-direction: column
    gap: var(--nt-space-2)
    margin-bottom: var(--nt-space-3)

  &__option
    display: flex
    align-items: flex-start
    gap: 10px
    padding: 9px var(--nt-space-3)
    border-radius: var(--nt-radius-m)
    border: 1px solid var(--nt-border-0)
    background: var(--nt-tile-bg)
    cursor: pointer
    transition: border-color var(--nt-transition), background-color var(--nt-transition)
    user-select: none

    &:hover
      border-color: var(--nt-accent-border)
      background: var(--nt-tile-hover)

    &--selected
      border-color: var(--nt-accent)
      background: var(--nt-accent-soft)

  &__option-box
    flex-shrink: 0
    width: 20px
    height: 20px
    margin-top: 1px
    border-radius: var(--nt-radius-s)
    border: 1px solid var(--nt-border-1)
    background: var(--nt-bg-2)
    display: flex
    align-items: center
    justify-content: center
    color: var(--nt-text-2)
    font-family: var(--nt-font-mono)
    font-size: var(--nt-fs-micro)
    font-weight: 600
    transition: border-color var(--nt-transition), background-color var(--nt-transition), color var(--nt-transition)

    &--radio
      border-radius: var(--nt-radius-pill)

    .clarify-block__option--selected &
      border-color: var(--nt-accent)
      background: var(--nt-accent)
      color: var(--nt-on-accent)

  &__option-idx
    line-height: 1

  &__option-tick
    font-size: var(--nt-fs-micro)
    line-height: 1
    color: var(--nt-on-accent)

  &__option-label
    display: flex
    flex-direction: column
    gap: 2px
    flex: 1
    min-width: 0
    color: var(--nt-text-0)
    line-height: 1.45
    word-break: break-word

  &__option-title
    font-size: var(--nt-fs-panel)
    font-weight: 500
    color: var(--nt-text-0)

  &__option-desc
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-2)
    line-height: 1.45

  &__recommended
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
    border-radius: 999px
    color: var(--color-accent)
    border: 1px solid color-mix(in srgb, var(--color-accent) 45%, transparent)
    background: color-mix(in srgb, var(--color-accent) 10%, transparent)

  &__other
    width: 100%
    box-sizing: border-box
    padding: var(--nt-space-2) var(--nt-space-3)
    margin-bottom: var(--nt-space-3)
    border-radius: 8px
    border: 1px solid var(--glass-border)
    background: transparent
    color: var(--color-text-primary)
    font-size: var(--nt-fs-panel)
    outline: none
    transition: border-color 0.15s ease

    &:focus
      border-color: var(--color-accent)

    &:focus-visible
      outline: var(--focus-ring)
      outline-offset: 2px

    &::placeholder
      color: var(--color-text-tertiary)

  &__nav
    display: flex
    justify-content: flex-end
    gap: var(--nt-space-2)

  &__btn
    padding: var(--nt-space-2) var(--nt-space-4)
    border-radius: 8px
    font-size: var(--nt-fs-caption)
    font-weight: 500
    cursor: pointer
    transition: background 0.15s ease, border-color 0.15s ease, opacity 0.15s ease
    white-space: nowrap

    &:disabled
      opacity: 0.4
      cursor: not-allowed

    &--nav
      background: transparent
      border: 1px solid var(--glass-border)
      color: var(--color-text-secondary)

      &:hover:not(:disabled)
        border-color: color-mix(in srgb, var(--color-accent) 45%, transparent)
        background: color-mix(in srgb, var(--color-accent) 8%, transparent)

    &--finish
      background: var(--color-accent)
      border: 1px solid var(--color-accent)
      color: var(--color-on-accent)

      &:hover:not(:disabled)
        background: var(--color-accent-hover)
        border-color: var(--color-accent-hover)

  // ---- 完成态问答记录 ----
  &__qa-list
    display: flex
    flex-direction: column
    gap: var(--nt-space-3)
    padding: var(--nt-space-3) var(--nt-space-4)
    border-top: 1px solid var(--glass-border)

  &__q
    display: flex
    align-items: baseline
    gap: 4px
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-2)
    line-height: 1.45

  &__q-idx
    flex-shrink: 0
    font-family: var(--nt-font-mono)
    color: var(--nt-text-3)

  &__a
    display: flex
    flex-direction: column
    gap: 6px
    margin-top: 4px
    font-size: var(--nt-fs-panel)
    color: var(--nt-text-0)
    line-height: 1.5

  &__a-chips
    display: flex
    flex-wrap: wrap
    gap: 6px

  &__a-chip
    display: inline-flex
    align-items: center
    gap: 4px
    padding: 2px 8px
    border-radius: var(--nt-radius-pill)
    background: var(--nt-accent-soft)
    border: 1px solid var(--nt-accent-border)
    color: var(--nt-accent)
    font-size: var(--nt-fs-micro)
    font-weight: 500

  &__a-other
    display: inline-flex
    align-items: baseline
    gap: 6px
    padding: 4px 8px
    border-radius: var(--nt-radius-s)
    background: var(--nt-tile-bg)
    border: 1px solid var(--nt-border-0)
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-1)

  &__a-tag
    flex-shrink: 0
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)

  &__a-fallback
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-2)

  // ---- 取消态 ----
  &__closed-icon
    flex-shrink: 0
    font-size: var(--nt-fs-caption)
    color: var(--color-text-tertiary)

  &__summary
    color: var(--color-text-secondary)

// 移动端（<600px，72 §3.2 触控化）：标题栏/选项/输入/导航按钮触控目标 ≥44px
@media (max-width: 599px)
  .clarify-block
    &__header
      min-height: 44px

    &__option
      min-height: 44px
      padding: var(--nt-space-2) var(--nt-space-3)

    &__other
      min-height: 44px
      padding: var(--nt-space-2) var(--nt-space-3)
      font-size: var(--nt-fs-body)

    &__nav
      gap: var(--nt-space-3)

    &__btn
      flex: 1 1 0
      min-height: 44px
      font-size: var(--nt-fs-panel)
</style>
