<template>
  <aside class="evidence-rail" :aria-label="t('shell.approvalEvidence.title')">
    <template v-if="item">
      <header class="evidence-rail__head">
        <div class="evidence-rail__head-main">
          <div class="evidence-rail__kicker">
            <span class="evidence-rail__kind">{{ t(`approvalsPage.kind_${item.kind}`) }}</span>
            <span v-if="backlog > 0" class="evidence-rail__backlog mono">
              {{ t('shell.approvalEvidence.sameKindBacklog', { n: backlog }) }}
            </span>
            <button
              type="button"
              class="evidence-rail__id-chip mono"
              translate="no"
              :title="copiedId ? t('shell.approvalDock.copied') : t('shell.approvalDock.copyId')"
              :aria-label="copiedId ? t('shell.approvalDock.copied') : t('shell.approvalDock.copyId')"
              @click="copyItemId"
            >
              <span class="evidence-rail__id-text">{{ item.id }}</span>
              <span class="evidence-rail__id-state" aria-hidden="true">{{ copiedId ? '✓' : '⧉' }}</span>
            </button>
          </div>
          <h2 class="evidence-rail__title">{{ item.title || item.id }}</h2>
        </div>

        <div class="evidence-rail__risk" :data-risk="item.risk_level || 'none'">
          <span class="evidence-rail__risk-label">{{ t('shell.approvalEvidence.riskLabel') }}</span>
          <span class="risk-meter" :data-risk="item.risk_level || 'none'" role="img" :aria-label="riskText">
            <i
              v-for="level in RISK_LEVELS"
              :key="level"
              class="risk-meter__tick"
              :class="{ 'risk-meter__tick--on': riskOn(level) }"
            />
          </span>
          <strong class="risk-meter__text" :data-risk="item.risk_level || 'none'">{{ riskText }}</strong>
        </div>
      </header>

      <!-- 1. 核心业务问题诊断：直接回答「出了什么问题、原因是什么、建议怎么做」 -->
      <div class="evidence-rail__diagnosis" :data-risk="item.risk_level || 'none'">
        <div class="evidence-rail__diagnosis-head">
          <span class="evidence-rail__diagnosis-title">{{ t('shell.approvalEvidence.diagnosisTitle') }}</span>
          <span v-if="detailLoading && !diagnosisText" class="evidence-rail__diagnosis-loading">
            {{ t('shell.approvalEvidence.diagnosisLoading') }}
          </span>
        </div>

        <p v-if="diagnosisText" class="evidence-rail__diagnosis-body">{{ diagnosisText }}</p>
        <p v-else-if="!detailLoading" class="evidence-rail__diagnosis-empty">
          {{ t('shell.approvalEvidence.diagnosisMissing') }}
        </p>

        <div v-if="errorText" class="evidence-rail__error-box" role="alert">
          <span class="evidence-rail__sub-label">{{ t('shell.approvalEvidence.taskErrorLabel') }}</span>
          <pre class="evidence-rail__error-pre mono" translate="no">{{ errorText }}</pre>
        </div>

        <div v-if="taskPromptText && taskPromptText !== item.title" class="evidence-rail__prompt-box">
          <span class="evidence-rail__sub-label">{{ t('shell.approvalEvidence.taskPromptLabel') }}</span>
          <p class="evidence-rail__prompt-body">{{ taskPromptText }}</p>
        </div>

        <div v-if="scheduleItems.length" class="evidence-rail__schedule-box">
          <span class="evidence-rail__sub-label">
            {{ t('shell.approvalEvidence.scheduleItemsTitle', { n: scheduleItems.length }) }}
          </span>
          <ul class="evidence-rail__schedule-list">
            <li
              v-for="(entry, idx) in scheduleItems"
              :key="`${entry.title}-${idx}`"
              class="evidence-rail__schedule-row"
            >
              <strong class="evidence-rail__schedule-title">{{ entry.title }}</strong>
              <span v-if="entry.start || entry.end" class="evidence-rail__schedule-time mono">
                {{ [entry.start, entry.end].filter(Boolean).join(' → ') }}
              </span>
              <span v-if="entry.note" class="evidence-rail__schedule-note">{{ entry.note }}</span>
            </li>
          </ul>
        </div>
      </div>

      <!-- 仅巡检诊断（无自动修改补丁）的明确业务提醒 -->
      <div v-if="applicable === false" class="evidence-rail__advisory" role="status">
        <div class="evidence-rail__advisory-copy">
          <strong class="evidence-rail__advisory-title">
            {{ t('shell.approvalEvidence.notApplicableBannerTitle') }}
          </strong>
          <p class="evidence-rail__advisory-body">{{ t('shell.approvalEvidence.notApplicableBannerBody') }}</p>
        </div>
        <button
          v-if="targetRoute"
          type="button"
          class="evidence-rail__target-btn"
          @click="emit('open-target', targetRoute)"
        >
          {{ targetRouteLabel }}
        </button>
      </div>

      <!-- 2. 影响对象与出处 + 自动校验与判定（保持 section[0] / section[1] 顺序契约） -->
      <div class="evidence-rail__overview">
        <section class="evidence-rail__section evidence-rail__card">
          <div class="evidence-rail__section-head">
            <h3 class="evidence-rail__h3">{{ t('shell.approvalEvidence.impact') }}</h3>
            <button
              v-if="targetRoute && applicable !== false"
              type="button"
              class="evidence-rail__target-link"
              @click="emit('open-target', targetRoute)"
            >
              {{ targetRouteLabel }}
            </button>
          </div>
          <dl v-if="impactRows.length" class="evidence-rail__dl">
            <div v-for="row in impactRows" :key="row.label" class="evidence-rail__row">
              <dt>{{ row.label }}</dt>
              <dd :class="{ mono: row.mono }" :translate="row.mono ? 'no' : undefined" :title="row.full || row.value">
                {{ row.value }}
              </dd>
            </div>
          </dl>
          <p v-else class="evidence-rail__muted">—</p>
        </section>

        <section class="evidence-rail__section evidence-rail__card">
          <h3 class="evidence-rail__h3">{{ t('shell.approvalEvidence.machineVerdict') }}</h3>
          <dl v-if="verdictDisplayRows.length" class="evidence-rail__dl">
            <div v-for="entry in verdictDisplayRows" :key="entry.key" class="evidence-rail__row">
              <dt :class="{ mono: entry.monoKey }" :translate="entry.monoKey ? 'no' : undefined">{{ entry.label }}</dt>
              <dd
                :class="{ mono: entry.monoVal }"
                :translate="entry.monoVal ? 'no' : undefined"
                :data-tone="entry.tone"
                :title="entry.value"
              >
                {{ entry.value }}
              </dd>
            </div>
          </dl>
          <p v-else class="evidence-rail__muted">{{ t('shell.approvalEvidence.noVerdict') }}</p>
        </section>
      </div>

      <!-- 3. 变更 / 草案预览（有实质内容变更时展示） -->
      <section v-if="diffLines.length" class="evidence-rail__diff">
        <h3 class="evidence-rail__h3">{{ t('shell.approvalEvidence.diffPreviewTitle') }}</h3>
        <div class="evidence-rail__diff-box mono" translate="no">
          <div v-for="(line, idx) in diffLines" :key="idx" class="evidence-rail__diff-line" :data-diff="line.kind">
            {{ line.text }}
          </div>
        </div>
      </section>

      <!-- 4. 业务上下文 + 折叠原始技术参数（保持 section[2] 契约） -->
      <section class="evidence-rail__section evidence-rail__section--context">
        <div class="evidence-rail__section-head">
          <h3 class="evidence-rail__h3">{{ t('shell.approvalEvidence.context') }}</h3>
          <span v-if="businessContextRows.length" class="evidence-rail__count mono">
            {{ t('shell.approvalEvidence.contextCount', { n: businessContextRows.length }) }}
          </span>
        </div>

        <dl v-if="businessContextRows.length" class="evidence-rail__kv-grid">
          <div v-for="entry in businessContextRows" :key="entry.rawKey" class="evidence-rail__kv-item">
            <dt :title="entry.rawKey">{{ entry.label }}</dt>
            <dd
              :class="{ mono: entry.mono }"
              :translate="entry.mono ? 'no' : undefined"
              :data-tone="entry.tone"
              :title="entry.value"
            >
              {{ entry.value }}
            </dd>
          </div>
        </dl>
        <pre v-else-if="item.context_raw" class="evidence-rail__raw mono" translate="no">{{ item.context_raw }}</pre>
        <p v-else-if="!rawTechEntries.length" class="evidence-rail__muted">
          {{ t('shell.approvalEvidence.noContext') }}
        </p>

        <details v-if="rawTechEntries.length" class="evidence-rail__raw-details">
          <summary class="evidence-rail__raw-summary">
            {{ t('shell.approvalEvidence.showRawTech', { n: rawTechEntries.length }) }}
          </summary>
          <dl class="evidence-rail__raw-grid">
            <div v-for="entry in rawTechEntries" :key="entry.key" class="evidence-rail__raw-item">
              <dt class="mono" translate="no">{{ entry.key }}</dt>
              <dd class="mono" translate="no" :title="entry.value">{{ entry.value }}</dd>
            </div>
          </dl>
        </details>
      </section>

      <footer class="evidence-rail__foot">
        <div class="evidence-rail__meta-cell">
          <span class="evidence-rail__foot-label">{{ t('shell.approvalEvidence.requester') }}</span>
          <span class="evidence-rail__foot-val" :title="item.requester || undefined">
            {{ formatRequester(item.requester) }}
          </span>
        </div>
        <div class="evidence-rail__meta-cell">
          <span class="evidence-rail__foot-label">{{ t('shell.approvalEvidence.attribution') }}</span>
          <span class="evidence-rail__foot-val mono" translate="no" :title="item.agent_key || undefined">
            {{ detail?.targetName ? `${detail.targetName} (${item.agent_key})` : item.agent_key || '—' }}
          </span>
        </div>
        <div class="evidence-rail__meta-cell">
          <span class="evidence-rail__foot-label">{{ t('shell.approvalEvidence.createdAt') }}</span>
          <span class="evidence-rail__foot-val mono" translate="no">{{ fmtTime(item.created_at) }}</span>
        </div>
        <div class="evidence-rail__meta-cell">
          <span class="evidence-rail__foot-label">{{ t('shell.approvalEvidence.queuedFor') }}</span>
          <span class="evidence-rail__foot-val mono">{{ queuedFor }}</span>
        </div>
      </footer>
    </template>

    <div v-else class="evidence-rail__empty">
      <span class="evidence-rail__empty-mark" aria-hidden="true">◎</span>
      <p>{{ t('shell.approvalEvidence.empty') }}</p>
    </div>
  </aside>
