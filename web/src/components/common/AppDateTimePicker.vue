<template>
  <!--
    全站统一蓝图玻璃日期时间选择器（替代浏览器原生丑陋的 datetime-local 系统弹窗）：
      - v-model 保持标准本地串 `YYYY-MM-DDTHH:mm`（空串代表未设置），无缝兼容既有接口
      - 顶部常用快捷胶囊（此刻 / +1小时 / 今天18:00 / 明天09:00 / 明天18:00 / 周五18:00）一键即选
      - 左侧精密月历网格 + 右侧双列平滑时分选择（自动居中当前时分），统一走 --nt-* 令牌
  -->
  <div
    class="adtp"
    :class="{
      'adtp--dense': dense,
      'adtp--open': menuOpen,
      'adtp--empty': !modelValue,
      'adtp--error': error,
      'adtp--disabled': disable,
    }"
  >
    <button
      :id="inputId || undefined"
      type="button"
      class="adtp__trigger"
      data-test="adtp-trigger"
      :disabled="disable"
      :aria-label="ariaLabel || label || placeholderText"
      :aria-expanded="menuOpen"
    >
      <q-icon name="event" size="15px" class="adtp__icon" aria-hidden="true" />
      <span v-if="label" class="adtp__prefix">{{ label }}</span>
      <span class="adtp__value today-mono">{{ displayValue || placeholderText }}</span>
      <q-icon
        v-if="!clearable || !modelValue"
        name="schedule"
        size="14px"
        class="adtp__tail-icon"
        aria-hidden="true"
      />

      <q-menu
        ref="menuRef"
        v-model="menuOpen"
        anchor="bottom left"
        self="top left"
        :offset="[0, 6]"
        class="adtp-menu"
        @before-show="onBeforeShow"
        @show="scrollTimeIntoView"
        @hide="onMenuHide"
      >
        <div class="adtp-pop" @keydown.esc.stop="cancelAndClose">
          <!-- 1. 顶部一键快捷预设条 -->
          <div v-if="showPresets" class="adtp-presets">
            <button
              v-for="preset in presets"
              :key="preset.key"
              type="button"
              class="adtp-preset"
              data-test="adtp-preset"
              :data-preset="preset.key"
              @click="applyPreset(preset.build())"
            >
              {{ preset.label }}
            </button>
          </div>

          <!-- 2. 主体双栏：左侧月历 + 右侧时分 -->
          <div class="adtp-main">
            <section class="adtp-cal">
              <header class="adtp-cal__head">
                <button
                  type="button"
                  class="adtp-nav-btn"
                  :aria-label="t('dateTimePicker.prevMonth')"
                  @click="shiftMonth(-1)"
                >
                  <q-icon name="chevron_left" size="16px" />
                </button>
                <strong class="adtp-cal__title today-mono">
                  {{
                    t('dateTimePicker.monthHeader', {
                      y: viewYear,
                      m: String(viewMonth + 1).padStart(2, '0'),
                    })
                  }}
                </strong>
                <button type="button" class="adtp-today-btn" @click="jumpToday">
                  {{ t('dateTimePicker.todayShort') }}
                </button>
                <button
                  type="button"
                  class="adtp-nav-btn"
                  :aria-label="t('dateTimePicker.nextMonth')"
                  @click="shiftMonth(1)"
                >
                  <q-icon name="chevron_right" size="16px" />
                </button>
              </header>

              <div class="adtp-weekdays" aria-hidden="true">
                <span v-for="wd in weekdayLabels" :key="wd" class="adtp-weekday">{{ wd }}</span>
              </div>

              <div class="adtp-days" role="grid">
                <button
                  v-for="cell in calendarCells"
                  :key="cell.key"
                  type="button"
                  class="adtp-day today-mono"
                  :class="{
                    'adtp-day--muted': !cell.inMonth,
                    'adtp-day--today': cell.isToday,
                    'adtp-day--selected': cell.isSelected,
                  }"
                  data-test="adtp-day"
                  :aria-pressed="cell.isSelected"
                  @click="pickDateCell(cell)"
                >
                  {{ cell.day }}
                </button>
              </div>
            </section>

            <section class="adtp-time">
              <header class="adtp-time__head today-mono">
                <span class="adtp-time__readout">{{ pad2(draftHour) }}:{{ pad2(draftMinute) }}</span>
              </header>

              <div class="adtp-time__cols">
                <div ref="hourListEl" class="adtp-col" role="listbox" :aria-label="t('dateTimePicker.hourCol')">
                  <button
                    v-for="h in HOURS"
                    :key="h"
                    type="button"
                    role="option"
                    class="adtp-time-cell today-mono"
                    :class="{ 'adtp-time-cell--on': draftHour === h }"
                    :data-hour="h"
                    :aria-selected="draftHour === h"
                    @click="pickHour(h)"
                  >
                    {{ pad2(h) }}
                  </button>
                </div>

                <div ref="minListEl" class="adtp-col" role="listbox" :aria-label="t('dateTimePicker.minCol')">
                  <button
                    v-for="m in MINUTES"
                    :key="m"
                    type="button"
                    role="option"
                    class="adtp-time-cell today-mono"
                    :class="{
                      'adtp-time-cell--on': draftMinute === m,
                      'adtp-time-cell--step': m % 15 === 0,
                    }"
                    :data-min="m"
                    :aria-selected="draftMinute === m"
                    @click="pickMinute(m)"
                  >
                    {{ pad2(m) }}
                  </button>
                </div>
              </div>
            </section>
          </div>

          <!-- 3. 底栏：左侧清除 + 当前草稿预览，右侧确定 -->
          <footer class="adtp-foot">
            <button
              v-if="clearable"
              type="button"
              class="adtp-foot__clear"
              :disabled="!modelValue && !draftDirty"
              data-test="adtp-clear"
              @click="clearAll"
            >
              {{ t('dateTimePicker.clear') }}
            </button>
            <span class="adtp-foot__preview today-mono">{{ draftPreviewText }}</span>
            <button type="button" class="adtp-foot__ok" data-test="adtp-confirm" @click="confirmAndClose">
              {{ t('dateTimePicker.confirm') }}
            </button>
          </footer>
        </div>
      </q-menu>
    </button>

    <button
      v-if="clearable && modelValue && !disable"
      type="button"
      class="adtp__clear"
      :aria-label="t('dateTimePicker.clear')"
      data-test="adtp-inline-clear"
      @click.stop="clearInline"
    >
      <q-icon name="close" size="13px" aria-hidden="true" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue';
