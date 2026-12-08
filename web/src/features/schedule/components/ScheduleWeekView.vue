<template>
  <!-- 周视图：上面全天行，下面 24 小时时间轴；点空白时段新建，拖动改期（2026-11-20 补，对照 Google / Outlook / 飞书） -->
  <div class="sch-wv" :style="{ '--sch-days': String(count ?? 7) }">
    <div class="sch-wv__head">
      <span class="sch-wv__gut" />
      <button
        v-for="d in days"
        :key="d.key"
        type="button"
        class="sch-wv__dh"
        :class="{ 'sch-wv__dh--today': d.isToday, 'sch-wv__dh--sel': d.key === selectedDay }"
        :aria-pressed="d.key === selectedDay"
        @click="emit('select', d.key)"
        @contextmenu.prevent.stop="emit('contextMenu', $event, { kind: 'day', day: d.key })"
      >
        <span>{{ t(`schedulePage.weekdays.${d.wd}`) }}</span>
        <b class="sch-num">{{ d.date }}</b>
        <small v-if="d.lunar.text" class="sch-lunar" :class="{ 'sch-lunar--fest': d.lunar.festival }">{{
          d.lunar.text
        }}</small>
      </button>
    </div>

    <!-- 全天：全天的计划；拖到这里只改日期 -->
    <div class="sch-wv__allday">
      <span class="sch-wv__gut sch-hint">{{ t('schedulePage.allDay') }}</span>
      <div
        v-for="d in days"
        :key="d.key"
        class="sch-wv__adc"
        :class="{ 'sch-wv__drop': dropKey === `all|${d.key}` }"
        @dragover.prevent="dropKey = `all|${d.key}`"
        @dragleave.self="dropKey = ''"
        @drop.prevent="onDropAllDay(d.key)"
        @contextmenu.prevent.stop="emit('contextMenu', $event, { kind: 'day', day: d.key })"
      >
        <button
          v-for="ev in d.allDay"
          :key="ev.id + ev.recurrence_day"
          type="button"
          class="sch-it sch-it--plan sch-wv__chip"
          :class="[`sch-st--${statusOf(ev)}`, ev.color && `sch-c--${ev.color}`]"
          draggable="true"
          :title="ev.title"
          @dragstart="onDragStart($event, ev, d.key)"
          @dragend="clearDrag"
          @click="emit('edit', ev)"
          @contextmenu.prevent.stop="emit('contextMenu', $event, { kind: 'event', event: ev })"
        >
          <span class="sch-it__txt">{{ ev.title }}</span>
        </button>
      </div>
    </div>

    <div ref="scroller" class="sch-wv__body">
      <div class="sch-wv__grid" :style="{ height: `${HOUR * 24}px` }">
        <div class="sch-wv__hours" aria-hidden="true">
          <span v-for="h in 23" :key="h" class="sch-num" :style="{ top: `${h * HOUR}px` }"
            >{{ String(h).padStart(2, '0') }}:00</span
          >
        </div>
        <div
          v-for="d in days"
          :key="d.key"
          class="sch-wv__col"
          :class="{ 'sch-wv__col--today': d.isToday, 'sch-wv__drop': dropKey === d.key }"
          role="button"
          tabindex="-1"
          :aria-label="t('schedulePage.slotAria', { date: d.key })"
          @click.self="onSlotClick($event, d.key)"
          @contextmenu.prevent.stop="onSlotContextMenu($event, d.key)"
          @dragover.prevent="dropKey = d.key"
          @dragleave.self="dropKey = ''"
          @drop.prevent="onDropTimed($event, d.key)"
        >
          <button
            v-for="b in d.blocks"
            :key="b.ev.id + b.ev.recurrence_day"
            type="button"
            class="sch-wv__ev"
            :class="[`sch-wv__ev--${b.ev.kind}`, `sch-st--${statusOf(b.ev)}`, b.ev.color && `sch-c--${b.ev.color}`]"
            :style="
              resizing?.ev === b.ev && resizing.day === d.key ? { ...b.style, height: `${resizing.height}px` } : b.style
            "
            draggable="true"
            :title="`${hm(b.ev.start_at)}–${hm(b.ev.end_at)} ${b.ev.title}`"
            @dragstart="onDragStart($event, b.ev, d.key)"
            @dragend="clearDrag"
            @click="emit('edit', b.ev)"
            @contextmenu.prevent.stop="emit('contextMenu', $event, { kind: 'event', event: b.ev })"
          >
            <span class="sch-wv__tm sch-num"
              >{{ hm(b.ev.start_at)
              }}<q-icon v-if="b.ev.rrule" name="repeat" size="11px" :aria-label="t('schedulePage.recurring')"
            /></span>
            <span class="sch-wv__tt">{{ b.ev.title }}</span>
            <span v-if="b.ev.location" class="sch-wv__loc">{{ b.ev.location }}</span>
            <!-- 拖下边缘改结束时间 -->
            <span
              v-if="b.endsHere"
              class="sch-wv__rs"
              :title="t('schedulePage.resizeHint')"
              aria-hidden="true"
              @mousedown.stop.prevent="startResize($event, b.ev, d.key)"
              @click.stop
            />
          </button>
          <button
            v-for="b in d.drafts"
            :key="b.dr.key"
            type="button"
            class="sch-wv__ev sch-wv__ev--ai"
            :style="b.style"
            :title="b.dr.title"
            @click="emit('select', d.key)"
            @contextmenu.prevent.stop="emit('contextMenu', $event, { kind: 'draft', draft: b.dr, day: d.key })"
          >
            <span class="sch-wv__tm sch-num">{{ hm(b.dr.start_at) }}</span>
            <span class="sch-wv__tt">{{ b.dr.title }}</span>
          </button>
          <div v-if="d.isToday" class="sch-wv__now" :style="{ top: `${nowTop}px` }" aria-hidden="true" />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { OfficeEventRow } from '../../office/types';
