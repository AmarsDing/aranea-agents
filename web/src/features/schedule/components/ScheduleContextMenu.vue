<template>
  <Teleport to="body">
    <div
      v-if="visible && target"
      ref="menuRef"
      class="sch-ctx-menu"
      role="menu"
      tabindex="-1"
      :style="menuStyle"
      :aria-label="headerTitle"
      @keydown.esc.stop.prevent="emit('close')"
      @keydown.down.prevent="moveFocus(1)"
      @keydown.up.prevent="moveFocus(-1)"
      @keydown.home.prevent="focusEdge(0)"
      @keydown.end.prevent="focusEdge(-1)"
      @contextmenu.prevent
    >
      <div class="sch-ctx-menu__header">
        <span class="sch-ctx-menu__title">{{ headerTitle }}</span>
        <span v-if="headerMeta" class="sch-ctx-menu__meta sch-num">{{ headerMeta }}</span>
      </div>
      <div class="sch-ctx-menu__divider" role="separator" />
      <template v-for="item in menuItems" :key="item.key">
        <div v-if="item.dividerBefore" class="sch-ctx-menu__divider" role="separator" />
        <button
          type="button"
          role="menuitem"
          class="sch-ctx-menu__item"
          :class="{ 'sch-ctx-menu__item--danger': item.danger }"
          @click="selectAction(item.key)"
        >
          <q-icon :name="item.icon" size="16px" aria-hidden="true" />
          <span>{{ item.label }}</span>
        </button>
      </template>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { OfficeEventRow } from '../../office/types';
import { hm, parseDayKey, safeEventUrl, type DraftEntry } from '../model';

export type ScheduleContextTarget =
  | { kind: 'event'; event: OfficeEventRow }
  | { kind: 'day'; day: string; time?: string }
  | { kind: 'draft'; draft: DraftEntry; day: string };

export type ScheduleContextAction =
  | 'edit'
  | 'statusTodo'
  | 'statusDoing'
  | 'statusDone'
  | 'statusCancelled'
  | 'moveTomorrow'
  | 'duplicate'
  | 'copyTitle'
  | 'openUrl'
  | 'delete'
  | 'newPlan'
  | 'newLog'
  | 'viewDay'
  | 'viewWeek'
  | 'goToday'
  | 'refresh'
  | 'approveDraft'
  | 'rejectDraft'
  | 'selectDay';

type MenuItem = {
  key: ScheduleContextAction;
  label: string;
  icon: string;
  danger?: boolean;
  dividerBefore?: boolean;
};

const props = defineProps<{
  visible: boolean;
  x: number;
  y: number;
  target: ScheduleContextTarget | null;
  mode: 'month' | 'week' | 'day' | 'agenda';
  todayKey: string;
}>();

const emit = defineEmits<{
  select: [action: ScheduleContextAction, target: ScheduleContextTarget];
  close: [];
}>();

const { t } = useI18n();
const menuRef = ref<HTMLElement | null>(null);
const adjustedX = ref(0);
const adjustedY = ref(0);
let previousFocus: HTMLElement | null = null;

function formatDayHeader(day: string): string {
  const d = parseDayKey(day);
  const w = t(`schedulePage.weekdays.${(d.getDay() + 6) % 7}`);
  return `${t('schedulePage.dayTitle', { m: d.getMonth() + 1, d: d.getDate() })} · ${t('schedulePage.weekday', { w })}`;
}

const headerTitle = computed(() => {
  const tgt = props.target;
  if (!tgt) return '';
  if (tgt.kind === 'event') return tgt.event.title;
  if (tgt.kind === 'draft') return tgt.draft.title || t('schedulePage.sectAi');
  return formatDayHeader(tgt.day);
});

const headerMeta = computed(() => {
  const tgt = props.target;
  if (!tgt) return '';
  if (tgt.kind === 'event') {
    const ev = tgt.event;
    return ev.all_day ? t('schedulePage.allDay') : `${hm(ev.start_at)}–${hm(ev.end_at)}`;
  }
  if (tgt.kind === 'draft') {
    return `${hm(tgt.draft.start_at)}–${hm(tgt.draft.end_at)}`;
  }
  return tgt.time ? `${tgt.day} ${tgt.time}` : tgt.day;
});

