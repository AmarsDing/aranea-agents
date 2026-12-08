<template>
  <form
    ref="formElement"
    class="sch-ed"
    novalidate
    :aria-label="heading"
    :aria-busy="busy"
    @submit.prevent="save"
    @keydown.esc.stop="onEscape"
  >
    <div class="sch-dp__head">
      <h2 class="sch-dp__title">{{ heading }}</h2>
      <span class="sch-sp" />
      <q-btn flat dense round icon="close" :disable="busy" :aria-label="t('schedulePage.close')" @click="emit('close')">
        <q-tooltip>{{ t('schedulePage.close') }}</q-tooltip>
      </q-btn>
    </div>

    <div class="sch-dp__body sch-ed__body">
      <q-banner v-if="error" rounded class="app-page-error-banner" role="alert">{{ error }}</q-banner>
      <fieldset class="sch-ed__fields" :disabled="busy" :inert="busy">
        <div class="sch-ed__row sch-ed__kind">
          <q-btn-toggle
            v-model="form.kind"
            spread
            dense
            no-caps
            unelevated
            toggle-color="primary"
            :options="kindOptions"
            :aria-label="t('schedulePage.fieldKind')"
          />
          <AppHintTip :text="form.kind === 'log' ? t('schedulePage.kindLogHint') : t('schedulePage.kindPlanHint')" />
        </div>

        <q-input
          v-model="form.title"
          name="title"
          outlined
          dense
          autofocus
          maxlength="300"
          autocomplete="off"
          :label="t('schedulePage.fieldTitle')"
          :error="invalidField === 'title'"
          :aria-invalid="invalidField === 'title'"
          hide-bottom-space
        />

        <div v-if="event?.recurrence_day" class="sch-ed__row">
          <span class="sch-ed__lab">{{ t('schedulePage.scope') }}</span>
          <q-btn-toggle
            v-model="scope"
            dense
            no-caps
            unelevated
            toggle-color="primary"
            :options="scopeOptions"
            :aria-label="t('schedulePage.scope')"
          />
        </div>

        <div class="sch-ed__grid">
          <q-select
            v-if="form.kind === 'plan'"
            v-model="form.status"
            outlined
            dense
            emit-value
            map-options
            :options="statusOptions"
            :label="t('schedulePage.fieldStatus')"
          />
          <q-select
            v-model="form.color"
            outlined
            dense
            emit-value
            map-options
            :options="colorOptions"
            :label="t('schedulePage.fieldColor')"
            :class="{ 'sch-ed__full': form.kind === 'log' }"
          >
            <template #prepend><span class="sch-ed__color" :class="`sch-c--${form.color || 'none'}`" /></template>
          </q-select>
        </div>

        <section class="sch-ed__section" :aria-label="t('schedulePage.timeSection')">
          <div class="sch-ed__section-head">
            <span>{{ t('schedulePage.timeSection') }}</span>
            <AppHintTip :text="t('schedulePage.timeHint', { zone: localTimezone })" />
            <span class="sch-sp" />
            <q-toggle v-model="form.allDay" dense :label="t('schedulePage.allDay')" @update:model-value="onAllDay" />
          </div>
          <div class="sch-ed__grid sch-num">
            <q-input
              v-model="form.date"
              name="date"
              outlined
              dense
              type="date"
              :label="t('schedulePage.startDate')"
              :error="invalidField === 'date'"
              hide-bottom-space
            />
            <q-input
              v-model="form.endDate"
              name="endDate"
              outlined
              dense
              type="date"
              :min="form.date"
              :label="t('schedulePage.endDate')"
              :error="invalidField === 'endDate'"
              hide-bottom-space
            />
            <template v-if="!form.allDay">
              <q-input
                v-model="form.start"
                name="start"
                outlined
                dense
                type="time"
                :label="t('schedulePage.fieldStart')"
                :error="invalidField === 'start'"
                hide-bottom-space
              />
              <q-input
                v-model="form.end"
                name="end"
                outlined
                dense
                type="time"
                :label="t('schedulePage.fieldEnd')"
                :error="invalidField === 'end'"
                hide-bottom-space
              />
            </template>
          </div>
        </section>

        <section v-if="form.kind === 'plan'" class="sch-ed__section" :aria-label="t('schedulePage.repeatSection')">
          <div class="sch-ed__section-head">
            <span>{{ t('schedulePage.repeatSection') }}</span>
            <AppHintTip :text="t('schedulePage.reminderHint')" />
          </div>
          <div class="sch-ed__grid">
            <q-select
              v-if="!singleOccurrence"
              v-model="form.repeat"
              outlined
              dense
              emit-value
              map-options
              :options="repeatOptions"
              :label="t('schedulePage.fieldRepeat')"
            />
            <q-select
              v-model="form.reminder"
              outlined
              dense
              emit-value
              map-options
              :options="reminderOptions"
              :label="t('schedulePage.fieldReminder')"
              :class="{ 'sch-ed__full': singleOccurrence }"
            />
            <template v-if="!singleOccurrence && form.repeat && form.repeat !== 'CUSTOM'">
              <q-select
                v-model="form.repeatEnd"
                outlined
                dense
                emit-value
                map-options
                :options="repeatEndOptions"
                :label="t('schedulePage.repeatEnd')"
                :class="{ 'sch-ed__full': form.repeatEnd === 'never' }"
              />
              <q-input
                v-if="form.repeatEnd === 'until'"
                v-model="form.until"
                name="until"
                outlined
                dense
                type="date"
                :min="form.date"
                :label="t('schedulePage.repeatUntil')"
                :error="invalidField === 'until'"
                hide-bottom-space
              />
              <q-input
                v-if="form.repeatEnd === 'count'"
                v-model.number="form.count"
                name="count"
                outlined
                dense
                type="number"
                min="1"
                max="999"
                step="1"
                :label="t('schedulePage.repeatCount')"
                :error="invalidField === 'count'"
                hide-bottom-space
              />
            </template>
          </div>
        </section>

        <div v-if="form.kind === 'log' || form.status === 'done' || form.outcome" class="sch-ed__section">
          <div class="sch-ed__section-head">
            <span>{{ form.kind === 'log' ? t('schedulePage.fieldOutcomeLog') : t('schedulePage.outcomeLabel') }}</span>
            <AppHintTip :text="t('schedulePage.outcomePlaceholder')" />
          </div>
          <q-input
            v-model="form.outcome"
            outlined
            dense
            type="textarea"
            autogrow
            :label="form.kind === 'log' ? t('schedulePage.fieldOutcomeLog') : t('schedulePage.outcomeLabel')"
          />
        </div>

        <q-expansion-item
          v-model="detailsOpen"
          dense
          class="sch-ed__details"
          :label="t('schedulePage.moreDetails')"
          icon="notes"
        >
          <div class="sch-ed__fields sch-ed__details-body">
            <q-input
              v-model="form.note"
              outlined
              dense
              type="textarea"
              autogrow
              :label="form.kind === 'log' ? t('schedulePage.fieldNoteLog') : t('schedulePage.notesLabel')"
            />
            <q-input v-model="form.location" outlined dense :label="t('schedulePage.fieldLocation')">
              <template #prepend><q-icon name="place" size="16px" /></template>
            </q-input>
            <q-input
              v-model="form.url"
              name="url"
              outlined
              dense
              type="url"
              :label="t('schedulePage.fieldUrl')"
              :error="invalidField === 'url'"
              hide-bottom-space
            >
              <template #prepend><q-icon name="link" size="16px" /></template>
            </q-input>
            <div v-if="event?.task_ref" class="sch-ed__row">
              <span class="sch-ed__lab">{{ t('schedulePage.fieldLink') }}</span>
              <span class="sch-chip"
                ><q-icon name="link" size="16px" aria-hidden="true" />{{ event.task_title || event.task_ref }}</span
              >
            </div>
          </div>
        </q-expansion-item>
      </fieldset>
    </div>

    <div class="sch-dp__foot">
      <q-btn
        unelevated
        no-caps
        color="primary"
        type="submit"
        icon="check"
        :label="t('schedulePage.save')"
        :loading="saving || loadingSeries"
        :disable="deleting || loadingSeries"
      />
      <q-btn flat no-caps :label="t('schedulePage.cancel')" :disable="busy" @click="emit('close')" />
      <span class="sch-sp" />
      <q-btn
        v-if="event"
        flat
        round
        color="negative"
        icon="delete_outline"
        :aria-label="t('schedulePage.delete')"
        :loading="deleting"
        :disable="saving || loadingSeries"
        @click="remove"
      >
        <q-tooltip>{{ t('schedulePage.delete') }}</q-tooltip>
      </q-btn>
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { AxiosError } from 'axios';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import { confirm } from '../../../composables/useAppConfirm';
import { createEvent, deleteEvent, getEvent, updateEvent } from '../../office/api';
import { prompt } from '../../../composables/useAppPrompt';
import type { OfficeEventKind, OfficeEventRow, OfficeEventStatus } from '../../office/types';
import {
  buildRRule,
  dayKey,
  endOffsetDays,
  hm,
  parseRepeat,
  parseDayKey,
  rangeFromForm,
  safeEventUrl,
  shiftedSeriesRange,
  type RepeatEnd,
  type RepeatFreq,
} from '../model';

