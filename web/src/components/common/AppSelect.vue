<template>
  <button
    :id="id"
    ref="triggerEl"
    type="button"
    class="app-select"
    :class="[
      `app-select--${size}`,
      {
        'app-select--block': isBlock,
        'app-select--pill': pill,
        'app-select--open': open,
        'app-select--active': activeHighlight && Boolean(modelValue),
        'app-select--placeholder': !selectedOption,
      },
    ]"
    :disabled="disabled"
    :aria-label="ariaLabel || title || undefined"
    :aria-expanded="open"
    aria-haspopup="listbox"
    :title="computedTitle"
    data-test="app-select-trigger"
    @keydown="onTriggerKeydown"
  >
    <q-icon
      v-if="leadingIcon"
      :name="leadingIcon"
      :size="size === 'xs' ? '13px' : '15px'"
      class="app-select__ico"
      aria-hidden="true"
    />
    <span class="app-select__label">{{ displayLabel }}</span>
    <span v-if="selectedOption?.badge" class="app-select__badge">{{ selectedOption.badge }}</span>
    <q-icon
      name="expand_more"
      :size="size === 'xs' ? '14px' : '16px'"
      class="app-select__arrow"
      aria-hidden="true"
    />

    <q-menu
      v-if="!disabled"
      ref="menuRef"
      v-model="open"
      :anchor="menuAnchor"
      :self="menuSelf"
      :offset="[0, 6]"
      fit
      class="app-select-menu"
      @before-show="onBeforeShow"
      @show="onShow"
      @hide="onHide"
      @click.stop
    >
      <div class="app-select-pop" @keydown="onMenuKeydown">
        <div v-if="showSearch" class="app-select-pop__search">
          <q-icon name="search" size="14px" class="app-select-pop__search-ico" aria-hidden="true" />
          <input
            ref="searchInputEl"
            v-model.trim="keyword"
            type="search"
            autocomplete="off"
            class="app-select-pop__search-input"
            :placeholder="searchPlaceholder || t('common.search', '搜索…')"
            @keydown.stop="onMenuKeydown"
          />
        </div>

        <div
          ref="listEl"
          class="app-select-pop__list"
          role="listbox"
          :aria-label="ariaLabel || title || undefined"
        >
          <div v-if="filteredOptions.length === 0" class="app-select-pop__empty">
            {{ emptyText || t('common.noData', '暂无可选项') }}
          </div>

          <button
            v-for="(opt, idx) in filteredOptions"
            :key="`${opt.value}-${idx}`"
            type="button"
            role="option"
            class="app-select-opt"
            :class="{
              'app-select-opt--selected': opt.value === modelValue,
              'app-select-opt--focused': idx === activeIdx,
              'app-select-opt--disabled': opt.disabled,
            }"
            :disabled="opt.disabled"
            :aria-selected="opt.value === modelValue"
            :data-select-value="opt.value"
            @mouseenter="activeIdx = idx"
            @click="pickOption(opt)"
          >
            <q-icon
              v-if="opt.icon"
              :name="opt.icon"
              size="15px"
              class="app-select-opt__ico"
              aria-hidden="true"
            />
            <span class="app-select-opt__body">
              <span class="app-select-opt__row">
                <span class="app-select-opt__label">{{ opt.label }}</span>
                <span v-if="opt.badge" class="app-select-opt__badge">{{ opt.badge }}</span>
              </span>
              <span v-if="opt.caption" class="app-select-opt__cap">{{ opt.caption }}</span>
            </span>
            <q-icon
              v-if="opt.value === modelValue"
              name="check"
              size="14px"
              class="app-select-opt__check"
              aria-hidden="true"
            />
          </button>
        </div>
      </div>
    </q-menu>
  </button>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue';
import type { QMenu, QMenuProps } from 'quasar';
import { useI18n } from 'vue-i18n';

export interface AppSelectOption {
  value: string;
  label: string;
  caption?: string | undefined;
  icon?: string | undefined;
  badge?: string | undefined;
  disabled?: boolean | undefined;
}

