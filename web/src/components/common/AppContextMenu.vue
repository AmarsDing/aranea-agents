<template>
  <Teleport to="body">
    <div
      v-if="visible && items.length > 0"
      ref="menuRef"
      class="app-ctx-menu"
      role="menu"
      tabindex="-1"
      :style="menuStyle"
      :aria-label="title || undefined"
      @keydown.esc.stop.prevent="emit('close')"
      @keydown.down.prevent="moveFocus(1)"
      @keydown.up.prevent="moveFocus(-1)"
      @keydown.home.prevent="focusEdge(0)"
      @keydown.end.prevent="focusEdge(-1)"
      @contextmenu.prevent
    >
      <template v-if="title">
        <div class="app-ctx-menu__header">
          <span class="app-ctx-menu__title">{{ title }}</span>
          <span v-if="meta" class="app-ctx-menu__meta">{{ meta }}</span>
        </div>
        <div class="app-ctx-menu__divider" role="separator" />
      </template>
      <template v-for="item in items" :key="item.key">
        <div v-if="item.dividerBefore" class="app-ctx-menu__divider" role="separator" />
        <button
          type="button"
          role="menuitem"
          class="app-ctx-menu__item"
          :class="{ 'app-ctx-menu__item--danger': item.danger }"
          :disabled="item.disabled"
          @click="onSelect(item)"
        >
          <q-icon v-if="item.icon" :name="item.icon" size="16px" aria-hidden="true" />
          <span class="app-ctx-menu__label">{{ item.label }}</span>
        </button>
      </template>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';

export interface AppContextMenuItem {
  key: string;
  label: string;
  icon?: string;
  danger?: boolean;
  disabled?: boolean;
  dividerBefore?: boolean;
}

const props = defineProps<{
  visible: boolean;
  x: number;
  y: number;
  title?: string;
  meta?: string;
  items: AppContextMenuItem[];
}>();

const emit = defineEmits<{
  select: [key: string];
  close: [];
}>();

const menuRef = ref<HTMLElement | null>(null);
const adjustedX = ref(0);
const adjustedY = ref(0);
let previousFocus: HTMLElement | null = null;

const menuStyle = computed(() => ({
  left: `${adjustedX.value}px`,
  top: `${adjustedY.value}px`,
}));

function clampPosition() {
  const el = menuRef.value;
  if (!el) return;
  const pad = 8;
  const rect = el.getBoundingClientRect();
  const maxX = Math.max(pad, window.innerWidth - rect.width - pad);
  const maxY = Math.max(pad, window.innerHeight - rect.height - pad);
  adjustedX.value = Math.min(Math.max(pad, props.x), maxX);
  adjustedY.value = Math.min(Math.max(pad, props.y), maxY);
}

function onPointerDown(e: MouseEvent) {
  if (!props.visible) return;
  const target = e.target as Node | null;
  if (target && menuRef.value?.contains(target)) return;
  emit('close');
}

function onScrollOrResize() {
  if (props.visible) emit('close');
}

function enabledButtons(): HTMLButtonElement[] {
  const list = menuRef.value?.querySelectorAll<HTMLButtonElement>('button[role="menuitem"]:not(:disabled)');
  return list ? Array.from(list) : [];
}

function moveFocus(delta: number) {
  const buttons = enabledButtons();
  if (!buttons.length) return;
  const idx = buttons.findIndex((btn) => btn === document.activeElement);
  const nextIdx = idx < 0 ? (delta > 0 ? 0 : buttons.length - 1) : (idx + delta + buttons.length) % buttons.length;
  buttons[nextIdx]?.focus();
}

function focusEdge(edge: 0 | -1) {
  const buttons = enabledButtons();
  if (!buttons.length) return;
  (edge === 0 ? buttons[0] : buttons[buttons.length - 1])?.focus();
}

function onSelect(item: AppContextMenuItem) {
  if (item.disabled) return;
  emit('select', item.key);
  emit('close');
}

watch(
  () => [props.visible, props.x, props.y, props.items.length] as const,
  async ([visible, , , count]) => {
    if (visible && count > 0) {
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
.app-ctx-menu
  position: fixed
  z-index: 9000
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 204px
  max-width: 268px
  padding: var(--nt-space-2)
  background: var(--nt-glass-bg, var(--nt-bg-2))
  backdrop-filter: var(--nt-glass-filter)
  border: 1px solid var(--nt-glass-border, var(--nt-border-2))
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)
  outline: none

.app-ctx-menu__header
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-1) var(--nt-space-2)

.app-ctx-menu__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.app-ctx-menu__meta
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  font-variant-numeric: tabular-nums
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.app-ctx-menu__divider
  height: 1px
  margin: calc(var(--nt-space-1) / 2) 0
  background: var(--nt-border-0)

.app-ctx-menu__item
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

  &:hover:not(:disabled),
  &:focus-visible:not(:disabled)
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)
    outline: none

  &:focus-visible:not(:disabled)
    box-shadow: inset 0 0 0 1px var(--nt-warn)

  &:disabled
    opacity: 0.45
    cursor: not-allowed

.app-ctx-menu__label
  flex: 1
  min-width: 0
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.app-ctx-menu__item--danger
  color: var(--nt-danger)

  &:hover:not(:disabled),
  &:focus-visible:not(:disabled)
    background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
    color: var(--nt-danger)
</style>
