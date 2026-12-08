<template>
  <div class="tool-editor-policy-list">
    <div
      v-for="item in toggles"
      :key="item.id"
      class="tool-policy-card"
      :class="{ 'tool-policy-card--locked': isDisabled(item.id) }"
    >
      <q-toggle
        :model-value="Boolean(form[item.id])"
        :disable="isDisabled(item.id)"
        dense
        color="primary"
        class="tool-policy-card__switch"
        @update:model-value="$emit('patch-form', { [item.id]: Boolean($event) })"
      />
      <div class="tool-policy-card__body">
        <span class="tool-policy-card__title">{{ item.title }}</span>
        <span v-if="isDisabled(item.id)" class="tool-policy-card__lock">
          {{ $t('toolsPage.policy.registryMaintained') }}
        </span>
      </div>
      <button type="button" class="app-hint-btn" :aria-label="`${item.title}说明`">
        <q-icon name="error_outline" size="14px" aria-hidden="true" />
        <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
          <div>{{ item.summary }}</div>
          <div v-if="item.impact || item.note" class="q-mt-xs">
            {{ item.impact }}<template v-if="item.note"> {{ item.note }}</template>
          </div>
        </q-tooltip>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { toolPolicyToggles, type ToolPolicyToggleId } from '../../../features/tools/toolEditorCopy';
import type { ToolUpsertInput } from '../../../features/tools/types';

const props = defineProps<{
  form: ToolUpsertInput;
  registryLocked: boolean;
}>();

defineEmits<{ 'patch-form': [p: Record<string, unknown>] }>();

const toggles = computed(() => toolPolicyToggles());

function isDisabled(id: ToolPolicyToggleId): boolean {
  // 「全局启用」始终可改（日常启停入口）；其余目录标记在内置/只读工具上由 registry 维护。
  return id !== 'enabled' && props.registryLocked;
}
</script>