const EVENT_COLORS = ['', 'work', 'meeting', 'personal', 'focus', 'travel'] as const;
const props = defineProps<{
  event: OfficeEventRow | null;
  prefill?: Partial<OfficeEventRow> | null;
  day: string;
  kind: OfficeEventKind;
  time?: string;
}>();
const emit = defineEmits<{ close: []; saved: [] }>();
const { t } = useI18n();
const localTimezone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai';
const REMINDERS = [0, 15, 30, 60, 1440];

function initialForm() {
  const ev = props.event;
  const src = ev ?? props.prefill ?? null;
  const start = src?.start_at ? new Date(src.start_at) : new Date(`${props.day}T${props.time || '09:00'}`);
  const end = src?.end_at ? new Date(src.end_at) : new Date(start.getTime() + 3_600_000);
  const rp = parseRepeat(ev?.rrule || '');
  const custom = !!ev?.rrule && buildRRule(rp.freq, rp.end, start.getDay()) !== ev.rrule;
  const kind = src?.kind ?? props.kind;
  return {
    kind,
    status: (ev?.status ?? (kind === 'log' ? 'done' : 'todo')) as OfficeEventStatus,
    title: src?.title ?? '',
    date: dayKey(start),
    endDate: dayKey(src?.all_day ? new Date(end.getTime() - 1) : end),
    start: hm(start.toISOString()),
    end: hm(end.toISOString()),
    allDay: src?.all_day ?? false,
    reminder: src?.reminder_minutes ?? 15,
    note: src?.note ?? '',
    outcome: ev?.outcome ?? '',
    location: src?.location ?? '',
    url: src?.url ?? '',
    color: src?.color ?? '',
    repeat: (custom ? 'CUSTOM' : rp.freq) as RepeatFreq | 'CUSTOM',
    repeatEnd: rp.end.kind,
    until: rp.end.kind === 'until' ? rp.end.day : '',
    count: rp.end.kind === 'count' ? rp.end.n : 10,
  };
}

