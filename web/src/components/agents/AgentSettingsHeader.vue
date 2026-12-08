<template>
  <header class="agent-settings-header settings-header">
    <div class="settings-header__left">
      <q-btn
        flat
        round
        dense
        icon="arrow_back"
        class="header-icon-btn"
        :aria-label="$t('agentAssembly.backLabel')"
        @click="$emit('back')"
      >
        <q-tooltip>{{ $t('agentAssembly.backLabel') }}</q-tooltip>
      </q-btn>

      <button
        type="button"
        class="settings-header__avatar-wrap"
        :aria-label="$t('agentSettings.header.avatarTip')"
        @click="$emit('change-avatar')"
      >
        <agent-avatar-q
          :key="`${agent.id}:${agent.icon ?? ''}`"
          size="48px"
          avatar-class="settings-avatar"
          :icon="agent.icon"
          :alt="agent.display_name || 'Agent 设置'"
        />
        <span class="settings-header__avatar-edit" aria-hidden="true">
          <q-icon name="photo_camera" size="13px" />
        </span>
        <q-tooltip>{{ $t('agentSettings.header.avatarTip') }}</q-tooltip>
      </button>

      <div class="settings-header__identity">
        <div class="settings-header__title-row">
          <h1 class="settings-header__name">{{ agent.display_name || 'Agent 设置' }}</h1>
          <KindBadge :kind="agent.kind" />
          <AppStatusChip :status="agent.status" />
          <span class="settings-chip">{{ promptModeLabel(agent.system_prompt_mode) }}</span>
          <span v-if="showEvolving" class="settings-chip settings-chip--ai">
            <q-icon name="auto_awesome" size="12px" aria-hidden="true" />
            <span>{{ $t('agentSettings.header.evolving') }}</span>
          </span>
        </div>

        <div v-if="cleanKey || modelSlug" class="settings-header__meta">
          <button
            v-if="cleanKey"
            type="button"
            class="settings-header__key"
            translate="no"
            :title="$t('agentAssembly.copyKeyTip')"
            @click="$emit('copy-key')"
          >
            <span>{{ cleanKey }}</span>
            <q-icon name="content_copy" size="12px" aria-hidden="true" />
          </button>
          <span v-if="cleanKey && modelSlug" class="settings-header__sep" aria-hidden="true">·</span>
          <span v-if="modelSlug" class="settings-header__model" translate="no">{{ modelSlug }}</span>
        </div>
      </div>
    </div>

    <div class="settings-header__actions">
      <span v-if="dirty" class="settings-dirty" role="status" aria-live="polite">
        <span class="settings-dirty__dot" aria-hidden="true" />
        <span>{{ $t('agentAssembly.dirty') }}</span>
      </span>

      <q-btn
        outline
        no-caps
        color="primary"
        icon="visibility"
        :label="$t('agentSettings.header.prompt')"
        class="settings-action"
        @click="$emit('open-prompt')"
      />
      <q-btn
        outline
        no-caps
        icon="tune"
        :label="$t('agentSettings.header.advanced')"
        class="settings-action settings-action--muted"
        @click="$emit('open-advanced')"
      />
      <q-btn
        flat
        round
        dense
        :icon="favorite ? 'star' : 'star_border'"
        :class="['header-icon-btn', { 'header-icon-btn--starred': favorite }]"
        :aria-label="favorite ? $t('agentAssembly.favoriteRemove') : $t('agentAssembly.favoriteAdd')"
        :aria-pressed="favorite"
        @click="$emit('toggle-favorite')"
      >
        <q-tooltip>{{ favorite ? $t('agentAssembly.favoriteRemove') : $t('agentAssembly.favoriteAdd') }}</q-tooltip>
      </q-btn>
      <q-btn
        color="primary"
        unelevated
        no-caps
        icon="save"
        :label="$t('agentSettings.header.save')"
        :class="['settings-save', { 'settings-save--dirty': dirty }]"
        :loading="saving"
        :disable="!agent.id"
        @click="$emit('save')"
      />
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { Agent } from '../../features/agents/types';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';
import KindBadge from './KindBadge.vue';
import { promptModeLabel } from './agentUi';
import AppStatusChip from '../common/AppStatusChip.vue';

const props = defineProps<{
  agent: Agent;
  showEvolving: boolean;
  favorite: boolean;
  saving: boolean;
  /** 有未保存的改动：头部给出提示，避免切走后才发现没存 */
  dirty?: boolean;
}>();

/** 过滤误写入的相对路径式 agent_key（如 `./`），避免副标题出现怪字符串 */
const cleanKey = computed(() => {
  const key = String(props.agent.agent_key ?? '').trim();
  if (!key || /^\.{1,2}(\/.*)?$/.test(key) || /[\\/]/.test(key)) return '';
  return key;
});

const modelSlug = computed(() => {
  const provider = String(props.agent.provider ?? '').trim();
  const model = String(props.agent.model ?? '').trim();
  if (provider && model) return `${provider} / ${model}`;
  return provider || model || '';
});

defineEmits<{
  back: [];
  'change-avatar': [];
  'copy-key': [];
  'open-prompt': [];
  'open-advanced': [];
  'toggle-favorite': [];
  save: [];
}>();
</script>