</template>

<script setup lang="ts">
/**
 * EvidenceRail：审批证据与根因诊断工作台。
 * 按「问题根因与诊断 → 影响对象与出处 / 自动校验结论 → 拟变更预览 → 业务上下文与技术参数」
 * 分层呈现，让审批人在 3 秒内看清哪里出问题、原因是什么、通过后会发生什么。
 */
import { computed, onUnmounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  RISK_LEVELS,
  type ApprovalItemDetail,
  type ApprovalItemRow,
  type RiskLevelKey,
} from '../../features/approval/types';

const props = defineProps<{
  item: ApprovalItemRow | null;
  detail?: ApprovalItemDetail | null;
  detailLoading?: boolean;
  /** 同类型待办总数（含当前条），用于判断积压规模。 */
  backlog?: number;
}>();

const emit = defineEmits<{
  'open-target': [route: string];
}>();

const { t, te } = useI18n();
const copiedId = ref(false);
let copyTimer: ReturnType<typeof setTimeout> | undefined;

onUnmounted(() => {
  if (copyTimer) clearTimeout(copyTimer);
});

async function copyItemId() {
  const id = props.item?.id;
  if (!id || typeof navigator === 'undefined' || !navigator.clipboard) return;
  try {
    await navigator.clipboard.writeText(id);
    copiedId.value = true;
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      copiedId.value = false;
    }, 1800);
  } catch {
    copiedId.value = false;
  }
}