import type { QMenu } from 'quasar';
import { useI18n } from 'vue-i18n';

const HOURS = Array.from({ length: 24 }, (_, i) => i);
const MINUTES = Array.from({ length: 60 }, (_, i) => i);

const props = withDefaults(
  defineProps<{
    modelValue: string;
    inputId?: string;
    label?: string;
    placeholder?: string;
    ariaLabel?: string;
    clearable?: boolean;
    dense?: boolean;
    error?: boolean;
    disable?: boolean;
    showPresets?: boolean;
    defaultHour?: number;
    defaultMinute?: number;
  }>(),
  {
    inputId: '',
    label: '',
    placeholder: '',
    ariaLabel: '',
    clearable: true,
    dense: false,
    error: false,
    disable: false,
    showPresets: true,
    defaultHour: 18,
    defaultMinute: 0,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  change: [value: string];
}>();

const { t, locale } = useI18n();

const menuOpen = ref(false);
const menuRef = ref<QMenu | null>(null);
const hourListEl = ref<HTMLElement | null>(null);
const minListEl = ref<HTMLElement | null>(null);

const viewYear = ref(new Date().getFullYear());
const viewMonth = ref(new Date().getMonth());
const draftYear = ref(new Date().getFullYear());
const draftMonth = ref(new Date().getMonth());
const draftDay = ref(new Date().getDate());
const draftHour = ref(props.defaultHour);
const draftMinute = ref(props.defaultMinute);
const draftDirty = ref(false);
let suppressCommitOnHide = false;

const placeholderText = computed(() => props.placeholder || t('dateTimePicker.placeholder'));

const weekdayLabels = computed<string[]>(() =>
  locale.value.toLowerCase().startsWith('zh')
    ? ['一', '二', '三', '四', '五', '六', '日']
    : ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'],
);

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

function parseLocalValue(val: string): Date | null {
  const trimmed = (val ?? '').trim();
  if (!trimmed) return null;
  const d = new Date(trimmed);
  return Number.isNaN(d.getTime()) ? null : d;
}

function formatLocalValue(y: number, m: number, day: number, h: number, min: number): string {
  return `${y}-${pad2(m + 1)}-${pad2(day)}T${pad2(h)}:${pad2(min)}`;
}

function dateToLocalValue(d: Date): string {
  return formatLocalValue(d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes());
}

const displayValue = computed(() => {
  const parsed = parseLocalValue(props.modelValue);
  if (!parsed) return '';
  return `${parsed.getFullYear()}-${pad2(parsed.getMonth() + 1)}-${pad2(parsed.getDate())} ${pad2(parsed.getHours())}:${pad2(parsed.getMinutes())}`;
});

const draftPreviewText = computed(
  () =>
    `${draftYear.value}-${pad2(draftMonth.value + 1)}-${pad2(draftDay.value)} ${pad2(draftHour.value)}:${pad2(draftMinute.value)}`,
);

const presets = computed(() => [
  {
    key: 'now',
    label: t('dateTimePicker.now'),
    build: () => new Date(),
  },
  {
    key: 'plus1h',
    label: t('dateTimePicker.plus1h'),
    build: () => {
      const d = new Date(Date.now() + 60 * 60 * 1000);
      d.setSeconds(0, 0);
      return d;
    },
  },
  {
    key: 'today18',
    label: t('dateTimePicker.today18'),
    build: () => {
      const d = new Date();
      d.setHours(18, 0, 0, 0);
      return d;
    },
  },
  {
    key: 'tomorrow09',
    label: t('dateTimePicker.tomorrow09'),
    build: () => {
      const d = new Date();
      d.setDate(d.getDate() + 1);
      d.setHours(9, 0, 0, 0);
      return d;
    },
  },
  {
    key: 'tomorrow18',
    label: t('dateTimePicker.tomorrow18'),
    build: () => {
      const d = new Date();
      d.setDate(d.getDate() + 1);
      d.setHours(18, 0, 0, 0);
      return d;
    },
  },
  {
    key: 'friday18',
    label: t('dateTimePicker.friday18'),
    build: () => {
      const d = new Date();
      const diff = (5 - d.getDay() + 7) % 7 || 7;
      d.setDate(d.getDate() + diff);
      d.setHours(18, 0, 0, 0);
      return d;
    },
  },
]);

interface CalendarCell {
  key: string;
  year: number;
  month: number;
  day: number;
  inMonth: boolean;
  isToday: boolean;
  isSelected: boolean;
}

const calendarCells = computed<CalendarCell[]>(() => {
  const y = viewYear.value;
  const m = viewMonth.value;
  const firstOfMonth = new Date(y, m, 1);
  // 周一为每周首列（0..6）
  const startOffset = (firstOfMonth.getDay() + 6) % 7;
  const gridStart = new Date(y, m, 1 - startOffset);

  const now = new Date();
  const ty = now.getFullYear();
  const tmNum = now.getMonth();
  const td = now.getDate();

  const cells: CalendarCell[] = [];
  for (let i = 0; i < 42; i += 1) {
    const cur = new Date(gridStart.getFullYear(), gridStart.getMonth(), gridStart.getDate() + i);
    const cy = cur.getFullYear();
    const cm = cur.getMonth();
    const cd = cur.getDate();
    cells.push({
      key: `${cy}-${cm}-${cd}`,
      year: cy,
      month: cm,
      day: cd,
      inMonth: cm === m && cy === y,
      isToday: cy === ty && cm === tmNum && cd === td,
      isSelected: cy === draftYear.value && cm === draftMonth.value && cd === draftDay.value,
    });
  }
  return cells;
});

function syncDraftFromModel() {
  const parsed = parseLocalValue(props.modelValue);
  if (parsed) {
    draftYear.value = parsed.getFullYear();
    draftMonth.value = parsed.getMonth();
    draftDay.value = parsed.getDate();
    draftHour.value = parsed.getHours();
    draftMinute.value = parsed.getMinutes();
  } else {
    const now = new Date();
    draftYear.value = now.getFullYear();
    draftMonth.value = now.getMonth();
    draftDay.value = now.getDate();
    draftHour.value = props.defaultHour;
    draftMinute.value = props.defaultMinute;
  }
  viewYear.value = draftYear.value;
  viewMonth.value = draftMonth.value;
  draftDirty.value = false;
  suppressCommitOnHide = false;
}

function onBeforeShow() {
  syncDraftFromModel();
}

syncDraftFromModel();

function scrollTimeIntoView() {
  void nextTick(() => {
    const hBtn = hourListEl.value?.querySelector<HTMLElement>(`[data-hour="${draftHour.value}"]`);
    const mBtn = minListEl.value?.querySelector<HTMLElement>(`[data-min="${draftMinute.value}"]`);
    if (hBtn && hourListEl.value) {
      hourListEl.value.scrollTop = Math.max(0, hBtn.offsetTop - hourListEl.value.clientHeight / 2 + hBtn.clientHeight / 2);
    }
    if (mBtn && minListEl.value) {
      minListEl.value.scrollTop = Math.max(0, mBtn.offsetTop - minListEl.value.clientHeight / 2 + mBtn.clientHeight / 2);
    }
  });
}

function shiftMonth(delta: number) {
  const next = new Date(viewYear.value, viewMonth.value + delta, 1);
  viewYear.value = next.getFullYear();
  viewMonth.value = next.getMonth();
}

function jumpToday() {
  const now = new Date();
  viewYear.value = now.getFullYear();
  viewMonth.value = now.getMonth();
  draftYear.value = now.getFullYear();
  draftMonth.value = now.getMonth();
  draftDay.value = now.getDate();
  draftDirty.value = true;
}

function pickDateCell(cell: CalendarCell) {
  draftYear.value = cell.year;
  draftMonth.value = cell.month;
  draftDay.value = cell.day;
  viewYear.value = cell.year;
  viewMonth.value = cell.month;
  draftDirty.value = true;
}

function pickHour(h: number) {
  draftHour.value = h;
  draftDirty.value = true;
}

function pickMinute(m: number) {
  draftMinute.value = m;
  draftDirty.value = true;
}

function emitCommitted(nextVal: string) {
  if (nextVal === props.modelValue) return;
  emit('update:modelValue', nextVal);
  emit('change', nextVal);
}

function applyPreset(d: Date) {
  suppressCommitOnHide = true;
  const val = dateToLocalValue(d);
  emitCommitted(val);
  menuOpen.value = false;
  menuRef.value?.hide?.();
}

function confirmAndClose() {
  suppressCommitOnHide = true;
  const val = formatLocalValue(
    draftYear.value,
    draftMonth.value,
    draftDay.value,
    draftHour.value,
    draftMinute.value,
  );
  emitCommitted(val);
  menuOpen.value = false;
  menuRef.value?.hide?.();
}

function clearAll() {
  suppressCommitOnHide = true;
  emitCommitted('');
  menuOpen.value = false;
  menuRef.value?.hide?.();
}

function clearInline() {
  emitCommitted('');
}

function cancelAndClose() {
  suppressCommitOnHide = true;
  draftDirty.value = false;
  menuOpen.value = false;
  menuRef.value?.hide?.();
}

function onMenuHide() {
  if (!suppressCommitOnHide && draftDirty.value) {
    const val = formatLocalValue(
      draftYear.value,
      draftMonth.value,
      draftDay.value,
      draftHour.value,
      draftMinute.value,
    );
    emitCommitted(val);
  }
  draftDirty.value = false;
  suppressCommitOnHide = false;
}
</script>

<style scoped>
.adtp {
  position: relative;
  display: inline-flex;
  align-items: center;
  width: 100%;
  min-width: 0;
}

.adtp__trigger {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  width: 100%;
  height: 38px;
  padding: 0 var(--nt-space-3);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-m);
  background: var(--nt-data-bg);
  color: var(--nt-text-0);
  font: inherit;
  font-size: var(--nt-fs-caption);
  text-align: left;
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition),
    color var(--nt-transition);
}