import type { ScheduleContextTarget } from './ScheduleContextMenu.vue';
import {
  bucketByDay,
  dayKey,
  displayStatus,
  hm,
  layoutLanes,
  lunarLabel,
  parseDayKey,
  sortDay,
  type DraftEntry,
  type Visible,
} from '../model';

const props = defineProps<{
  /** 这周的周一 */
  start: Date;
  events: OfficeEventRow[];
  drafts: DraftEntry[];
  show: Visible;
  today: Date;
  selectedDay: string;
  /** 几天：周视图 7，日视图 1 */
  count?: number;
}>();

const emit = defineEmits<{
  select: [day: string];
  /** 点空白时段：在这天这个时刻新建计划 */
  create: [day: string, time: string];
  edit: [ev: OfficeEventRow];
  /** 拖动改期：新的开始时间（保持时长） */
  move: [ev: OfficeEventRow, start: Date];
  /** 拖到全天行 / 别的日期：只换天 */
  moveDay: [ev: OfficeEventRow, day: string];
  /** 拖下边缘：新的结束时间 */
  resize: [ev: OfficeEventRow, end: Date];
  contextMenu: [e: MouseEvent, target: ScheduleContextTarget];
}>();

const { t } = useI18n();

/** 一小时的高度（px）。 */
const HOUR = 44;
const MIN_BLOCK = 20;
const DRAG_THRESHOLD = 4;

function wallMinutes(date: Date) {
  return date.getHours() * 60 + date.getMinutes() + date.getSeconds() / 60 + date.getMilliseconds() / 60_000;
}

function atMinutes(date: Date, minutes: number, dayOffset = 0) {
  return new Date(
    date.getFullYear(),
    date.getMonth(),
    date.getDate() + dayOffset,
    0,
    0,
    0,
    Math.round(minutes * 60_000),
  );
}

function calendarDay(date: Date) {
  return Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86_400_000;
}

function statusOf(ev: OfficeEventRow) {
  return displayStatus(ev, props.today);
}

