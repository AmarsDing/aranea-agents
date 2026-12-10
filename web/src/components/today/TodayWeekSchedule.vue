<template>
  <!--
    工作台 · 一周日程（替换原「最新邮件」面板）：
      顶栏：日程 + < 12月9日 >（切周/回今天）+ 快速新建 + 前往完整日程页
      周条：日 一 二 三 四 五 六，数字日期 + 农历（今日标「今」并高亮），有日程的日期带圆点
      下栏：所选日期的日程列表（支持勾选完成、右键操作）或简洁空态「暂无日程」
  -->
  <section class="today-week">
    <header class="today-panel__head today-week__head">
      <div class="today-week__nav">
        <h2 class="today-panel__title">{{ t('today.weekSchedule.title') }}</h2>
        <div class="today-week__pager">
          <q-btn
            flat
            dense
            round
            size="xs"
            icon="chevron_left"
            :aria-label="t('today.weekSchedule.prevWeek')"
            @click="shiftWeek(-7)"
          >
            <q-tooltip>{{ t('today.weekSchedule.prevWeek') }}</q-tooltip>
          </q-btn>
          <button
            type="button"
            class="today-week__date-btn today-mono"
            :title="t('today.weekSchedule.backToday')"
            @click="goToday"
          >
            {{ selectedDateLabel }}
          </button>
          <q-btn
            flat
            dense
            round
            size="xs"
            icon="chevron_right"
            :aria-label="t('today.weekSchedule.nextWeek')"
            @click="shiftWeek(7)"
          >
            <q-tooltip>{{ t('today.weekSchedule.nextWeek') }}</q-tooltip>
          </q-btn>
        </div>
      </div>

      <span class="today-panel__acts">
        <q-btn
          v-if="canSchedule"
          flat
          dense
          round
          size="sm"
          icon="add"
          :aria-label="t('today.weekSchedule.addEvent')"
          @click="openQuickAdd(selectedKey)"
        >
          <q-tooltip>{{ t('today.weekSchedule.addEvent') }}</q-tooltip>
        </q-btn>
        <router-link class="today-week__more" to="/schedule" :aria-label="t('today.weekSchedule.openAll')">
          <q-icon name="chevron_right" size="18px" />
          <q-tooltip>{{ t('today.weekSchedule.openAll') }}</q-tooltip>
        </router-link>
      </span>
    </header>

    <!-- 一周日期条（周日 → 周六） -->
    <div class="today-week__strip" role="tablist" :aria-label="t('today.weekSchedule.weekStrip')">
      <button
        v-for="day in weekDays"
        :key="day.key"
        type="button"
        role="tab"
        class="today-week__day"
        :class="{
          'today-week__day--today': day.isToday,
          'today-week__day--selected': day.key === selectedKey,
        }"
        :aria-selected="day.key === selectedKey"
        @click="selectedKey = day.key"
        @contextmenu.prevent.stop="emit('dayContextmenu', $event, day.key)"
      >
        <span class="today-week__wd">{{ day.weekday }}</span>
        <span class="today-week__num today-mono">{{ day.dayNum }}</span>
        <span class="today-week__lunar">{{ day.isToday ? t('today.weekSchedule.todayShort') : day.lunar }}</span>
        <span v-if="day.eventCount > 0" class="today-week__dot" aria-hidden="true" />
      </button>
    </div>

    <!-- 内联快速新建日程 -->
    <form v-if="adding" class="today-week__add" @submit.prevent="submitQuickAdd">
      <input
        ref="addInputEl"
        v-model="addForm.title"
        class="today-week__add-input"
        type="text"
        maxlength="120"
        :placeholder="t('today.weekSchedule.addPlaceholder')"
        @keydown.esc.stop="adding = false"
      />
      <div class="today-week__add-row">
        <input v-model="addForm.startTime" class="today-week__add-time today-mono" type="time" />
        <span class="today-week__add-sep">-</span>
        <input v-model="addForm.endTime" class="today-week__add-time today-mono" type="time" />
        <span class="today-week__add-spacer" />
        <q-btn flat dense no-caps size="sm" :label="t('common.cancel')" @click="adding = false" />
        <q-btn
          unelevated
          dense
          no-caps
          size="sm"
          color="primary"
          text-color="dark"
          type="submit"
          :loading="addBusy"
          :disable="!addForm.title.trim()"
          :label="t('today.weekSchedule.saveEvent')"
        />
      </div>
    </form>

    <!-- 所选日期的日程列表 -->
    <div class="today-week__body">
      <p v-if="status === 'denied'" class="today-note">{{ t('today.timeline.denied') }}</p>
      <p v-else-if="status === 'error'" class="today-note today-note--danger" role="alert">
        {{ t('today.weekSchedule.failed') }}
      </p>
      <div v-else-if="status === 'ok' && selectedEvents.length === 0" class="today-week__empty">
        <q-icon name="event_available" size="28px" class="today-week__empty-icon" aria-hidden="true" />
        <span class="today-week__empty-text">{{ t('today.weekSchedule.empty') }}</span>
        <button
          v-if="canSchedule && !adding"
          type="button"
          class="today-link"
          @click="openQuickAdd(selectedKey)"
        >
          + {{ t('today.weekSchedule.addEvent') }}
        </button>
      </div>
      <ul v-else class="today-week__list">
        <li
          v-for="ev in selectedEvents"
          :key="ev.id"
          class="today-week__item"
          :class="{ 'today-week__item--done': ev.status === 'done' }"
          @contextmenu.prevent.stop="emit('eventContextmenu', $event, ev)"
        >
          <q-checkbox
            :model-value="ev.status === 'done'"
            dense
            size="xs"
            class="today-week__check"
            :disable="busyEventId === ev.id"
            :aria-label="ev.title"
            @update:model-value="toggleDone(ev)"
          />
          <button type="button" class="today-week__item-main" @click="openInSchedule(ev)">
            <span class="today-week__time today-mono">{{ formatTime(ev) }}</span>
            <span class="today-week__title">{{ ev.title }}</span>
            <span v-if="ev.location" class="today-week__loc">{{ ev.location }}</span>
          </button>
        </li>
      </ul>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { createEvent, listEventsRange, setEventStatus } from '../../features/office/api';
