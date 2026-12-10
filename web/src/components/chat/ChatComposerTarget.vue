<template>
  <!-- 对话页「交给谁」触发胶囊：弹层统一采用全平台公共 AppTargetPickerPopover 级联对象选择面板 -->
  <span class="cct">
    <button
      type="button"
      class="composer-model-btn cct-pill"
      :class="{ 'composer-model-btn--open': open, [`cct-pill--${effectiveTone}`]: true }"
      :aria-label="t('chat.to.label')"
      :aria-expanded="open"
      data-test="composer-target"
    >
      <span class="cct-pill__dot" aria-hidden="true" />
      <span class="composer-model-btn__name">{{ pillLabel }}</span>
      <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
      <q-tooltip v-if="!open" :delay="350">{{ t('chat.to.label') }} · {{ pillLabel }}</q-tooltip>

      <q-menu
        ref="menuRef"
        v-model="open"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="composer-model-menu tk-pick"
        @before-show="onBeforeShow"
        @hide="onHide"
        @click.stop
      >
        <AppTargetPickerPopover
          ref="pickerRef"
          :selected-key="selectedPickerKey"
          :project="target.kind === 'tool' ? target.project : ''"
          @pick="onPick"
        />
      </q-menu>
    </button>
    <AppHintTip v-if="target.kind !== 'spirit'" :text="hint" />
  </span>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import type { QMenu } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../common/AppHintTip.vue';
import AppTargetPickerPopover from '../common/AppTargetPickerPopover.vue';
import { SPIRIT_TARGET, toolTargetOf, type ComposerTarget } from '../../features/chat/composerTarget';
import { SPIRIT_AGENT_KEY } from '../../features/spirit/types';
import { useDispatchCatalog } from '../../features/tasks/useDispatchCatalog';
import type { Recipient } from '../../features/today/command';

export interface CurrentConversationOwner {
  kind: 'agent' | 'team';
  id: string;
  key: string;
  name: string;
}

const props = defineProps<{
  target: ComposerTarget;
  currentOwner?: CurrentConversationOwner | null;
}>();

const emit = defineEmits<{
  'update:target': [value: ComposerTarget];
}>();

const { t } = useI18n();
const { catalog, ensureCatalog } = useDispatchCatalog();

const open = ref(false);
const menuRef = ref<QMenu | null>(null);
const pickerRef = ref<{ focusSearch: () => void; closeFlyoutNow: () => void } | null>(null);

const isNonSpiritOwner = computed(() =>
  Boolean(props.currentOwner?.id && props.currentOwner.key !== SPIRIT_AGENT_KEY),
);

const effectiveTone = computed(() => {
  if (props.target.kind !== 'spirit') return props.target.kind;
  return isNonSpiritOwner.value ? props.currentOwner!.kind : 'spirit';
});

const pillLabel = computed(() => {
  if (props.target.kind !== 'spirit') return props.target.name;
  if (isNonSpiritOwner.value) return props.currentOwner!.name;
  return t('chat.to.spirit');
});

const selectedPickerKey = computed(() => {
  if (props.target.kind === 'tool') return `tool:${props.target.agentKey}`;
  if (props.target.kind === 'flow') return `flow:${props.target.graphId}`;
  if (props.target.kind === 'agent' || props.target.kind === 'team') {
    return `${props.target.kind}:${props.target.id}`;
  }
  if (isNonSpiritOwner.value) {
    return `${props.currentOwner!.kind}:${props.currentOwner!.id}`;
  }
  return 'spirit';
});

const hint = computed(() => {
  const who = props.target.kind === 'spirit' ? '' : props.target.name;
  return props.target.kind === 'tool' ? t('chat.to.toolHint', { who }) : t('chat.to.peerHint', { who });
});

function closeMenu() {
  open.value = false;
  menuRef.value?.hide?.();
}

function onBeforeShow() {
  void ensureCatalog();
  pickerRef.value?.focusSearch();
}

function onHide() {
  pickerRef.value?.closeFlyoutNow();
}

function isSpiritRecipient(r: Recipient): boolean {
  return (
    r.kind === 'agent' &&
    (r.key === SPIRIT_AGENT_KEY || r.key === 'spirit' || Boolean(catalog.value?.spirit && r.id === catalog.value.spirit.recipient.id))
  );
}

function onPick(r: Recipient) {
  if (r.kind === 'flow') {
    emit('update:target', {
      kind: 'flow',
      graphId: r.id,
      name: r.name,
      inputKeys: r.flowInputKeys?.length ? r.flowInputKeys : ['user_input', 'input'],
      requiredFields: r.flowRequiredFields ?? [],
      state: r.flowState ? { ...r.flowState } : {},
    });
    closeMenu();
    return;
  }

  if (r.kind === 'tool') {
    const toolEntry = catalog.value?.tools.find((item) => item.recipient.key === r.key);
    const projects = catalog.value?.projects ?? [];
    const built = toolEntry
      ? toolTargetOf(toolEntry.raw, projects)
      : {
          kind: 'tool' as const,
          agentKey: r.key,
          name: r.name,
          presetId: '',
          project: r.project || projects[0]?.name || '',
          workspaceMode: '',
          permission: '',
          permissionModes: [] as string[],
          model: '',
          effort: '',
        };
    if (r.project) built.project = r.project;
    emit('update:target', built);
    closeMenu();
    return;
  }

  // 若选回当前会话自身归属者（默认精灵会话下选精灵，或某同事会话下选该同事），恢复直聊当前会话
  if (isNonSpiritOwner.value) {
    if (r.kind === props.currentOwner!.kind && r.id === props.currentOwner!.id) {
      emit('update:target', SPIRIT_TARGET);
      closeMenu();
      return;
    }
  } else if (isSpiritRecipient(r)) {
    emit('update:target', SPIRIT_TARGET);
    closeMenu();
    return;
  }

  emit('update:target', { kind: r.kind, id: r.id, key: r.key, name: r.name });
  closeMenu();
}
</script>

<style scoped lang="sass">
.cct
  display: inline-flex
  align-items: center
  gap: 2px

.cct-pill
  gap: 6px

  &__dot
    width: 6px
    height: 6px
    border-radius: var(--nt-radius-pill)
    background: var(--nt-accent)
    flex: none

  &--tool .cct-pill__dot
    background: var(--nt-success)

  &--flow .cct-pill__dot
    background: var(--nt-warn)

  &--agent .cct-pill__dot,
  &--team .cct-pill__dot
    background: var(--nt-ai)
</style>