const menuItems = computed<MenuItem[]>(() => {
  const tgt = props.target;
  if (!tgt) return [];

  if (tgt.kind === 'event') {
    const ev = tgt.event;
    const items: MenuItem[] = [{ key: 'edit', label: t('schedulePage.ctx.edit'), icon: 'edit' }];

    if (ev.kind === 'plan') {
      if (ev.status !== 'doing') {
        items.push({
          key: 'statusDoing',
          label: t('schedulePage.ctx.markDoing'),
          icon: 'play_arrow',
          dividerBefore: true,
        });
      }
      if (ev.status !== 'done') {
        items.push({
          key: 'statusDone',
          label: t('schedulePage.ctx.markDone'),
          icon: 'check_circle_outline',
          dividerBefore: ev.status === 'doing',
        });
      }
      if (ev.status !== 'todo') {
        items.push({
          key: 'statusTodo',
          label: t('schedulePage.ctx.markTodo'),
          icon: 'radio_button_unchecked',
        });
      }
      if (ev.status !== 'cancelled' && ev.status !== 'done') {
        items.push({
          key: 'statusCancelled',
          label: t('schedulePage.ctx.markCancelled'),
          icon: 'block',
        });
      }
    }

    items.push(
      { key: 'moveTomorrow', label: t('schedulePage.ctx.moveTomorrow'), icon: 'schedule_send', dividerBefore: true },
      { key: 'duplicate', label: t('schedulePage.ctx.duplicate'), icon: 'content_copy' },
      { key: 'copyTitle', label: t('schedulePage.ctx.copyTitle'), icon: 'title' },
    );

    if (safeEventUrl(ev.url)) {
      items.push({ key: 'openUrl', label: t('schedulePage.openUrl'), icon: 'open_in_new' });
    }

    items.push({
      key: 'delete',
      label: t('schedulePage.delete'),
      icon: 'delete_outline',
      danger: true,
      dividerBefore: true,
    });
    return items;
  }

  if (tgt.kind === 'draft') {
    const items: MenuItem[] = [
      { key: 'approveDraft', label: t('schedulePage.ctx.acceptDraft'), icon: 'check_circle_outline' },
      { key: 'rejectDraft', label: t('schedulePage.ctx.rejectDraft'), icon: 'close', danger: true },
      { key: 'selectDay', label: t('schedulePage.ctx.jumpDay'), icon: 'event', dividerBefore: true },
    ];
    return items;
  }

  // kind === 'day'
  const items: MenuItem[] = [
    { key: 'newPlan', label: t('schedulePage.ctx.newPlan'), icon: 'add_task' },
    { key: 'newLog', label: t('schedulePage.ctx.newLog'), icon: 'edit_note' },
  ];
  let navAdded = false;
  if (props.mode !== 'day') {
    items.push({ key: 'viewDay', label: t('schedulePage.ctx.openDayView'), icon: 'calendar_view_day', dividerBefore: true });
    navAdded = true;
  }
  if (props.mode !== 'week') {
    items.push({
      key: 'viewWeek',
      label: t('schedulePage.ctx.openWeekView'),
      icon: 'calendar_view_week',
      dividerBefore: !navAdded,
    });
    navAdded = true;
  }
  if (tgt.day !== props.todayKey) {
    items.push({
      key: 'goToday',
      label: t('schedulePage.ctx.goToday'),
      icon: 'today',
      dividerBefore: !navAdded,
    });
  }
  items.push({ key: 'refresh', label: t('schedulePage.btnRefresh'), icon: 'refresh', dividerBefore: true });
  return items;
});

const menuStyle = computed(() => ({
  left: `${adjustedX.value}px`,
  top: `${adjustedY.value}px`,
}));