const form = ref(initialForm());
const initialSnapshot = ref(JSON.stringify(form.value));
const formElement = ref<HTMLFormElement | null>(null);
const saving = ref(false);
const deleting = ref(false);
const loadingSeries = ref(false);
const rootSeries = ref<OfficeEventRow | null>(null);
const busy = computed(() => saving.value || deleting.value || loadingSeries.value);
const error = ref('');
const invalidField = ref('');
const scope = ref<'one' | 'all'>('one');
const singleOccurrence = computed(() => !!props.event?.recurrence_day && scope.value === 'one');
const originalRule = computed(() =>
  props.event?.series_id && scope.value === 'all' ? rootSeries.value?.rrule || '' : props.event?.rrule || '',
);

// 分离实例没有 RRULE；整系列编辑必须先加载根规则，不能用 child 的空规则覆盖系列。
watch(
  scope,
  async (value, _previous, onCleanup) => {
    const rootID = props.event?.series_id;
    if (!rootID) return;
    rootSeries.value = null;
    loadingSeries.value = value === 'all';
    if (value !== 'all') return;
    let active = true;
    onCleanup(() => {
      active = false;
    });
    error.value = '';
    try {
      const series = await getEvent(rootID);
      if (!active) return;
      rootSeries.value = series;
      const wasDirty = dirty.value;
      const rp = parseRepeat(series.rrule);
      const seriesStart = new Date(series.start_at);
      const isCustom = !!series.rrule && buildRRule(rp.freq, rp.end, seriesStart.getDay()) !== series.rrule;
      Object.assign(form.value, {
        repeat: (isCustom ? 'CUSTOM' : rp.freq) as RepeatFreq | 'CUSTOM',
        repeatEnd: rp.end.kind,
        until: rp.end.kind === 'until' ? rp.end.day : '',
        count: rp.end.kind === 'count' ? rp.end.n : 10,
      });
      if (!wasDirty) initialSnapshot.value = JSON.stringify(form.value);
    } catch (e) {
      if (!active) return;
      scope.value = 'one';
      error.value = e instanceof Error ? e.message : t('schedulePage.seriesLoadError');
    } finally {
      if (active) loadingSeries.value = false;
    }
  },
  { flush: 'sync' },
);
const detailsOpen = ref(
  !!(
    props.event?.note ||
    props.event?.location ||
    props.event?.url ||
    props.event?.task_ref ||
    props.prefill?.note ||
    props.prefill?.location ||
    props.prefill?.url
  ) || props.kind === 'log',
);
const dirty = computed(() => JSON.stringify(form.value) !== initialSnapshot.value);
let confirmingClose = false;

