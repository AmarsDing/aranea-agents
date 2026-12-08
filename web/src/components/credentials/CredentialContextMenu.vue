<template>
  <Teleport to="body">
    <div
      v-if="visible && row"
      ref="menuRef"
      class="cred-ctx-menu"
      role="menu"
      tabindex="-1"
      :style="menuStyle"
      :aria-label="row.name"
      @keydown.esc.stop.prevent="emit('close')"
      @keydown.down.prevent="moveFocus(1)"
      @keydown.up.prevent="moveFocus(-1)"
      @contextmenu.prevent
    >
      <div class="cred-ctx-menu__header">
        <span class="cred-ctx-menu__title">{{ row.name }}</span>
        <span class="cred-ctx-menu__site cx-num" translate="no">{{ row.site }}</span>
      </div>
      <div class="cred-ctx-menu__divider" role="separator" />
      <template v-for="item in menuItems" :key="item.key">
        <div v-if="item.dividerBefore" class="cred-ctx-menu__divider" role="separator" />
        <button
          type="button"
          role="menuitem"
          class="cred-ctx-menu__item"
          :class="{ 'cred-ctx-menu__item--danger': item.danger }"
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
import type { CredentialRow } from '../../features/credentials/types';
import { isSafeHttpUrl } from '../../features/credentials/credentialUi';

export type CredentialContextAction =
  | 'inspect'
  | 'edit'
  | 'rotate'
  | 'copySite'
  | 'copyUsername'
  | 'openUrl'
  | 'delete';

type MenuItem = {
  key: CredentialContextAction;
  label: string;
  icon: string;
  danger?: boolean;
  dividerBefore?: boolean;
};

const props = defineProps<{
  visible: boolean;
  x: number;
  y: number;
  row: CredentialRow | null;
}>();

const emit = defineEmits<{
  select: [action: CredentialContextAction, row: CredentialRow];
  close: [];
}>();

const { t } = useI18n();
const menuRef = ref<HTMLElement | null>(null);
const adjustedX = ref(0);
const adjustedY = ref(0);

const menuItems = computed<MenuItem[]>(() => {
  const r = props.row;
  if (!r) return [];
  const items: MenuItem[] = [
    { key: 'inspect', label: t('connect.common.inspect'), icon: 'visibility' },
    { key: 'edit', label: t('connect.credentials.editAction'), icon: 'edit' },
    { key: 'rotate', label: t('connect.credentials.rotate'), icon: 'key' },
    { key: 'copySite', label: t('connect.credentials.copySite'), icon: 'content_copy', dividerBefore: true },
  ];
  if (r.username) {
    items.push({ key: 'copyUsername', label: t('connect.credentials.copyUsername'), icon: 'person' });
  }
  if (isSafeHttpUrl(r.url)) {
    items.push({ key: 'openUrl', label: t('connect.credentials.openUrl'), icon: 'open_in_new' });
  }
  items.push({
    key: 'delete',
    label: t('connect.common.remove'),
    icon: 'delete',
    danger: true,
    dividerBefore: true,
  });
  return items;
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

function selectAction(action: CredentialContextAction) {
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
.cred-ctx-menu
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

.cred-ctx-menu__header
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-1) var(--nt-space-2)

.cred-ctx-menu__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-ctx-menu__site
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cred-ctx-menu__divider
  height: 1px
  margin: calc(var(--nt-space-1) / 2) 0
  background: var(--nt-border-0)

.cred-ctx-menu__item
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

.cred-ctx-menu__item--danger
  color: var(--nt-danger)

  &:hover,
  &:focus-visible
    background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
    color: var(--nt-danger)
</style>