import type { OfficeEventRow } from '../../features/office/types';
import { bucketByDay, dayKey, parseDayKey, sortDay } from '../../features/schedule/model';
import { clock } from '../../features/today/logic';
import type { BlockStatus } from '../../features/today/useTodaySide';
import { useNavStore } from '../../stores/nav';
import { parseKratosApiError } from '../../utils/kratosError';

const props = defineProps<{
  now: Date;
}>();

const emit = defineEmits<{
  dayContextmenu: [event: MouseEvent, dateKey: string];
  eventContextmenu: [event: MouseEvent, item: OfficeEventRow];
  say: [text: string, error?: boolean];
}>();

const { t } = useI18n();
const router = useRouter();
const nav = useNavStore();

const canSchedule = computed(
  () => nav.permissions.includes('*') || nav.permissions.includes('office.schedule'),
);

const todayKey = computed(() => dayKey(props.now));
const selectedKey = ref(dayKey(new Date()));
const events = ref<OfficeEventRow[]>([]);
const status = ref<BlockStatus>('loading');
const busyEventId = ref('');

// 内联新建日程
const adding = ref(false);
const addBusy = ref(false);
const addInputEl = ref<HTMLInputElement | null>(null);
const addForm = reactive({ title: '', startTime: '09:00', endTime: '10:00' });

const WEEKDAYS_ZH = ['日', '一', '二', '三', '四', '五', '六'];
const LUNAR_DAYS = [
  '',
  '初一', '初二', '初三', '初四', '初五', '初六', '初七', '初八', '初九', '初十',
  '十一', '十二', '十三', '十四', '十五', '十六', '十七', '十八', '十九', '二十',
  '廿一', '廿二', '廿三', '廿四', '廿五', '廿六', '廿七', '廿八', '廿九', '三十',
];

let lunarFmt: Intl.DateTimeFormat | null = null;
try {
  lunarFmt = new Intl.DateTimeFormat('zh-CN-u-ca-chinese', { day: 'numeric', month: 'short' });
} catch {
  lunarFmt = null;
}

function lunarLabel(d: Date): string {
  if (!lunarFmt) return '';
  try {
    const parts = lunarFmt.formatToParts(d);
    const dayPart = parts.find((p) => p.type === 'day')?.value ?? '';
    const n = Number(dayPart);
    if (n === 1) {
      const mPart = parts.find((p) => p.type === 'month')?.value ?? '';
      return mPart || '初一';
    }
    return LUNAR_DAYS[n] || dayPart;
  } catch {
    return '';
  }
}