async function canClose(): Promise<boolean> {
  if (busy.value || confirmingClose) return false;
  if (!dirty.value) return true;
  confirmingClose = true;
  try {
    return await confirm({
      title: t('schedulePage.discardTitle'),
      message: t('schedulePage.discardBody'),
      confirmLabel: t('schedulePage.discard'),
      cancelLabel: t('schedulePage.keepEditing'),
      tone: 'danger',
    });
  } finally {
    confirmingClose = false;
  }
}
defineExpose({ canClose });

function onEscape(e: KeyboardEvent) {
  if (busy.value || document.querySelector('.q-menu, .q-dialog')) return;
  e.preventDefault();
  emit('close');
}
function beforeUnload(e: BeforeUnloadEvent) {
  if (!dirty.value && !busy.value) return;
  e.preventDefault();
  e.returnValue = '';
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload));
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload));

watch(
  () => form.value.date,
  (date, previous) => {
    if (!validDay(date) || !validDay(previous) || !validDay(form.value.endDate)) return;
    const offset = endOffsetDays(`${previous}T00:00`, `${form.value.endDate}T00:00`);
    const end = parseDayKey(date);
    end.setDate(end.getDate() + offset);
    form.value.endDate = dayKey(end);
  },
);

const repeatOptions = computed(() => [
  ...(['', 'DAILY', 'WEEKDAYS', 'WEEKLY', 'MONTHLY', 'YEARLY'] as const).map((f) => ({
    value: f,
    label: t(`schedulePage.repeat.${f || 'none'}`),
  })),
  ...(originalRule.value ? [{ value: 'CUSTOM', label: t('schedulePage.customRepeat') }] : []),
]);
const repeatEndOptions = computed(() =>
  (['never', 'until', 'count'] as const).map((k) => ({ value: k, label: t(`schedulePage.repeatEndKind.${k}`) })),
);
const scopeOptions = computed(() => [
  { value: 'one', label: t('schedulePage.scopeOne') },
  { value: 'all', label: t('schedulePage.scopeAll') },
]);
const kindOptions = computed(() => [
  { value: 'plan', label: t('schedulePage.kindPlan') },
  { value: 'log', label: t('schedulePage.kindLog') },
]);
const statusOptions = computed(() =>
  (['todo', 'doing', 'done', 'cancelled'] as const).map((s) => ({ value: s, label: t(`schedulePage.status.${s}`) })),
);
const colorOptions = computed(() =>
  EVENT_COLORS.map((c) => ({ value: c, label: t(`schedulePage.color.${c || 'none'}`) })),
);
const heading = computed(() =>
  props.event
    ? t(form.value.kind === 'log' ? 'schedulePage.editLog' : 'schedulePage.editPlan')
    : t(form.value.kind === 'log' ? 'schedulePage.newLog' : 'schedulePage.newPlan'),
);

