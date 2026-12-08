<template>
  <Teleport to="body">
    <div
      v-if="visible && row"
      ref="menuRef"
      class="wh-ctx-menu"
      role="menu"
      tabindex="-1"
      :style="menuStyle"
      :aria-label="row.name"
      @keydown.esc.stop.prevent="emit('close')"
      @keydown.down.prevent="moveFocus(1)"
      @keydown.up.prevent="moveFocus(-1)"
      @contextmenu.prevent
    >
      <div class="wh-ctx-menu__header">
        <span class="wh-ctx-menu__title">{{ row.name }}</span>
        <span class="wh-ctx-menu__host cx-num" translate="no">{{ hostOf(row.url) }}</span>
      </div>
      <div class="wh-ctx-menu__divider" role="separator" />
      <template v-for="item in menuItems" :key="item.key">
        <div v-if="item.dividerBefore" class="wh-ctx-menu__divider" role="separator" />
        <button
          type="button"
          role="menuitem"
          class="wh-ctx-menu__item"
          :class="{ 'wh-ctx-menu__item--danger': item.danger }"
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
import type { WebhookRow } from '../../features/webhooks/types';
import { hostOf } from '../../features/connect/format';

export type WebhookContextAction = 'inspect' | 'test' | 'edit' | 'toggle' | 'copyUrl' | 'delete';

type MenuItem = {
  key: WebhookContextAction;
  label: string;
  icon: string;
  danger?: boolean;
  dividerBefore?: boolean;
};

const props = defineProps<{
  visible: boolean;
  x: number;
  y: number;
  row: WebhookRow | null;
}>();

const emit = defineEmits<{
  select: [action: WebhookContextAction, row: WebhookRow];
  close: [];
}>();

const { t } = useI18n();
const menuRef = ref<HTMLElement | null>(null);
const adjustedX = ref(0);
const adjustedY = ref(0);

const menuItems = computed<MenuItem[]>(() => {
  const r = props.row;
  if (!r) return [];
  return [
    { key: 'inspect', label: t('connect.common.inspect'), icon: 'visibility' },
    { key: 'test', label: t('connect.webhooks.testRun'), icon: 'send' },
    { key: 'edit', label: t('connect.webhooks.editAction'), icon: 'edit' },
    {
      key: 'toggle',
      label: r.enabled ? t('connect.common.disable') : t('connect.common.enable'),
      icon: r.enabled ? 'pause_circle' : 'play_circle',
    },
    { key: 'copyUrl', label: t('connect.webhooks.copyUrl'), icon: 'content_copy', dividerBefore: true },
    {
      key: 'delete',
      label: t('connect.common.remove'),
      icon: 'delete',
      danger: true,
      dividerBefore: true,
    },
  ];
});

const menuStyle = computed(() => ({
  left: `${adjustedX.value}px`,
  top: `${adjustedY.value}px`,
}));

function clampPosition() {
  const el = menuRef.value;
  const pad = 8;
  const w = el?.offsetWidth || 216;
  const h = el?.offsetHeight || 240;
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

function selectAction(action: WebhookContextAction) {
  if (!props.row) return;
  emit('select', action, props.row);
  emit('close');
}

watch(
  () => [props.visible, props.x, props.y] as const,
  async ([visible]) => {
    if (visible) {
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
.wh-ctx-menu
  position: fixed
  z-index: 9000
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  min-width: 212px
  max-width: 260px
  padding: var(--nt-space-2)
  background: var(--nt-glass-bg, var(--nt-bg-2))
  backdrop-filter: var(--nt-glass-filter)
  border: 1px solid var(--nt-glass-border, var(--nt-border-2))
  border-radius: var(--nt-radius-l)
  box-shadow: var(--glass-inner-highlight), var(--nt-shadow-depth)
  outline: none

.wh-ctx-menu__header
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-1) var(--nt-space-2)

.wh-ctx-menu__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wh-ctx-menu__host
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.wh-ctx-menu__divider
  height: 1px
  margin: calc(var(--nt-space-1) / 2) 0
  background: var(--nt-border-0)

.wh-ctx-menu__item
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

.wh-ctx-menu__item--danger
  color: var(--nt-danger)

  &:hover,
  &:focus-visible
    background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
    color: var(--nt-danger)
</style>