const props = withDefaults(
  defineProps<{
    modelValue: string;
    options: ReadonlyArray<AppSelectOption>;
    id?: string;
    size?: 'xs' | 'sm' | 'md';
    pill?: boolean;
    block?: boolean;
    icon?: string;
    placeholder?: string;
    emptyText?: string;
    ariaLabel?: string;
    title?: string;
    disabled?: boolean;
    searchable?: boolean;
    searchPlaceholder?: string;
    activeHighlight?: boolean;
    menuAnchor?: QMenuProps['anchor'];
    menuSelf?: QMenuProps['self'];
  }>(),
  {
    size: 'md',
    pill: false,
    block: undefined,
    searchable: undefined,
    activeHighlight: false,
    menuAnchor: 'bottom left',
    menuSelf: 'top left',
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  change: [value: string];
  'menu-show': [];
  'menu-hide': [];
}>();

const { t } = useI18n();

const open = ref(false);
const keyword = ref('');
const activeIdx = ref(0);
const triggerEl = ref<HTMLButtonElement | null>(null);
const searchInputEl = ref<HTMLInputElement | null>(null);
const listEl = ref<HTMLElement | null>(null);
const menuRef = ref<QMenu | null>(null);

const isBlock = computed(() => (props.block !== undefined ? props.block : props.size === 'md'));

const selectedOption = computed(() => props.options.find((o) => o.value === props.modelValue) ?? null);

const leadingIcon = computed(() => props.icon || selectedOption.value?.icon || '');

const displayLabel = computed(() => {
  if (selectedOption.value) return selectedOption.value.label;
  if (props.placeholder) return props.placeholder;
  return props.options[0]?.label ?? '';
});

const computedTitle = computed(() => {
  if (props.title) return props.title;
  if (selectedOption.value?.caption) {
    return `${selectedOption.value.label} · ${selectedOption.value.caption}`;
  }
  return selectedOption.value?.label || undefined;
});

const showSearch = computed(() => (props.searchable !== undefined ? props.searchable : props.options.length >= 8));

const filteredOptions = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  if (!q) return props.options;
  return props.options.filter(
    (o) =>
      o.label.toLowerCase().includes(q) ||
      o.value.toLowerCase().includes(q) ||
      (o.caption?.toLowerCase().includes(q) ?? false),
  );
});

function syncActiveIndex() {
  const list = filteredOptions.value;
  const found = list.findIndex((o) => o.value === props.modelValue && !o.disabled);
  if (found >= 0) {
    activeIdx.value = found;
    return;
  }
  const firstEnabled = list.findIndex((o) => !o.disabled);
  activeIdx.value = firstEnabled >= 0 ? firstEnabled : 0;
}

function onBeforeShow() {
  keyword.value = '';
  syncActiveIndex();
}

async function onShow() {
  emit('menu-show');
  await nextTick();
  if (showSearch.value) {
    searchInputEl.value?.focus();
  } else {
    const activeBtn = listEl.value?.querySelector<HTMLButtonElement>('.app-select-opt--focused');
    activeBtn?.focus();
  }
}

function onHide() {
  emit('menu-hide');
}

function pickOption(opt: AppSelectOption) {
  if (opt.disabled) return;
  const changed = opt.value !== props.modelValue;
  emit('update:modelValue', opt.value);
  if (changed) emit('change', opt.value);
  open.value = false;
  menuRef.value?.hide?.();
  triggerEl.value?.focus();
}

function stepHighlight(delta: number) {
  const list = filteredOptions.value;
  if (!list.length) return;
  let next = activeIdx.value;
  for (let i = 0; i < list.length; i += 1) {
    next = (next + delta + list.length) % list.length;
    if (!list[next]?.disabled) {
      activeIdx.value = next;
      void nextTick(() => {
        const rows = listEl.value?.querySelectorAll<HTMLButtonElement>('.app-select-opt');
        rows?.[next]?.scrollIntoView?.({ block: 'nearest' });
      });
      return;
    }
  }
}

function onTriggerKeydown(e: KeyboardEvent) {
  if (props.disabled) return;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    if (!open.value) {
      open.value = true;
    } else {
      stepHighlight(e.key === 'ArrowDown' ? 1 : -1);
    }
  }
}

function onMenuKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') {
    e.preventDefault();
    stepHighlight(1);
  } else if (e.key === 'ArrowUp') {
    e.preventDefault();
    stepHighlight(-1);
  } else if (e.key === 'Home') {
    e.preventDefault();
    activeIdx.value = 0;
  } else if (e.key === 'End') {
    e.preventDefault();
    activeIdx.value = Math.max(0, filteredOptions.value.length - 1);
  } else if (e.key === 'Enter') {
    const candidate = filteredOptions.value[activeIdx.value];
    if (candidate && !candidate.disabled) {
      e.preventDefault();
      pickOption(candidate);
    }
  } else if (e.key === 'Escape') {
    e.preventDefault();
    open.value = false;
    menuRef.value?.hide?.();
    triggerEl.value?.focus();
  }
}
</script>