/** 周日作为一周起点（与参考图一致：日 一 二 三 四 五 六）。 */
const weekStart = computed(() => {
  const cur = parseDayKey(selectedKey.value);
  return new Date(cur.getFullYear(), cur.getMonth(), cur.getDate() - cur.getDay());
});

const weekEnd = computed(() => {
  const s = weekStart.value;
  return new Date(s.getFullYear(), s.getMonth(), s.getDate() + 7);
});

const eventsByDay = computed(() =>
  bucketByDay(events.value, (ev) => [ev.start_at, ev.end_at || ev.start_at]),
);

const weekDays = computed(() => {
  const s = weekStart.value;
  const out = [];
  for (let i = 0; i < 7; i += 1) {
    const d = new Date(s.getFullYear(), s.getMonth(), s.getDate() + i);
    const key = dayKey(d);
    out.push({
      key,
      weekday: WEEKDAYS_ZH[i],
      dayNum: String(d.getDate()).padStart(2, '0'),
      lunar: lunarLabel(d),
      isToday: key === todayKey.value,
      eventCount: eventsByDay.value.get(key)?.length ?? 0,
    });
  }
  return out;
});

const selectedDateLabel = computed(() => {
  const d = parseDayKey(selectedKey.value);
  return `${d.getMonth() + 1}月${d.getDate()}日`;
});

const selectedEvents = computed(() => sortDay(eventsByDay.value.get(selectedKey.value) ?? []));

async function loadWeek() {
  if (!canSchedule.value) {
    events.value = [];
    status.value = 'denied';
    return;
  }
  try {
    events.value = await listEventsRange(weekStart.value.toISOString(), weekEnd.value.toISOString());
    status.value = 'ok';
  } catch (err) {
    console.warn('[today] week schedule load failed', err);
    status.value = 'error';
  }
}

function shiftWeek(days: number) {
  const d = parseDayKey(selectedKey.value);
  d.setDate(d.getDate() + days);
  selectedKey.value = dayKey(d);
}

function goToday() {
  selectedKey.value = todayKey.value;
}

function formatTime(ev: OfficeEventRow): string {
  if (ev.all_day) return t('today.weekSchedule.allDay');
  return clock(ev.start_at);
}

async function toggleDone(ev: OfficeEventRow) {
  if (busyEventId.value) return;
  busyEventId.value = ev.id;
  try {
    const next = ev.status === 'done' ? 'todo' : 'done';
    const updated = await setEventStatus(ev, next);
    events.value = events.value.map((item) => (item.id === ev.id ? updated : item));
  } catch {
    emit('say', t('today.weekSchedule.updateFailed'), true);
  } finally {
    busyEventId.value = '';
  }
}

function openQuickAdd(dateKey: string) {
  selectedKey.value = dateKey;
  addForm.title = '';
  adding.value = true;
  void nextTick(() => addInputEl.value?.focus());
}

async function submitQuickAdd() {
  const title = addForm.title.trim();
  if (!title || addBusy.value) return;
  addBusy.value = true;
  try {
    const base = parseDayKey(selectedKey.value);
    const [sh, sm] = addForm.startTime.split(':').map(Number);
    const [eh, em] = addForm.endTime.split(':').map(Number);
    const start = new Date(base.getFullYear(), base.getMonth(), base.getDate(), sh || 9, sm || 0);
    const end = new Date(base.getFullYear(), base.getMonth(), base.getDate(), eh || 10, em || 0);
    if (end.getTime() <= start.getTime()) end.setTime(start.getTime() + 60 * 60_000);
    await createEvent({
      title,
      note: '',
      start_at: start.toISOString(),
      end_at: end.toISOString(),
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai',
      reminder_minutes: 15,
      kind: 'plan',
      status: 'todo',
    });
    adding.value = false;
    addForm.title = '';
    await loadWeek();
    emit('say', t('today.weekSchedule.created', { title }));
  } catch (err) {
    const msg = parseKratosApiError(err).message;
    emit('say', msg ? `${t('today.weekSchedule.createFailed')}：${msg}` : t('today.weekSchedule.createFailed'), true);
  } finally {
    addBusy.value = false;
  }
}

function openInSchedule(ev: OfficeEventRow) {
  void router.push({ path: '/schedule', query: { date: selectedKey.value, event: ev.id } });
}

watch(
  () => weekStart.value.getTime(),
  () => void loadWeek(),
);
onMounted(() => void loadWeek());

defineExpose({ openQuickAdd, refresh: loadWeek, toggleDone });
</script>
