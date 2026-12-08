<template>
  <AppDialog
    :model-value="open"
    :title="editing ? t('toolsPage.overrideDialog.editTitle') : t('toolsPage.overrideDialog.addTitle')"
    size="md"
    persistent
    :loading="saving"
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="td-override-dialog">
      <div class="td-table-wrap">
        <table class="td-table td-table--form">
          <tbody>
            <tr>
              <th class="schema-form__cell-label" scope="row">
                <span class="schema-form__title">{{ t('toolsPage.overrideDialog.agentLabel') }}</span>
              </th>
              <td class="schema-form__cell-control">
                <q-select
                  :model-value="form.agent_id"
                  dense
                  outlined
                  use-input
                  input-debounce="0"
                  :options="filteredAgentOptions"
                  emit-value
                  map-options
                  options-dense
                  class="td-inline-input"
                  :disable="editing"
                  :loading="agentsLoading"
                  @filter="onFilterAgents"
                  @update:model-value="emitFormPatch({ agent_id: String($event ?? '') })"
                />
              </td>
            </tr>
            <tr>
              <th class="schema-form__cell-label" scope="row">
                <span class="schema-form__title">{{ t('toolsPage.overrideDialog.modeLabel') }}</span>
              </th>
              <td class="schema-form__cell-control">
                <div class="cap-seg" role="group" :aria-label="t('toolsPage.overrideDialog.modeLabel')">
                  <button
                    v-for="opt in modeSegments"
                    :key="opt.value"
                    type="button"
                    :aria-pressed="form.mode === opt.value"
                    @click="emitFormPatch({ mode: opt.value })"
                  >
                    {{ opt.label }}
                  </button>
                </div>
              </td>
            </tr>
            <tr>
              <th class="schema-form__cell-label" scope="row">
                <span class="schema-form__title">{{ t('toolsPage.overrideDialog.confirmLabel') }}</span>
                <p class="schema-form__desc">{{ t('toolsPage.overrideDialog.confirmHint') }}</p>
              </th>
              <td class="schema-form__cell-control">
                <q-toggle
                  :model-value="form.requires_confirmation"
                  dense
                  color="primary"
                  :label="
                    form.requires_confirmation
                      ? t('cap.tools.detail.overrideConfirmYes')
                      : t('cap.tools.detail.overrideConfirmInherit')
                  "
                  @update:model-value="emitFormPatch({ requires_confirmation: Boolean($event) })"
                />
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <section class="td-section">
        <div class="td-section__head">
          <div class="td-section__title-group">
            <h4 class="td-section__title">{{ t('cap.tools.detail.overrideConfigTitle') }}</h4>
            <p class="td-section__hint">{{ t('cap.tools.detail.overrideConfigHint') }}</p>
          </div>
        </div>
        <tool-schema-form
          v-if="hasConfigSchema"
          :schema-json="configSchemaJson!"
          :model-value="form.config_override_json"
          @update:model-value="emitFormPatch({ config_override_json: $event })"
        />
        <tool-key-value-table
          v-else
          :model-value="form.config_override_json"
          :empty-text="t('cap.tools.detail.overrideConfigHint')"
          @update:model-value="emitFormPatch({ config_override_json: $event })"
        />
      </section>
    </div>

    <template #actions>
      <q-btn flat no-caps :label="t('common.cancel')" @click="$emit('update:open', false)" />
      <q-btn
        no-caps
        unelevated
        color="primary"
        :label="t('common.save')"
        :loading="saving"
        :disable="!form.agent_id"
        @click="$emit('save')"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import ToolSchemaForm from './ToolSchemaForm.vue';
import ToolKeyValueTable from './ToolKeyValueTable.vue';
import { overrideModeShortLabel } from './toolUi';
import type { ToolOverrideForm } from '../../stores/tools/toolDetail';

const props = defineProps<{
  open: boolean;
  form: ToolOverrideForm;
  editing: boolean;
  saving: boolean;
  agentOptions: { label: string; value: string }[];
  agentsLoading?: boolean;
  configSchemaJson?: string;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  save: [];
  'update:form': [value: ToolOverrideForm];
}>();

const { t } = useI18n();
const agentKeyword = ref('');

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) agentKeyword.value = '';
  },
);

const filteredAgentOptions = computed(() => {
  const kw = agentKeyword.value.trim().toLowerCase();
  if (!kw) return props.agentOptions;
  return props.agentOptions.filter((o) => o.label.toLowerCase().includes(kw) || o.value.toLowerCase().includes(kw));
});

function onFilterAgents(val: string, update: (fn: () => void) => void) {
  update(() => {
    agentKeyword.value = val;
  });
}

const modeSegments = computed(() => [
  { value: 'inherit', label: overrideModeShortLabel('inherit') },
  { value: 'allow', label: overrideModeShortLabel('allow') },
  { value: 'deny', label: overrideModeShortLabel('deny') },
]);

const hasConfigSchema = computed(() => {
  try {
    const s = JSON.parse(props.configSchemaJson || '{}') as { properties?: Record<string, unknown> };
    return Boolean(s.properties && Object.keys(s.properties).length > 0);
  } catch {
    return false;
  }
});

function emitFormPatch(patch: Partial<ToolOverrideForm>) {
  emit('update:form', { ...props.form, ...patch });
}
</script>