const days = computed(() => {
  const byDay = bucketByDay(props.events, (e) => [e.start_at, e.end_at]);
  const draftsByDay = bucketByDay(props.drafts, (d) => [d.start_at, d.end_at]);
  const todayKey = dayKey(props.today);
  const keys = Array.from({ length: props.count ?? 7 }, (_, i) =>
    dayKey(new Date(props.start.getFullYear(), props.start.getMonth(), props.start.getDate() + i)),
  );
  return keys.map((key) => {
    const date = parseDayKey(key);
    const d0 = date.getTime();
    const d1 = atMinutes(date, 0, 1).getTime();
    const minutesOf = (time: number) => (time >= d1 ? 1440 : wallMinutes(new Date(time)));
    const list = sortDay(byDay.get(key) ?? []).filter((e) => (e.kind === 'log' ? props.show.log : props.show.plan));
    const timed = list.filter((e) => !e.all_day);
    // 跨天的按这一天截一段
    const spans = timed.map((e) => ({
      start: Math.max(Date.parse(e.start_at), d0),
      end: Math.min(Math.max(Date.parse(e.end_at), Date.parse(e.start_at) + 15 * 60_000), d1),
    }));
    const lanes = layoutLanes(spans);
    const style = (s: { start: number; end: number }, l: { lane: number; lanes: number }) => ({
      top: `${(minutesOf(s.start) / 60) * HOUR}px`,
      height: `${Math.max(((minutesOf(s.end) - minutesOf(s.start)) / 60) * HOUR - 2, MIN_BLOCK)}px`,
      left: `calc(${(l.lane / l.lanes) * 100}% + 2px)`,
      width: `calc(${100 / l.lanes}% - 4px)`,
    });
    const drafts = props.show.ai ? (draftsByDay.get(key) ?? []) : [];
    const draftSpans = drafts.map((dr) => ({
      start: Math.max(Date.parse(dr.start_at), d0),
      end: Math.min(Date.parse(dr.end_at), d1),
    }));
    return {
      key,
      date: date.getDate(),
      wd: (date.getDay() + 6) % 7,
      lunar: lunarLabel(date),
      isToday: key === todayKey,
      allDay: list.filter((e) => e.all_day && e.kind === 'plan'),
      blocks: timed.map((ev, i) => ({
        ev,
        endsHere: Date.parse(ev.end_at) >= spans[i]!.start && Date.parse(ev.end_at) <= d1,
        style: style(spans[i]!, lanes[i]!),
      })),
      drafts: drafts.map((dr, i) => ({ dr, style: style(draftSpans[i]!, { lane: 0, lanes: 1 }) })),
    };
  });
});

const nowTop = computed(() => (props.today.getHours() + props.today.getMinutes() / 60) * HOUR);

// 打开时滚到早上 7 点半附近（今天这周滚到现在前一小时）
const scroller = ref<HTMLElement | null>(null);
onMounted(() => {
  const isThisWeek = days.value.some((d) => d.isToday);
  const hour = isThisWeek ? Math.max(props.today.getHours() - 1, 0) : 7.5;
  if (scroller.value) scroller.value.scrollTop = hour * HOUR;
});

function slotTimeAt(offsetY: number): string {
  const half = Math.min(Math.max(Math.floor((offsetY / HOUR) * 2), 0), 47);
  return `${String(Math.floor(half / 2)).padStart(2, '0')}:${half % 2 ? '30' : '00'}`;
}

/** 点空白：按半小时取整。 */
function onSlotClick(e: MouseEvent, day: string) {
  emit('create', day, slotTimeAt(e.offsetY));
}

function onSlotContextMenu(e: MouseEvent, day: string) {
  const col = (e.currentTarget as HTMLElement).getBoundingClientRect();
  emit('contextMenu', e, { kind: 'day', day, time: slotTimeAt(e.clientY - col.top) });
}

// ——— 拖动：记下抓的是哪条、抓在条内什么位置 ———
const dropKey = ref('');
let dragging: {
  ev: OfficeEventRow;
  grabY: number;
  day: string;
  segmentMinutes: number;
  dayOffset: number;
  minuteOffset: number;
} | null = null;

