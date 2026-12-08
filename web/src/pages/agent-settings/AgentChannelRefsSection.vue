<template>
  <section class="settings-section">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">{{ t('agentSettings.channelRefsTitle') }}</span>
        </div>
        <p class="settings-section__hint">{{ t('agentSettings.channelRefsHint') }}</p>
      </div>
    </div>

    <div v-if="loading" class="text-center q-pa-md">
      <q-spinner-dots size="28px" color="primary" />
    </div>

    <q-banner v-else-if="loadError" rounded role="alert" class="bg-negative text-white">
      {{ loadError }}
      <template #action>
        <q-btn flat color="white" :label="t('agentSettings.retry')" @click="reload" />
      </template>
    </q-banner>

    <div v-else-if="refs.length === 0" class="settings-placeholder-banner q-pa-md">
      {{ t('agentSettings.noChannelRefs') }}
    </div>

    <q-list v-else dense separator class="app-glass-list">
      <q-item v-for="ch in refs" :key="ch.id" clickable @click="openChannels">
        <q-item-section>
          <q-item-label>{{ ch.name || ch.key }}</q-item-label>
          <q-item-label caption>{{ channelTypeLabel(ch) }} · {{ ch.key }}</q-item-label>
        </q-item-section>
        <q-item-section side>
          <q-icon name="chevron_right" />
        </q-item-section>
      </q-item>
    </q-list>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { useAgentChannelRefs } from '../../features/agents/useAgentChannelRefs';

const props = defineProps<{
  agentId: string;
  agentKey: string;
}>();

const { t } = useI18n();

const { refs, loading, loadError, channelTypeLabel, openChannels, reload } = useAgentChannelRefs(
  () => props.agentId,
  () => props.agentKey,
);
</script>