const IMPACT_GROUPS: { keys: string[]; labelKey: string }[] = [
  { keys: ['task_id', 'taskId', 'taskID'], labelKey: 'impactTask' },
  { keys: ['agent_id', 'agentId', 'agent_key', 'agentKey', 'target_id', 'targetId'], labelKey: 'impactAgent' },
  { keys: ['skill_id', 'skillId', 'skill_key', 'skillKey'], labelKey: 'impactSkill' },
  { keys: ['schedule_id', 'scheduleId', 'draft_id', 'draftId'], labelKey: 'impactSchedule' },
];

const VERDICT_PATTERN = /verdict|decision|machine|recommend|risk|score|confidence|policy|auto|reason/i;

/** 已提升到主诊断/影响面/校验卡的结构化键，不再作为零碎技术键值重复平铺。 */
const PROMOTED_KEYS = new Set([
  'diagnosis',
  'prompt',
  'error',
  'diff_preview',
  'sandbox_result',
  'items',
  'trigger_reason',
  'evolution_reason',
  'pattern_desc',
  'action_type',
  'lifecycle_status',
  'sandbox_passed',
  'target_type',
  'trigger_source',
  'suggestion_type',
  'applicable',
  'baseline_success_rate',
]);

type Tone = 'muted' | 'positive' | 'negative' | 'warn' | 'default';