.adtp--dense .adtp__trigger {
  height: 32px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-s);
}

.adtp__trigger:focus-visible {
  outline: var(--focus-ring);
  border-color: var(--nt-accent);
}

.adtp--open .adtp__trigger {
  border-color: var(--nt-accent);
  background: var(--nt-tile-hover);
}

.adtp--error .adtp__trigger {
  border-color: var(--nt-danger);
}

.adtp--disabled .adtp__trigger {
  opacity: 50%;
  cursor: not-allowed;
}

.adtp__trigger:hover:not(:disabled) {
  border-color: var(--nt-accent);
  background: var(--nt-tile-hover);
}

.adtp__icon {
  flex: none;
  color: var(--nt-accent);
}

.adtp--empty .adtp__icon {
  color: var(--nt-text-3);
}

.adtp__prefix {
  flex: none;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
}

.adtp__value {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-variant-numeric: tabular-nums;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.adtp--empty .adtp__value {
  color: var(--nt-text-3);
  font-family: var(--nt-font-sans);
}

.adtp__tail-icon {
  flex: none;
  color: var(--nt-text-3);
}

.adtp__clear {
  position: absolute;
  right: 6px;
  display: inline-grid;
  place-items: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: 0;
  border-radius: var(--nt-radius-pill);
  background: transparent;
  color: var(--nt-text-3);
  cursor: pointer;
  transition:
    background var(--nt-transition),
    color var(--nt-transition);
}

.adtp__clear:hover {
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}
</style>

<style>
/* QMenu Teleport 弹层：统一继承蓝图深海毛玻璃与 --nt-* 令牌，彻底告别原生白框亮蓝弹窗 */
.adtp-pop {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  width: min(378px, 92vw);
  padding: var(--nt-space-3);
  user-select: none;
}

.adtp-presets {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  padding-bottom: var(--nt-space-2);
  border-bottom: 1px solid var(--nt-border-0);
}

.adtp-preset {
  height: 24px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tile-bg);
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition),
    color var(--nt-transition);
}

