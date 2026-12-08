<template>
  <div class="settings-grid settings-grid--wide memory-tab">
    <skills-tab-nav :items="navItems" :active-id="activeId" @select="selectSection" />

    <section :id="MEMORY_SECTION_IDS.overview" class="settings-section">
      <div class="section-heading">
        <div class="section-heading__main">
          <div class="section-title">
            <span class="section-title__text">记忆总开关</span>
          </div>
          <p class="settings-section__hint">关闭后禁用 Memory 工具、L0–L4 Prompt 注入与 Turn 后自动巩固。</p>
        </div>
        <q-toggle v-model="config.memory.enabled" label="启用记忆" />
      </div>

      <div class="settings-subsection settings-subsection--flat">
        <div class="settings-subsection__head">
          <div>
            <div class="settings-subsection__title">{{ $t('agentSettings.knowledgeGroundedTitle') }}</div>
            <p class="settings-subsection__hint">{{ $t('agentSettings.knowledgeGroundedHint') }}</p>
          </div>
          <q-toggle v-model="config.knowledge.grounded_only" :label="$t('agentSettings.knowledgeGroundedEnable')" />
        </div>
      </div>
    </section>

    <memory-heartbeat-section v-model:config="config" :memory-layers-disabled="memoryLayersDisabled" />

    <memory-level-section
      v-model:config="config"
      :section-ids="MEMORY_SECTION_IDS"
      :truncate-strategy-options="truncateStrategyOptions"
      :snapshot-mode-options="snapshotModeOptions"
      :memory-scope-options="memoryScopeOptions"
      :pii-policy-options="piiPolicyOptions"
      :memory-layers-disabled="memoryLayersDisabled"
      @open-evolution-tab="$emit('open-evolution-tab')"
    />
  </div>
</template>

<script setup lang="ts">
const config = defineModel<AgentRuntimeConfigForm>('config', { required: true });
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { AgentRuntimeConfigForm } from '../../features/agents/agentRuntimeConfig';
import MemoryHeartbeatSection from '../../components/agents/MemoryHeartbeatSection.vue';
import MemoryLevelSection from '../../components/agents/MemoryLevelSection.vue';
import SkillsTabNav from '../../components/agents/SkillsTabNav.vue';
import { useSkillsTabNav } from '../../features/agents/useSkillsTabNav';

const { t } = useI18n();

const MEMORY_SECTION_IDS = {
  overview: 'memory-section-overview',
  l0: 'memory-section-l0',
  l1: 'memory-section-l1',
  l2: 'memory-section-l2',
  l3: 'memory-section-l3',
  l4: 'memory-section-l4',
  legacy: 'memory-section-legacy',
} as const;

const { activeId, selectSection } = useSkillsTabNav([
  MEMORY_SECTION_IDS.overview,
  MEMORY_SECTION_IDS.l0,
  MEMORY_SECTION_IDS.l1,
  MEMORY_SECTION_IDS.l2,
  MEMORY_SECTION_IDS.l3,
  MEMORY_SECTION_IDS.l4,
  MEMORY_SECTION_IDS.legacy,
]);

const navItems = computed(() => [
  { id: MEMORY_SECTION_IDS.overview, label: t('agentAssembly.memoryNavOverview') },
  { id: MEMORY_SECTION_IDS.l0, label: t('agentAssembly.memoryNavL0') },
  { id: MEMORY_SECTION_IDS.l1, label: t('agentAssembly.memoryNavL1') },
  { id: MEMORY_SECTION_IDS.l2, label: t('agentAssembly.memoryNavL2') },
  { id: MEMORY_SECTION_IDS.l3, label: t('agentAssembly.memoryNavL3') },
  { id: MEMORY_SECTION_IDS.l4, label: t('agentAssembly.memoryNavL4') },
  { id: MEMORY_SECTION_IDS.legacy, label: t('agentAssembly.memoryNavLegacy') },
]);

defineProps<{
  truncateStrategyOptions: { label: string; value: string }[];
  snapshotModeOptions: { label: string; value: string }[];
  memoryScopeOptions: { label: string; value: string }[];
  piiPolicyOptions: { label: string; value: string }[];
}>();

defineEmits<{
  'open-evolution-tab': [];
}>();

const memoryLayersDisabled = computed(() => !config.value.memory.enabled);
</script>