function formatValue(value: unknown): string {
  if (value === null || value === undefined || value === '') return '—';
  return typeof value === 'object' ? JSON.stringify(value) : String(value);
}

function humanizeField(key: string): string {
  const i18nKey = `shell.approvalEvidence.fields.${key}`;
  return te(i18nKey) ? t(i18nKey) : key;
}

function humanizeValue(raw: unknown): string {
  if (raw === null || raw === undefined || raw === '') return '—';
  if (typeof raw === 'boolean') {
    return raw ? t('shell.approvalEvidence.boolYes') : t('shell.approvalEvidence.boolNo');
  }
  const str = typeof raw === 'object' ? JSON.stringify(raw) : String(raw);
  const i18nKey = `shell.approvalEvidence.values.${str}`;
  return te(i18nKey) ? t(i18nKey) : str;
}

function formatRequester(requester: string): string {
  if (!requester) return '—';
  const i18nKey = `shell.approvalEvidence.values.${requester}`;
  return te(i18nKey) ? `${t(i18nKey)} (${requester})` : requester;
}

function valueTone(value: string): Tone {
  if (value === '—') return 'muted';
  if (value === 'true' || value === 'approve' || value === 'passed') return 'positive';
  if (value === 'false' || value === 'reject' || value === 'failed') return 'negative';
  return 'default';
}

const contextObject = computed<Record<string, unknown>>(() => props.item?.context ?? {});

const diagnosisText = computed(() => {
  const fromDetail = props.detail?.diagnosis?.trim();
  if (fromDetail) return fromDetail;
  const ctx = contextObject.value;
  for (const key of ['diagnosis', 'evolution_reason', 'pattern_desc', 'trigger_reason']) {
    const val = typeof ctx[key] === 'string' ? ctx[key].trim() : '';
    if (val && val !== props.item?.title?.trim()) return val;
  }
  const summary = props.item?.summary?.trim() ?? '';
  const title = props.item?.title?.trim() ?? '';
  if (summary && summary !== title) return summary;
  return '';
});

const errorText = computed(() => {
  const fromDetail = props.detail?.errorText?.trim();
  if (fromDetail) return fromDetail;
  const raw = contextObject.value.error;
  return typeof raw === 'string' ? raw.trim() : '';
});

const taskPromptText = computed(() => {
  if (props.item?.kind !== 'task_review') return '';
  const fromDetail = props.detail?.prompt?.trim();
  if (fromDetail) return fromDetail;
  const raw = contextObject.value.prompt;
  return typeof raw === 'string' ? raw.trim() : '';
});

const scheduleItems = computed(() => props.detail?.scheduleItems ?? []);

const applicable = computed<boolean | undefined>(() => {
  if (typeof props.detail?.applicable === 'boolean') return props.detail.applicable;
  if (typeof contextObject.value.applicable === 'boolean') return contextObject.value.applicable;
  return undefined;
});

const targetRoute = computed(() => {
  if (props.detail?.targetRoute) return props.detail.targetRoute;
  const ctx = contextObject.value;
  if (props.item?.kind === 'evolution_suggestion') {
    const id = String(ctx.target_id ?? props.item.agent_key ?? '').trim();
    return id ? `/agents/${encodeURIComponent(id)}/settings` : '';
  }
  if (props.item?.kind === 'skill_approval') {
    const id = String(ctx.target_id ?? '').trim();
    return id ? `/skills/${encodeURIComponent(id)}` : '';
  }
  if (props.item?.kind === 'task_review') return '/tasks';
  return '';
});

const targetRouteLabel = computed(() => {
  if (props.item?.kind === 'evolution_suggestion') return t('shell.approvalEvidence.openTargetAgent');
  if (props.item?.kind === 'skill_approval') return t('shell.approvalEvidence.openTargetSkill');
  if (props.item?.kind === 'task_review') return t('shell.approvalEvidence.openTargetTasks');
  return t('shell.approvalEvidence.openTarget');
});