function clearDrag() {
  dropKey.value = '';
  dragging = null;
}

function onDragStart(e: DragEvent, ev: OfficeEventRow, day: string) {
  if (cleanupResize) {
    e.preventDefault();
    return;
  }
  const start = new Date(ev.start_at);
  const segment = new Date(Math.max(start.getTime(), parseDayKey(day).getTime()));
  dragging = {
    ev,
    grabY: e.clientY - (e.currentTarget as HTMLElement).getBoundingClientRect().top,
    day,
    segmentMinutes: wallMinutes(segment),
    dayOffset: calendarDay(segment) - calendarDay(start),
    minuteOffset: wallMinutes(segment) - wallMinutes(start),
  };
  e.dataTransfer?.setData('text/plain', ev.title);
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
}

/** 放到时间轴：按 15 分钟取整。 */
function onDropTimed(e: DragEvent, day: string) {
  const d = dragging;
  clearDrag();
  if (!d) return;
  if (d.ev.all_day) {
    emit('moveDay', d.ev, day);
    return;
  }
  const col = (e.currentTarget as HTMLElement).getBoundingClientRect();
  const minutes = ((e.clientY - col.top - d.grabY) / HOUR) * 60;
  if (day === d.day && (Math.abs(minutes - d.segmentMinutes) / 60) * HOUR < DRAG_THRESHOLD) return;
  const snapped = Math.min(Math.max(Math.round(minutes / 15) * 15, 0), 1425);
  const start = atMinutes(parseDayKey(day), snapped - d.minuteOffset, -d.dayOffset);
  if (start.getTime() !== Date.parse(d.ev.start_at)) emit('move', d.ev, start);
}

// ——— 拖下边缘改时长：跟着鼠标实时变高，松手按 15 分钟取整 ———
const resizing = ref<{ ev: OfficeEventRow; day: string; height: number } | null>(null);
let cleanupResize: (() => void) | null = null;

function stopResize() {
  cleanupResize?.();
  cleanupResize = null;
  resizing.value = null;
}

function startResize(e: MouseEvent, ev: OfficeEventRow, day: string) {
  if (e.button !== 0) return;
  stopResize();
  const date = parseDayKey(day);
  const d0 = date.getTime();
  const d1 = atMinutes(date, 0, 1).getTime();
  const start = Math.max(Date.parse(ev.start_at), d0);
  const originalEnd = Date.parse(ev.end_at);
  if (originalEnd < start || originalEnd > d1) return;
  const minutesOf = (time: number) => (time >= d1 ? 1440 : wallMinutes(new Date(time)));
  const topPx = (minutesOf(start) / 60) * HOUR;
  const endOf = (y: number) => {
    const minutes = Math.round((minutesOf(originalEnd) + ((y - e.clientY) / HOUR) * 60) / 15) * 15;
    return Math.min(Math.max(atMinutes(date, minutes).getTime(), start + 15 * 60_000), d1);
  };
  const moved = (y: number) => Math.abs(y - e.clientY) >= DRAG_THRESHOLD;
  const move = (ev2: MouseEvent) => {
    resizing.value = moved(ev2.clientY)
      ? { ev, day, height: Math.max((minutesOf(endOf(ev2.clientY)) / 60) * HOUR - topPx - 2, MIN_BLOCK) }
      : null;
  };
  const up = (ev2: MouseEvent) => {
    stopResize();
    if (!moved(ev2.clientY)) return;
    const end = endOf(ev2.clientY);
    if (end !== originalEnd) emit('resize', ev, new Date(end));
  };
  cleanupResize = () => {
    window.removeEventListener('mousemove', move);
    window.removeEventListener('mouseup', up);
  };
  window.addEventListener('mousemove', move);
  window.addEventListener('mouseup', up);
}

function onDropAllDay(day: string) {
  const d = dragging;
  clearDrag();
  if (d) emit('moveDay', d.ev, day);
}

onBeforeUnmount(() => {
  clearDrag();
  stopResize();
});
</script>
