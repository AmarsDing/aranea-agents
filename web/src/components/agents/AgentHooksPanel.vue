<template>
  <div class="agent-hooks-panel">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">{{ t('agentAssembly.hooksTitle') }}</span>
        </div>
        <!-- eslint-disable-next-line vue/no-v-html -- trusted i18n HTML hint -->
        <p class="settings-section__hint" v-html="t('hooksPage.agentPanel.hint')" />
      </div>
      <div class="settings-section__actions">
        <q-btn
          outline
          dense
          no-caps
          icon="open_in_new"
          :label="t('hooksPage.agentPanel.btnGlobalHooks')"
          :to="{ name: 'hooks' }"
        />
      </div>
    </div>

    <q-banner v-if="loadError" rounded class="app-page-error-banner q-mb-md">
      {{ loadError }}
      <template #action>
        <q-btn flat dense :label="t('hooksPage.agentPanel.retry')" class="text-white" @click="reload" />
      </template>
    </q-banner>

    <HooksTable
      variant="agent"
      :rows="scopedRows"
      :loading="loading"
      :toggling-id="togglingId"
      @edit="openEdit"
      @toggle-enabled="toggleEnabled"
      @remove="confirmRemove"
    />

    <q-expansion-item
      v-model="editorExpanded"
      dense-toggle
      icon="add"
      :label="t('hooksPage.agentPanel.expansionCreate')"
      default-opened
    >
      <div class="app-dialog-section agent-hooks-panel__create q-pa-md q-mt-sm">
        <div class="app-form-field-grid app-form-field-grid--2col q-mb-md">
          <q-input
            v-model="draftName"
            dense
            outlined
            clearable
            :label="t('hooksPage.fieldName')"
            :hint="t('hooksPage.agentPanel.nameHint')"
          />
          <q-toggle v-model="draftEnabled" :label="t('hooksPage.fieldEnabled')" />
        </div>
        <callback-editor
          v-model="draftRule"
          v-model:sort-order="draftSort"
          v-model:valid="draftValid"
          :agent-id="agentId"
          :agent-key="agentKey"
          lock-agent-id
          :tool-options="toolOptions"
          :loading-tool-options="loadingToolOptions"
          :enabled-tool-keys="enabledToolKeys"
        />
        <div class="row justify-end q-mt-md">
          <q-btn
            color="primary"
            unelevated
            :label="t('hooksPage.agentPanel.btnCreate')"
            :loading="saving"
            :disable="!draftValid"
            @click="createScopedHook"
          />
        </div>
      </div>
    </q-expansion-item>

    <div v-if="globalRows.length" class="settings-subsection settings-subsection--flat q-mt-lg">
      <div class="settings-subsection__head">
        <div>
          <div class="settings-subsection__title">{{ t('hooksPage.agentPanel.globalSectionTitle') }}</div>
          <p class="settings-subsection__hint">{{ t('hooksPage.agentPanel.globalSectionCaption') }}</p>
        </div>
      </div>
      <HooksTable variant="agent" readonly :rows="globalRows" :loading="loading" />
    </div>

    <app-dialog
      v-model="editOpen"
      :title="t('hooksPage.agentPanel.dialogTitleEdit')"
      icon="call_split"
      size="md"
      persistent
      :loading="saving"
    >
      <div class="app-form-field-grid app-form-field-grid--2col q-mb-md">
        <q-input v-model="editName" dense outlined :label="t('hooksPage.fieldName')" />
        <q-toggle v-model="editEnabled" :label="t('hooksPage.fieldEnabled')" />
      </div>
      <callback-editor
        v-if="editRow"
        v-model="editRule"
        v-model:sort-order="editSort"
        v-model:valid="editValid"
        :agent-id="agentId"
        :agent-key="agentKey"
        lock-agent-id
        :tool-options="toolOptions"
        :loading-tool-options="loadingToolOptions"
        :enabled-tool-keys="enabledToolKeys"
      />
      <template #actions>
        <q-btn flat no-caps :label="t('hooksPage.btnCancel')" @click="editOpen = false" />
        <q-btn
          color="primary"
          unelevated
          no-caps
          :label="t('hooksPage.btnSave')"
          :loading="saving"
          :disable="!editValid"
          @click="saveEdit"
        />
      </template>
    </app-dialog>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import CallbackEditor from '../hooks/CallbackEditor.vue';
import HooksTable from '../hooks/HooksTable.vue';
import AppDialog from '../common/AppDialog.vue';
import { useAgentHooksPanel } from '../../features/agents/useAgentHooksPanel';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    agentId: string;
    agentKey: string;
    toolOptions?: { label: string; value: string }[];
    loadingToolOptions?: boolean;
  }>(),
  {
    toolOptions: undefined,
    loadingToolOptions: false,
  },
);

const {
  loading,
  saving,
  loadError,
  scopedRows,
  globalRows,
  editorExpanded,
  draftRule,
  draftSort,
  draftName,
  draftEnabled,
  editOpen,
  editRow,
  editRule,
  editSort,
  editName,
  editEnabled,
  togglingId,
  draftValid,
  editValid,
  enabledToolKeys,
  createScopedHook,
  openEdit,
  saveEdit,
  toggleEnabled,
  confirmRemove,
  reload,
} = useAgentHooksPanel(
  () => props.agentId,
  () => props.agentKey,
);
</script>