function rruleOf(f: typeof form.value): string {
  if (f.kind !== 'plan' || singleOccurrence.value) return '';
  if (f.repeat === 'CUSTOM') return originalRule.value;
  const end: RepeatEnd =
    f.repeatEnd === 'until'
      ? { kind: 'until', day: f.until }
      : f.repeatEnd === 'count'
        ? { kind: 'count', n: Number(f.count) }
        : { kind: 'never' };
  return buildRRule(f.repeat, end, parseDayKey(f.date).getDay());
}
function reminderText(n: number): string {
  if (n >= 1440 && n % 1440 === 0) return t('schedulePage.days', { n: n / 1440 });
  if (n >= 60 && n % 60 === 0) return t('schedulePage.hours', { n: n / 60 });
  return t('schedulePage.minutes', { n });
}
const reminderOptions = computed(() => {
  const values = REMINDERS.includes(form.value.reminder)
    ? REMINDERS
    : [...REMINDERS, form.value.reminder].sort((a, b) => a - b);
  return values.map((n) => ({
    value: n,
    label: n ? t('schedulePage.reminderOpt', { v: reminderText(n) }) : t('schedulePage.reminderNone'),
  }));
});

function onAllDay(on: boolean) {
  if (!on && form.value.start === form.value.end) Object.assign(form.value, { start: '09:00', end: '10:00' });
}
function validDay(value: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(value) && dayKey(parseDayKey(value)) === value;
}
async function invalidate(field: string, key: string) {
  invalidField.value = field;
  error.value = t(`schedulePage.${key}`);
  if (field === 'url') detailsOpen.value = true;
  await nextTick();
  formElement.value?.querySelector<HTMLInputElement>(`[name="${field}"]`)?.focus();
}