<style lang="scss">
.app-select {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  border: 1px solid var(--nt-border-0);
  border-radius: 8px;
  background: var(--nt-tile-bg, var(--nt-bg-1));
  color: var(--nt-text-1);
  font-family: inherit;
  line-height: 1.25;
  white-space: nowrap;
  cursor: pointer;
  transition:
    border-color 140ms ease,
    background-color 140ms ease,
    color 140ms ease;
}

.app-select__ico {
  flex: none;
  color: var(--nt-text-2);
}

.app-select__label {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
  text-align: left;
  text-overflow: ellipsis;
}

.app-select__badge {
  flex: none;
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-size: 11px;
  font-weight: 600;
}

.app-select__arrow {
  flex: none;
  color: var(--nt-text-2);
  transition: transform 150ms ease;
}

.app-select--xs {
  height: 26px;
  padding: 0 8px;
  gap: 4px;
  border-radius: 6px;
  font-size: 12px;
}

.app-select--sm {
  height: 32px;
  padding: 0 10px;
  border-radius: 8px;
  font-size: 12.5px;
}

.app-select--md {
  height: 38px;
  padding: 0 12px;
  border-radius: 8px;
  background: var(--nt-bg-1);
  font-size: 13px;
}

.app-select--block {
  display: flex;
  width: 100%;
}

.app-select--pill {
  border-radius: 999px;
}

.app-select--placeholder {
  color: var(--nt-text-3);
}

.app-select--active {
  border-color: var(--nt-border-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.app-select:hover:not(:disabled) {
  border-color: var(--nt-border-strong);
  background: var(--nt-hover-tint, var(--nt-bg-2));
  color: var(--nt-text-0);
}

.app-select:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}

.app-select--open {
  border-color: var(--nt-border-accent);
  color: var(--nt-text-0);
}

.app-select--open .app-select__arrow {
  transform: rotate(180deg);
  color: var(--nt-accent);
}

.app-select:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

/* 弹层菜单容器（蓝图毛玻璃统一令牌，零裸色值） */
.q-menu.app-select-menu {
  min-width: 196px;
  max-width: min(360px, calc(100vw - 24px));
  padding: 0;
  border: 1px solid var(--nt-glass-border, var(--nt-border-strong));
  border-radius: 12px;
  background: var(--nt-glass-bg, var(--nt-bg-2));
  backdrop-filter: blur(var(--nt-blur-md, 16px)) saturate(1.18);
  box-shadow: var(--nt-shadow-depth);
  overflow: hidden;
}

.app-select-pop {
  display: flex;
  flex-direction: column;
  padding: 6px;
  gap: 4px;
}

.app-select-pop__search {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 8px;
  border: 1px solid var(--nt-border-0);
  border-radius: 8px;
  background: var(--nt-data-bg, var(--nt-bg-1));
}

.app-select-pop__search-ico {
  flex: none;
  color: var(--nt-text-3);
}

.app-select-pop__search-input {
  flex: 1 1 auto;
  min-width: 0;
  border: 0;
  background: transparent;
  color: var(--nt-text-0);
  font: inherit;
  font-size: 12.5px;
  outline: none;
}

.app-select-pop__search-input::placeholder {
  color: var(--nt-text-3);
}

.app-select-pop__search:focus-within {
  border-color: var(--nt-border-accent);
}

.app-select-pop__list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 264px;
  overflow-y: auto;
}

.app-select-pop__empty {
  padding: 12px 10px;
  color: var(--nt-text-3);
  font-size: 12px;
  text-align: center;
}

.app-select-opt {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 32px;
  padding: 6px 10px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: var(--nt-text-1);
  font-family: inherit;
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
  transition:
    background-color 120ms ease,
    border-color 120ms ease,
    color 120ms ease;
}

.app-select-opt__ico {
  flex: none;
  color: var(--nt-text-2);
}

.app-select-opt__body {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.app-select-opt__row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.app-select-opt__label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.app-select-opt__badge {
  flex: none;
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-size: 10.5px;
  font-weight: 600;
}

.app-select-opt__cap {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--nt-text-3);
  font-family: var(--nt-font-mono);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}

.app-select-opt__check {
  flex: none;
  color: var(--nt-accent);
}

.app-select-opt--focused,
.app-select-opt:hover:not(:disabled) {
  background: var(--nt-hover-tint, var(--nt-bg-3));
  color: var(--nt-text-0);
}

.app-select-opt--selected {
  border-color: var(--nt-border-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.app-select-opt--selected .app-select-opt__ico {
  color: var(--nt-accent);
}

.app-select-opt:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: -2px;
}

.app-select-opt--disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
</style>