function clampPosition() {
  const el = menuRef.value;
  const pad = 8;
  const w = el?.offsetWidth || 220;
  const h = el?.offsetHeight || 260;
  const maxX = Math.max(pad, window.innerWidth - w - pad);
  const maxY = Math.max(pad, window.innerHeight - h - pad);
  adjustedX.value = Math.min(Math.max(pad, props.x), maxX);
  adjustedY.value = Math.min(Math.max(pad, props.y), maxY);
}

function onPointerDown(e: MouseEvent) {
  if (!props.visible) return;
  if (menuRef.value && e.target instanceof Node && menuRef.value.contains(e.target)) return;
  emit('close');
}

function onScrollOrResize() {
  if (props.visible) emit('close');
}

function moveFocus(delta: number) {
  const buttons = menuRef.value?.querySelectorAll<HTMLButtonElement>('button[role="menuitem"]');
  if (!buttons?.length) return;
  const arr = Array.from(buttons);
  const idx = arr.findIndex((btn) => btn === document.activeElement);
  const nextIdx = idx < 0 ? (delta > 0 ? 0 : arr.length - 1) : (idx + delta + arr.length) % arr.length;
  arr[nextIdx]?.focus();
}

function focusEdge(edge: 0 | -1) {
  const buttons = menuRef.value?.querySelectorAll<HTMLButtonElement>('button[role="menuitem"]');
  if (!buttons?.length) return;
  const targetBtn = edge === 0 ? buttons[0] : buttons[buttons.length - 1];
  targetBtn?.focus();
}

function selectAction(action: ScheduleContextAction) {
  if (!props.target) return;
  const target = props.target;
  emit('close');
  emit('select', action, target);
}

watch(
  () => [props.visible, props.x, props.y, props.target] as const,
  async ([visible]) => {
    if (visible) {
      if (document.activeElement instanceof HTMLElement && !menuRef.value?.contains(document.activeElement)) {
        previousFocus = document.activeElement;
      }
      adjustedX.value = props.x;
      adjustedY.value = props.y;
      await nextTick();
      clampPosition();
      menuRef.value?.focus();
      window.addEventListener('mousedown', onPointerDown, true);
      window.addEventListener('scroll', onScrollOrResize, true);
      window.addEventListener('resize', onScrollOrResize);
    } else {
      window.removeEventListener('mousedown', onPointerDown, true);
      window.removeEventListener('scroll', onScrollOrResize, true);
      window.removeEventListener('resize', onScrollOrResize);
      if (previousFocus?.isConnected) {
        previousFocus.focus();
      }
      previousFocus = null;
    }
  },
  { immediate: true },
);

onBeforeUnmount(() => {
  window.removeEventListener('mousedown', onPointerDown, true);
  window.removeEventListener('scroll', onScrollOrResize, true);
  window.removeEventListener('resize', onScrollOrResize);
});
</script>

<style scoped lang="sass">
.sch-ctx-menu
  position: fixed
  z-index: 9000
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 212px
  max-width: 268px
  padding: var(--nt-space-2)
  background: var(--nt-glass-bg, var(--nt-bg-2))
  backdrop-filter: var(--nt-glass-filter)
  border: 1px solid var(--nt-glass-border, var(--nt-border-2))
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)
  outline: none

.sch-ctx-menu__header
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-1) var(--nt-space-2)

.sch-ctx-menu__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.sch-ctx-menu__meta
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.sch-ctx-menu__divider
  height: 1px
  margin: calc(var(--nt-space-1) / 2) 0
  background: var(--nt-border-0)

.sch-ctx-menu__item
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  width: 100%
  min-height: 32px
  padding: var(--nt-space-1) var(--nt-space-2)
  background: transparent
  border: 0
  border-radius: var(--nt-radius-s)
  color: var(--nt-text-1)
  font: inherit
  font-size: var(--nt-fs-caption)
  text-align: left
  cursor: pointer
  transition: background-color var(--nt-transition), color var(--nt-transition)

  &:hover,
  &:focus-visible
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)
    outline: none

  &:focus-visible
    box-shadow: inset 0 0 0 1px var(--nt-warn)

.sch-ctx-menu__item--danger
  color: var(--nt-danger)

  &:hover,
  &:focus-visible
    background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
    color: var(--nt-danger)
</style>