async function save() {
  if (busy.value) return;
  if (props.event?.series_id && scope.value === 'all' && !rootSeries.value) {
    error.value = t('schedulePage.seriesLoadError');
    return;
  }
  const f = form.value;
  invalidField.value = '';
  error.value = '';
  if (!f.title.trim()) return invalidate('title', 'requiredTitle');
  if (!validDay(f.date)) return invalidate('date', 'invalidTime');
  if (!validDay(f.endDate) || f.endDate < f.date) return invalidate('endDate', 'invalidTime');
  if (!f.allDay && !/^([01]\d|2[0-3]):[0-5]\d$/.test(f.start)) return invalidate('start', 'invalidTime');
  if (!f.allDay && (!/^([01]\d|2[0-3]):[0-5]\d$/.test(f.end) || (f.endDate === f.date && f.end <= f.start)))
    return invalidate('end', 'invalidTime');
  if (f.kind === 'plan' && !singleOccurrence.value && f.repeat && f.repeat !== 'CUSTOM') {
    if (f.repeatEnd === 'until' && (!validDay(f.until) || f.until < f.date))
      return invalidate('until', 'invalidRepeatUntil');
    if (f.repeatEnd === 'count' && (!Number.isInteger(Number(f.count)) || Number(f.count) < 1 || Number(f.count) > 999))
      return invalidate('count', 'invalidRepeatCount');
  }
  if (f.url.trim() && !safeEventUrl(f.url)) return invalidate('url', 'invalidUrl');
  const offset = endOffsetDays(`${f.date}T00:00`, `${f.endDate}T00:00`);
  const range = rangeFromForm({ ...f, endOffset: offset + (f.allDay ? 1 : 0) });
  if (!range) return invalidate('end', 'invalidTime');
  saving.value = true;
  const input = {
    title: f.title.trim(),
    note: f.note,
    start_at: range[0],
    end_at: range[1],
    timezone: (scope.value === 'all' ? rootSeries.value?.timezone : '') || props.event?.timezone || localTimezone,
    reminder_minutes: f.kind === 'log' ? 0 : f.reminder,
    kind: f.kind,
    status: f.kind === 'log' ? ('done' as const) : f.status,
    all_day: f.allDay,
    outcome: f.outcome,
    location: f.location.trim(),
    url: f.url.trim(),
    color: f.color,
    rrule: rruleOf(f),
  };
  try {
    const ev = props.event;
    if (ev?.recurrence_day && scope.value === 'one') {
      await updateEvent(ev.series_id || ev.id, { ...input, recurrence_day: ev.recurrence_day });
    } else if (ev?.recurrence_day) {
      const rootID = ev.series_id || ev.id;
      const series = rootSeries.value || (await getEvent(rootID));
      const shifted = shiftedSeriesRange(series, ev.start_at, range, f.allDay);
      let startISO: string;
      let endISO: string;
      if (shifted) {
        [startISO, endISO] = shifted;
      } else {
        const delta = Date.parse(range[0]) - Date.parse(ev.start_at);
        const start = new Date(Date.parse(series.start_at) + delta);
        const end = new Date(start.getTime() + (Date.parse(range[1]) - Date.parse(range[0])));
        startISO = start.toISOString();
        endISO = end.toISOString();
      }
      await updateEvent(rootID, { ...input, start_at: startISO, end_at: endISO });
    } else if (ev) await updateEvent(ev.series_id || ev.id, input);
    else await createEvent(input);
    emit('saved');
  } catch (e) {
    error.value =
      e instanceof AxiosError && e.response?.status === 409
        ? t('schedulePage.conflictError')
        : e instanceof Error
          ? e.message
          : String(e);
    formElement.value?.querySelector('.sch-ed__body')?.scrollTo({ top: 0 });
  } finally {
    saving.value = false;
  }
}

async function remove() {
  const ev = props.event;
  if (!ev || busy.value) return;
  deleting.value = true;
  error.value = '';
  try {
    if (ev.recurrence_day) {
      const which = await prompt({
        title: t('schedulePage.deleteConfirmTitle'),
        message: t('schedulePage.deleteRecurBody', { title: ev.title }),
        type: 'radio',
        items: scopeOptions.value,
        tone: 'danger',
        confirmLabel: t('schedulePage.delete'),
      });
      if (!which) return;
      const rootID = ev.series_id || ev.id;
      if (which === 'one') await deleteEvent(rootID, ev.recurrence_day);
      else await deleteEvent(rootID);
    } else {
      const ok = await confirm({
        title: t('schedulePage.deleteConfirmTitle'),
        message: t('schedulePage.deleteConfirmBody', { title: ev.title }),
        tone: 'danger',
      });
      if (!ok) return;
      await deleteEvent(ev.series_id || ev.id);
    }
    emit('saved');
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    deleting.value = false;
  }
}
</script>