const impactRows = computed(() => {
  const context = contextObject.value;
  const rows: { label: string; value: string; full?: string; mono?: boolean }[] = [];
  for (const group of IMPACT_GROUPS) {
    const key = group.keys.find((candidate) => context[candidate] !== undefined && context[candidate] !== '');
    if (!key) continue;
    const rawVal = formatValue(context[key]);
    const displayVal =
      props.detail?.targetName && group.labelKey !== 'impactTask' ? `${props.detail.targetName} (${rawVal})` : rawVal;
    rows.push({
      label: t(`shell.approvalEvidence.${group.labelKey}`),
      value: displayVal,
      full: rawVal,
      mono: !props.detail?.targetName,
    });
  }
  const triggerSrc = typeof context.trigger_source === 'string' ? context.trigger_source : '';
  if (triggerSrc) {
    rows.push({
      label: t('shell.approvalEvidence.impactSource'),
      value: humanizeValue(triggerSrc),
      full: triggerSrc,
    });
  }
  const actionType = typeof context.action_type === 'string' ? context.action_type : '';
  const sugType =
    props.detail?.suggestionType || (typeof context.suggestion_type === 'string' ? context.suggestion_type : '');
  if (actionType || sugType) {
    const parts = [actionType ? humanizeValue(actionType) : '', sugType ? humanizeValue(sugType) : ''].filter(Boolean);
    rows.push({
      label: t('shell.approvalEvidence.impactAction'),
      value: parts.join(' · '),
    });
  }
  const stage = typeof context.lifecycle_status === 'string' ? context.lifecycle_status : '';
  if (stage) {
    rows.push({
      label: t('shell.approvalEvidence.impactStage'),
      value: humanizeValue(stage),
      full: stage,
    });
  }
  return rows;
});

const classifiedKeys = computed(() => {
  const context = contextObject.value;
  const impactKeys = new Set(
    IMPACT_GROUPS.flatMap((group) => {
      const key = group.keys.find((candidate) => context[candidate] !== undefined && context[candidate] !== '');
      return key ? [key] : [];
    }),
  );
  const verdict: { key: string; value: string; raw: unknown }[] = [];
  const rest: { key: string; value: string; raw: unknown }[] = [];
  for (const [key, value] of Object.entries(context)) {
    if (impactKeys.has(key)) continue;
    const entry = { key, value: formatValue(value), raw: value };
    (VERDICT_PATTERN.test(key) ? verdict : rest).push(entry);
  }
  return { verdict, rest };
});

const verdictDisplayRows = computed(() => {
  const rows: { key: string; label: string; value: string; tone: Tone; monoKey?: boolean; monoVal?: boolean }[] = [];
  const ctx = contextObject.value;

  if (typeof ctx.sandbox_passed === 'boolean') {
    rows.push({
      key: '__sandbox__',
      label: t('shell.approvalEvidence.sandboxLabel'),
      value: ctx.sandbox_passed ? t('shell.approvalEvidence.sandboxPassed') : t('shell.approvalEvidence.sandboxNotRun'),
      tone: ctx.sandbox_passed ? 'positive' : 'warn',
    });
  }
  if (typeof applicable.value === 'boolean') {
    rows.push({
      key: '__applicable__',
      label: t('shell.approvalEvidence.applicableLabel'),
      value: applicable.value ? t('shell.approvalEvidence.applicableYes') : t('shell.approvalEvidence.applicableNo'),
      tone: applicable.value ? 'positive' : 'warn',
    });
  }
  if (typeof ctx.baseline_success_rate === 'number') {
    const pct = ctx.baseline_success_rate <= 1 ? ctx.baseline_success_rate * 100 : ctx.baseline_success_rate;
    rows.push({
      key: '__baseline__',
      label: t('shell.approvalEvidence.baselineRateLabel'),
      value: `${pct.toFixed(1)}%`,
      tone: pct < 75 ? 'negative' : 'positive',
      monoVal: true,
    });
  }

  for (const entry of classifiedKeys.value.verdict) {
    if (PROMOTED_KEYS.has(entry.key)) continue;
    rows.push({
      key: entry.key,
      label: humanizeField(entry.key),
      value: entry.value,
      tone: valueTone(entry.value),
      monoKey: !te(`shell.approvalEvidence.fields.${entry.key}`),
      monoVal: true,
    });
  }

  const sandboxRes =
    props.detail?.sandboxResult ??
    (typeof ctx.sandbox_result === 'object' && ctx.sandbox_result && !Array.isArray(ctx.sandbox_result)
      ? (ctx.sandbox_result as Record<string, unknown>)
      : null);
  if (sandboxRes) {
    for (const [k, v] of Object.entries(sandboxRes).slice(0, 4)) {
      const formatted = formatValue(v);
      rows.push({
        key: `sandbox_${k}`,
        label: `${t('shell.approvalEvidence.sandboxResultTitle')} · ${k}`,
        value: formatted,
        tone: valueTone(formatted),
        monoVal: true,
      });
    }
  }
  return rows;
});