.adtp-preset:hover {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.adtp-main {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 106px;
  gap: var(--nt-space-3);
  align-items: stretch;
}

.adtp-cal {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.adtp-cal__head {
  display: flex;
  align-items: center;
  gap: 4px;
  min-height: 28px;
}

.adtp-cal__title {
  flex: 1;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  text-align: center;
}

.adtp-nav-btn {
  display: inline-grid;
  place-items: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg);
  color: var(--nt-text-2);
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    color var(--nt-transition),
    background var(--nt-transition);
}

.adtp-nav-btn:hover {
  border-color: var(--nt-accent-border);
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.adtp-today-btn {
  height: 24px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg);
  color: var(--nt-accent);
  font: inherit;
  font-size: var(--nt-fs-micro);
  cursor: pointer;
}

.adtp-today-btn:hover {
  border-color: var(--nt-accent-border);
  background: var(--nt-accent-soft);
}

.adtp-weekdays {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  text-align: center;
}

.adtp-weekday {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  line-height: 22px;
}

.adtp-days {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 2px;
}

.adtp-day {
  display: inline-grid;
  place-items: center;
  height: 30px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  transition:
    background var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.adtp-day:hover {
  border-color: var(--nt-accent-border);
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.adtp-day--muted {
  color: var(--nt-text-3);
  opacity: 48%;
}

.adtp-day--today {
  border-color: var(--nt-accent-border);
  color: var(--nt-accent);
  font-weight: 600;
}

.adtp-day--selected,
.adtp-day--selected:hover {
  border-color: var(--nt-accent);
  background: var(--nt-accent);
  color: var(--nt-ink);
  font-weight: 700;
}

/* 右侧时分双列滚轮 */
.adtp-time {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-left: var(--nt-space-2);
  border-left: 1px solid var(--nt-border-0);
}

.adtp-time__head {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 28px;
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  color: var(--nt-accent);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.adtp-time__cols {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px;
  height: 204px;
}

.adtp-col {
  display: flex;
  flex-direction: column;
  gap: 2px;
  height: 100%;
  overflow-y: auto;
  padding-right: 2px;
  scrollbar-width: thin;
}

.adtp-time-cell {
  flex: none;
  height: 26px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  font-variant-numeric: tabular-nums;
  text-align: center;
  cursor: pointer;
  transition:
    background var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.adtp-time-cell--step {
  color: var(--nt-text-1);
}

.adtp-time-cell:hover {
  background: var(--nt-tile-hover);
  color: var(--nt-text-0);
}

.adtp-time-cell--on,
.adtp-time-cell--on:hover {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-weight: 700;
}

.adtp-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding-top: var(--nt-space-2);
  border-top: 1px solid var(--nt-border-0);
}

.adtp-foot__clear {
  height: 28px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-caption);
  cursor: pointer;
}

.adtp-foot__clear:disabled {
  opacity: 40%;
  cursor: not-allowed;
}

.adtp-foot__clear:hover:not(:disabled) {
  border-color: var(--nt-danger);
  color: var(--nt-danger);
}

.adtp-foot__preview {
  flex: 1;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  text-align: center;
}

.adtp-foot__ok {
  height: 28px;
  padding: 0 var(--nt-space-3);
  border: 1px solid var(--nt-accent);
  border-radius: var(--nt-radius-s);
  background: var(--nt-accent);
  color: var(--nt-ink);
  font: inherit;
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  cursor: pointer;
  transition: filter var(--nt-transition);
}

.adtp-foot__ok:hover {
  filter: brightness(1.08);
}
</style>