const businessContextRows = computed(() => {
  const rows: { rawKey: string; label: string; value: string; tone: Tone; mono: boolean }[] = [];
  for (const entry of classifiedKeys.value.rest) {
    if (PROMOTED_KEYS.has(entry.key)) continue;
    if (entry.value === '—') continue;
    const translatedVal = humanizeValue(entry.raw);
    rows.push({
      rawKey: entry.key,
      label: humanizeField(entry.key),
      value: translatedVal,
      tone: valueTone(entry.value),
      mono: translatedVal === entry.value,
    });
  }
  return rows;
});

const rawTechEntries = computed(() => {
  const shownKeys = new Set(businessContextRows.value.map((r) => r.rawKey));
  return classifiedKeys.value.rest.filter(
    (entry) =>
      !shownKeys.has(entry.key) &&
      entry.key !== 'diagnosis' &&
      entry.key !== 'diff_preview' &&
      entry.key !== 'items' &&
      entry.key !== 'prompt',
  );
});

const diffLines = computed(() => {
  const raw =
    props.detail?.diffPreview?.trim() ||
    (typeof contextObject.value.diff_preview === 'string' ? contextObject.value.diff_preview.trim() : '');
  if (!raw || raw === diagnosisText.value) return [];
  return raw
    .split('\n')
    .slice(0, 60)
    .map((text) => {
      let kind: 'add' | 'del' | 'hunk' | 'plain' = 'plain';
      if (text.startsWith('+') && !text.startsWith('+++')) kind = 'add';
      else if (text.startsWith('-') && !text.startsWith('---')) kind = 'del';
      else if (text.startsWith('@@')) kind = 'hunk';
      return { text, kind };
    });
});

const riskText = computed(() => {
  const risk = props.item?.risk_level;
  return risk ? t(`shell.approvalEvidence.risk${risk[0].toUpperCase()}${risk.slice(1)}`) : '—';
});

function riskOn(level: RiskLevelKey): boolean {
  const order: RiskLevelKey[] = ['low', 'medium', 'high'];
  const current = props.item?.risk_level;
  if (!current) return false;
  return order.indexOf(level) <= order.indexOf(current);
}

function fmtTime(iso: string): string {
  if (!iso) return '—';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString();
}

const queuedFor = computed(() => {
  const iso = props.item?.created_at;
  if (!iso) return '—';
  const start = new Date(iso).getTime();
  if (Number.isNaN(start)) return '—';
  const minutes = Math.max(0, Math.round((Date.now() - start) / 60000));
  if (minutes < 60) return t('shell.approvalEvidence.durationMinutes', { n: minutes });
  const hours = Math.round(minutes / 60);
  if (hours < 48) return t('shell.approvalEvidence.durationHours', { n: hours });
  return t('shell.approvalEvidence.durationDays', { n: Math.round(hours / 24) });
});

const backlog = computed(() => props.backlog ?? 0);
</script>

<style scoped lang="sass">
.evidence-rail
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-4)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-panel), var(--nt-data-bg)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)
  color: var(--nt-text-1)
  min-height: 360px
  height: 100%

.evidence-rail__head
  display: flex
  flex-wrap: wrap
  align-items: flex-start
  justify-content: space-between
  gap: var(--nt-space-3)
  padding-bottom: var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)

.evidence-rail__head-main
  display: flex
  flex: 1 1 280px
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 0

.evidence-rail__kicker
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)

.evidence-rail__kind
  display: inline-flex
  align-items: center
  height: 22px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-accent-soft)
  border: 1px solid var(--nt-accent-border)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  line-height: 1

.evidence-rail__backlog
  display: inline-flex
  align-items: center
  height: 22px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1

.evidence-rail__id-chip
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  max-width: 220px
  height: 22px
  padding: 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  cursor: pointer
  transition: color var(--nt-transition), border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    color: var(--nt-text-1)
    border-color: var(--nt-border-1)
    background: var(--nt-tile-bg)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.evidence-rail__id-text
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.evidence-rail__id-state
  flex: none
  font-size: var(--nt-fs-micro)
  opacity: 0.8

.evidence-rail__title
  margin: 0
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35
  color: var(--nt-text-0)
  word-break: break-word

.evidence-rail__risk
  display: inline-flex
  flex: none
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)

  &[data-risk='high']
    border-color: color-mix(in srgb, var(--nt-danger) 36%, transparent)
    background: color-mix(in srgb, var(--nt-danger) 8%, transparent)

  &[data-risk='medium']
    border-color: color-mix(in srgb, var(--nt-warn) 36%, transparent)
    background: color-mix(in srgb, var(--nt-warn) 8%, transparent)

  &[data-risk='low']
    border-color: color-mix(in srgb, var(--nt-success) 34%, transparent)
    background: color-mix(in srgb, var(--nt-success) 8%, transparent)

.evidence-rail__risk-label
  color: var(--nt-text-2)
  white-space: nowrap

.risk-meter
  display: inline-flex
  gap: var(--nt-space-1)

.risk-meter__tick
  width: 18px
  height: 6px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-bg-3)

.risk-meter__tick--on
  background: var(--nt-warn)

.risk-meter[data-risk='high'] .risk-meter__tick--on
  background: var(--nt-danger)

.risk-meter[data-risk='medium'] .risk-meter__tick--on
  background: var(--nt-warn)

.risk-meter[data-risk='low'] .risk-meter__tick--on
  background: var(--nt-success)

.risk-meter__text
  font-weight: 600
  white-space: nowrap

.risk-meter__text[data-risk='high']
  color: var(--nt-danger)

.risk-meter__text[data-risk='medium']
  color: var(--nt-warn)

.risk-meter__text[data-risk='low']
  color: var(--nt-success)

// 1. 问题诊断主卡
.evidence-rail__diagnosis
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  border-left: 3px solid var(--nt-accent)
  background: var(--nt-tile-bg)

  &[data-risk='high']
    border-left-color: var(--nt-danger)
    background: color-mix(in srgb, var(--nt-danger) 6%, var(--nt-tile-bg))

  &[data-risk='medium']
    border-left-color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 6%, var(--nt-tile-bg))

  &[data-risk='low']
    border-left-color: var(--nt-success)

.evidence-rail__diagnosis-head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.evidence-rail__diagnosis-title
  font-size: var(--nt-fs-caption)
  font-weight: 600
  color: var(--nt-text-2)

.evidence-rail__diagnosis-loading
  font-size: var(--nt-fs-micro)
  color: var(--nt-accent)

.evidence-rail__diagnosis-body
  margin: 0
  max-width: 72ch
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  line-height: 1.6
  white-space: pre-wrap
  word-break: break-word

.evidence-rail__diagnosis-empty
  margin: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.evidence-rail__sub-label
  display: block
  margin-bottom: var(--nt-space-1)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  color: var(--nt-text-2)

.evidence-rail__error-box
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  border: 1px solid color-mix(in srgb, var(--nt-danger) 36%, transparent)
  background: color-mix(in srgb, var(--nt-danger) 10%, transparent)

.evidence-rail__error-pre
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  white-space: pre-wrap
  word-break: break-word

.evidence-rail__prompt-box
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.evidence-rail__prompt-body
  margin: 0
  max-width: 72ch
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.55
  white-space: pre-wrap
  word-break: break-word

.evidence-rail__schedule-box
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.evidence-rail__schedule-list
  margin: 0
  padding: 0
  list-style: none
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.evidence-rail__schedule-row
  display: flex
  flex-wrap: wrap
  align-items: baseline
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset, var(--nt-bg-2))
  border: 1px solid var(--nt-border-0)

.evidence-rail__schedule-title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)

.evidence-rail__schedule-time
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)

.evidence-rail__schedule-note
  flex-basis: 100%
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)

// 仅巡检诊断提醒条
.evidence-rail__advisory
  display: flex
  flex-wrap: wrap
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent)
  background: color-mix(in srgb, var(--nt-warn) 9%, transparent)

.evidence-rail__advisory-copy
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0
  flex: 1 1 280px

.evidence-rail__advisory-title
  color: var(--nt-warn)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.evidence-rail__advisory-body
  margin: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.45

.evidence-rail__target-btn
  flex: none
  height: 30px
  padding: 0 var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  border: 1px solid var(--button-primary-border)
  background: var(--button-primary-bg)
  color: var(--button-primary-text)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  white-space: nowrap
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition)

  &:hover
    background: var(--button-primary-hover)
    border-color: var(--button-primary-border-hover)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.evidence-rail__target-link
  padding: 0
  border: 0
  background: transparent
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  white-space: nowrap
  cursor: pointer

  &:hover
    text-decoration: underline

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

// 2. 影响面与自动校验双栏
.evidence-rail__overview
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3)

.evidence-rail__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 0

.evidence-rail__card
  padding: var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)

.evidence-rail__section--context
  flex: 1 1 auto
  gap: var(--nt-space-2)

.evidence-rail__section-head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.evidence-rail__h3
  margin: 0
  font-size: var(--nt-fs-caption)
  font-weight: 600
  letter-spacing: 0.03em
  color: var(--nt-text-2)
  line-height: 1.3

.evidence-rail__count
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)

.evidence-rail__dl
  margin: 0
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.evidence-rail__row
  display: flex
  align-items: baseline
  justify-content: space-between
  gap: var(--nt-space-3)
  font-size: var(--nt-fs-body)

.evidence-rail__row dt
  flex: none
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.evidence-rail__row dd
  margin: 0
  color: var(--nt-text-0)
  text-align: right
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
  min-width: 0

.evidence-rail__row dd[data-tone='muted']
  color: var(--nt-text-3)

.evidence-rail__row dd[data-tone='positive']
  color: var(--nt-success)

.evidence-rail__row dd[data-tone='warn']
  color: var(--nt-warn)

.evidence-rail__row dd[data-tone='negative']
  color: var(--nt-danger)

// 3. 拟变更内容预览
.evidence-rail__diff
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.evidence-rail__diff-box
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset, var(--nt-bg-2))
  font-size: var(--nt-fs-caption)
  line-height: 1.55
  max-height: 220px
  overflow: auto

.evidence-rail__diff-line
  white-space: pre-wrap
  word-break: break-word
  padding: 0 var(--nt-space-1)
  border-radius: var(--nt-radius-s)

  &[data-diff='add']
    color: var(--nt-success)
    background: color-mix(in srgb, var(--nt-success) 10%, transparent)

  &[data-diff='del']
    color: var(--nt-danger)
    background: color-mix(in srgb, var(--nt-danger) 10%, transparent)

  &[data-diff='hunk']
    color: var(--nt-accent)

// 4. 业务上下文与折叠技术参数
.evidence-rail__kv-grid
  margin: 0
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(210px, 1fr))
  gap: var(--nt-space-2)

.evidence-rail__kv-item
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  background: var(--nt-tile-bg)

  dt
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
    line-height: 1.3
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  dd
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-body)
    font-weight: 500
    line-height: 1.4
    word-break: break-word

  dd[data-tone='muted']
    color: var(--nt-text-3)
    font-weight: 400

  dd[data-tone='positive']
    color: var(--nt-success)

  dd[data-tone='warn']
    color: var(--nt-warn)

  dd[data-tone='negative']
    color: var(--nt-danger)

.evidence-rail__raw-details
  margin-top: var(--nt-space-1)

.evidence-rail__raw-summary
  display: inline-flex
  align-items: center
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  cursor: pointer
  user-select: none

  &:hover
    color: var(--nt-text-1)

.evidence-rail__raw-grid
  margin: var(--nt-space-2) 0 0
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr))
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  border: 1px dashed var(--nt-border-1)
  background: var(--nt-data-inset, var(--nt-bg-2))

.evidence-rail__raw-item
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 0

  dt
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

  dd
    margin: 0
    font-size: var(--nt-fs-caption)
    color: var(--nt-text-2)
    overflow: hidden
    text-overflow: ellipsis
    white-space: nowrap

.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums

.evidence-rail__raw
  margin: 0
  padding: var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset, var(--nt-bg-2))
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.5
  white-space: pre-wrap
  word-break: break-all
  max-height: 220px
  overflow: auto

.evidence-rail__muted
  margin: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.evidence-rail__foot
  display: grid
  grid-template-columns: repeat(4, minmax(0, 1fr))
  gap: var(--nt-space-3)
  margin-top: auto
  padding-top: var(--nt-space-3)
  border-top: 1px solid var(--nt-border-1)

.evidence-rail__meta-cell
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.evidence-rail__foot-label
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)
  line-height: 1.25

.evidence-rail__foot-val
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-1)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.evidence-rail__empty
  margin: auto
  display: flex
  flex-direction: column
  align-items: center
  gap: var(--nt-space-3)
  max-width: 280px
  text-align: center
  color: var(--nt-text-2)

  p
    margin: 0
    font-size: var(--nt-fs-body)
    line-height: 1.5

.evidence-rail__empty-mark
  font-size: 36px
  line-height: 1
  color: var(--nt-accent)
  opacity: 0.45

@media (max-width: 799px)
  .evidence-rail__overview
    grid-template-columns: minmax(0, 1fr)

  .evidence-rail__foot
    grid-template-columns: repeat(2, minmax(0, 1fr))

@media (max-width: 559px)
  .evidence-rail
    padding: var(--nt-space-3)

  .evidence-rail__foot
    grid-template-columns: minmax(0, 1fr)
</style>
