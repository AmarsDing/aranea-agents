<template>
  <q-page :class="['graph-workbench graph-editor-page', { 'is-dark': isDark }]">
    <div class="graph-editor-page__toolbar graph-workbench__toolbar">
      <q-btn flat dense round icon="arrow_back" :aria-label="t('graphs.editorBack')" @click="goBack" />
      <div class="graph-workbench__toolbar-meta">
        <div class="graph-editor-page__title">
          {{ isNew ? t('graphs.editorNewTitle') : graphDef.name || t('graphs.editorEditTitle') }}
        </div>
        <div class="graph-workbench__subtitle">
          {{
            isNew
              ? t('graphs.editorNewSubtitle')
              : t('graphs.editorMetaSubtitle', { version: graphDef.version || 0, count: graphDef.nodes.length })
          }}
        </div>
      </div>
      <q-space />

      <!-- P0-2：编辑操作组（撤销/重做 + 校验状态） -->
      <div class="graph-editor-page__toolbar-group">
        <q-btn
          flat
          dense
          round
          icon="undo"
          :disable="!canUndo"
          :aria-label="t('graphs.editorUndoTooltip')"
          @click="undo"
        >
          <q-tooltip>{{ t('graphs.editorUndoTooltip') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          icon="redo"
          :disable="!canRedo"
          :aria-label="t('graphs.editorRedoTooltip')"
          @click="redo"
        >
          <q-tooltip>{{ t('graphs.editorRedoTooltip') }}</q-tooltip>
        </q-btn>
      </div>

      <q-chip v-if="dirty" dense square class="graph-workbench__dirty-chip">{{ t('graphs.editorUnsaved') }}</q-chip>
      <q-btn
        v-if="validationIssues.length > 0"
        flat
        dense
        no-caps
        :class="[
          'graph-editor-page__validation-btn',
          validationErrorCount > 0
            ? 'graph-editor-page__validation-btn--error'
            : 'graph-editor-page__validation-btn--warning',
          { 'graph-editor-page__validation-btn--active': validationPanelOpen },
        ]"
        @click="toggleValidationPanel"
      >
        <q-icon :name="validationErrorCount > 0 ? 'error' : 'warning'" size="14px" class="q-mr-xs" />
        <span v-if="validationErrorCount > 0">{{
          t('graphs.validationFailedCount', { n: validationErrorCount })
        }}</span>
        <span v-else>{{ t('graphs.validationWarningsCount', { n: validationWarningCount }) }}</span>
        <q-tooltip>{{ t('graphs.validationPanelTitle') }}</q-tooltip>
      </q-btn>
      <q-chip v-else dense square class="graph-editor-page__validation-pass">
        <q-icon name="check_circle" size="13px" class="q-mr-xs" />{{ t('graphs.validationPassed') }}
      </q-chip>

      <q-separator vertical class="graph-editor-page__toolbar-sep" />

      <!-- P0-2：文件操作组（导入/导出/布局/版本/模板） -->
      <div class="graph-editor-page__toolbar-group">
        <q-btn
          v-if="graphDef.id"
          flat
          dense
          round
          icon="download"
          :aria-label="t('graphs.editorExportJson')"
          @click="exportCurrentGraph"
        >
          <q-tooltip>{{ t('graphs.editorExportJson') }}</q-tooltip>
        </q-btn>
        <q-btn flat dense round icon="upload" :aria-label="t('graphs.editorImportJson')" @click="triggerImport">
          <q-tooltip>{{ t('graphs.editorImportJson') }}</q-tooltip>
        </q-btn>
        <q-btn flat dense round icon="account_tree" :aria-label="t('graphs.editorAutoLayout')" @click="autoLayout">
          <q-tooltip>{{ t('graphs.editorAutoLayout') }}</q-tooltip>
        </q-btn>
        <q-btn
          v-if="graphDef.id"
          flat
          dense
          round
          icon="restore"
          :aria-label="t('graphs.editorVersionHistory')"
          @click="openVersionDialog"
        >
          <q-tooltip>{{ t('graphs.editorVersionHistory') }}</q-tooltip>
        </q-btn>
        <q-btn
          v-if="graphDef.id"
          flat
          dense
          round
          icon="bookmark_add"
          :aria-label="t('graphs.editorSaveAsTemplate')"
          @click="openTemplateDialog"
        >
          <q-tooltip>{{ t('graphs.editorSaveAsTemplate') }}</q-tooltip>
        </q-btn>
      </div>

      <q-separator vertical class="graph-editor-page__toolbar-sep" />

      <!-- P0-5：State Schema 抽屉入口 -->
      <q-btn
        flat
        dense
        round
        icon="schema"
        :aria-label="t('graphs.schemaDrawerTitle')"
        @click="schemaDrawerOpen = true"
      >
        <q-tooltip>{{ t('graphs.schemaDrawerTitle') }}</q-tooltip>
      </q-btn>

      <q-separator vertical class="graph-editor-page__toolbar-sep" />

      <!-- P0-2：核心操作组（保存/执行/历史） — 带文字标签 -->
      <div class="graph-editor-page__toolbar-group graph-editor-page__toolbar-group--actions">
        <q-btn
          unelevated
          dense
          no-caps
          icon="save"
          color="primary"
          :loading="saving"
          :disable="!canSave"
          :label="t('graphs.editorSave')"
          data-test="graph-save"
          @click="onSaveClick"
        >
          <q-tooltip>{{ isTeamOwnedGraph ? t('graphs.editorSaveTeamTooltip') : t('graphs.editorSave') }}</q-tooltip>
        </q-btn>
        <q-btn
          unelevated
          dense
          no-caps
          icon="play_arrow"
          color="positive"
          data-test="graph-run"
          :loading="saving || runLoading"
          :disable="saving || graphDef.nodes.length === 0 || (!isNew && !dirty && !mergedValidationValid)"
          :label="t('graphs.editorRun')"
          @click="openRunDialog"
        >
          <q-tooltip>{{
            !isNew && !dirty && !mergedValidationValid ? t('graphs.validationRunBlocked') : t('graphs.editorRun')
          }}</q-tooltip>
        </q-btn>
        <q-btn
          v-if="inlineExecId && !inlineRunOpen"
          outline
          dense
          no-caps
          icon="bolt"
          color="primary"
          :label="t('domains.graphEditor.reopenInlineRun')"
          @click="reopenInlineRun"
        />
        <q-btn
          v-if="!isNew"
          flat
          dense
          no-caps
          icon="history"
          :label="t('graphs.editorHistory')"
          @click="goToExecutions"
        >
          <q-tooltip>{{ t('graphs.editorExecutionHistoryTooltip') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <div class="graph-workbench__body">
      <GraphNodePalette
        :is-dark="isDark"
        :templates="templates"
        :templates-loading="templatesLoading"
        @request-templates="requestTemplates"
        @create-from-template="createFromTemplate"
      />
      <GraphEditorCanvas
        v-model:graph-def="graphDef"
        :is-dark="isDark"
        :undo-redo="undoRedo"
        :node-issues="nodeIssueMap"
        :spotlight-node-id="spotlightNodeId"
        :exec-node-states="inlineRunOpen ? inlineExecNodeStates : undefined"
        @select-node="onSelectNode"
        @update-graph="markDirty"
        @request-auto-layout="autoLayout"
        @focus-property-panel="handleFocusPropertyPanel"
        @clear-spotlight="clearSpotlight"
      />
      <aside
        v-if="inlineRunOpen"
        class="graph-inline-run-drawer"
        data-test="graph-inline-run-drawer"
        @keydown.esc.stop="closeInlineRun"
      >
        <header class="graph-inline-run-drawer__head">
          <div class="graph-inline-run-drawer__meta">
            <span class="graph-inline-run-drawer__title">{{ t('domains.graphEditor.inlineRunTitle') }}</span>
            <span class="graph-inline-run-drawer__id">{{ inlineExecId.slice(0, 8) }}</span>
          </div>
          <AppStatusChip :status="inlineDisplayStatus" />
          <div class="graph-inline-run-drawer__actions">
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="refresh"
              :aria-label="t('cap.common.refresh')"
              @click="refreshInlineRun"
            />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="open_in_new"
              color="primary"
              :title="t('domains.graphEditor.openInMonitor')"
              :aria-label="t('domains.graphEditor.openInMonitor')"
              @click="openInRunMonitor"
            />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="close"
              :aria-label="t('domains.graphEditor.closeInlineRun')"
              @click="closeInlineRun"
            />
          </div>
        </header>

        <div class="graph-inline-run-drawer__tabs" role="tablist">
          <button
            type="button"
            role="tab"
            class="graph-inline-run-drawer__tab"
            :class="{ 'graph-inline-run-drawer__tab--active': inlineRunTab === 'overview' }"
            :aria-selected="inlineRunTab === 'overview'"
            @click="inlineRunTab = 'overview'"
          >
            {{ t('domains.graphEditor.inlineTabOverview') }}
          </button>
          <button
            type="button"
            role="tab"
            class="graph-inline-run-drawer__tab"
            :class="{ 'graph-inline-run-drawer__tab--active': inlineRunTab === 'checkpoints' }"
            :aria-selected="inlineRunTab === 'checkpoints'"
            @click="inlineRunTab = 'checkpoints'"
          >
            {{ t('domains.graphEditor.inlineTabCheckpoints') }}
          </button>
        </div>

        <div class="graph-inline-run-drawer__body">
          <template v-if="inlineRunTab === 'overview'">
            <div v-if="inlineExecution?.errorMessage" class="graph-inline-run-drawer__error" role="alert">
              {{ inlineExecution.errorMessage }}
            </div>
            <div v-if="!inlineLiveSteps.length" class="graph-inline-run-drawer__empty">
              {{ t('domains.graphEditor.inlineNoSteps') }}
            </div>
            <ul v-else class="graph-inline-run-drawer__steps" role="list">
              <li v-for="step in inlineLiveSteps" :key="`${step.stepIndex}-${step.nodeId}`">
                <button type="button" class="graph-inline-step" @click="onSelectNode(step.nodeId)">
                  <div class="graph-inline-step__head">
                    <span class="graph-inline-step__idx">#{{ step.stepIndex }}</span>
                    <strong class="graph-inline-step__node">{{ step.nodeId }}</strong>
                    <AppStatusChip :status="step.status" />
                  </div>
                  <div v-if="step.error" class="graph-inline-step__err">{{ step.error }}</div>
                </button>
              </li>
            </ul>
            <div v-if="inlineStateJson" class="graph-inline-run-drawer__state">
              <span class="graph-inline-run-drawer__label">{{ t('domains.graphEditor.inlineFinalState') }}</span>
              <pre class="graph-inline-run-drawer__pre">{{ inlineStateJson }}</pre>
            </div>
            <q-btn
              outline
              dense
              no-caps
              color="primary"
              icon="open_in_new"
              class="full-width"
              :label="t('domains.graphEditor.openInMonitor')"
              @click="openInRunMonitor"
            />
          </template>

          <template v-else>
            <GraphCheckpointPanel
              :checkpoints="inlineTimeTravel.checkpoints.value"
              :loading="inlineTimeTravel.checkpointsLoading.value"
              :selected-checkpoint-id="inlineTimeTravel.selectedCheckpoint.value?.checkpointId"
              :state-snapshot="inlineTimeTravel.stateSnapshot.value"
              :restoring="inlineTimeTravel.editLoading.value"
              @refresh="inlineTimeTravel.loadCheckpoints()"
              @select="selectInlineCheckpoint"
              @restore="applyInlineEditState"
            />
            <GraphTimeTravelPanel
              :selected-checkpoint="inlineTimeTravel.selectedCheckpoint.value"
              :prev-state-snapshot="inlineTimeTravel.prevStateSnapshot.value"
              :associated-node-id="inlineCheckpointNodeId"
              :state-patch-json="inlineTimeTravel.statePatchJson.value"
              :snapshot-loading="inlineTimeTravel.snapshotLoading.value"
              :edit-loading="inlineTimeTravel.editLoading.value"
              :time-travel-loading="inlineTimeTravel.timeTravelLoading.value"
              :step-index="inlineTimeTravel.stepIndexInput.value"
              :max-step="Math.max(0, inlineTimeTravel.checkpoints.value.length - 1)"
              @update:state-patch-json="inlineTimeTravel.statePatchJson.value = $event"
              @update:step-index="inlineTimeTravel.stepIndexInput.value = $event"
              @time-travel="runInlineTimeTravel"
              @apply-edit="applyInlineEditState"
            />
          </template>
        </div>
      </aside>
      <GraphPropertyPanel
        v-else
        ref="propertyPanelRef"
        v-model:selected-node="selectedNode"
        v-model:graph-def="graphDef"
        :available-tools="availableTools"
        :available-models="availableModels"
        :available-agents="availableAgents"
        :is-dark="isDark"
        :undo-redo="undoRedo"
        :all-nodes="graphDef.nodes"
        :state-fields="graphDef.stateFields"
        @deselect="onSelectNode(null)"
        @select-node="onSelectNode"
        @change="markDirty"
      />
    </div>

    <GraphValidationPanel
      :open="validationPanelOpen"
      :issues="validationIssues"
      :validating="revalidating"
      @locate="onLocateValidationNode"
      @close="closeValidationPanel"
      @revalidate="revalidateGraph"
    />

    <GraphRunDialog
      v-model="runDialogOpen"
      v-model:session-id="runSessionId"
      v-model:initial-state="runInitialState"
      :graph-name="graphDef.name"
      :loading="runLoading"
      @submit="executeRun"
    />

    <input ref="importInputRef" type="file" accept="application/json,.json" hidden @change="onImportFile" />

    <GraphVersionPanel
      v-model="versionDialogOpen"
      :versions="versions"
      :loading="versionsLoading"
      :rolling-back-version="rollingBackVersion"
      @rollback="rollbackVersion"
    />

    <AppDialog v-model="templateDialogOpen" persistent size="sm" :title="t('graphs.editorTemplateDialogTitle')">
      <div class="q-gutter-md">
        <q-input v-model="templateName" dense outlined :label="t('graphs.editorTemplateNameLabel')" />
        <q-input v-model="templateCategory" dense outlined :label="t('graphs.editorTemplateCategoryLabel')" />
      </div>
      <template #actions>
        <q-btn flat rounded :label="t('common.cancel')" @click="templateDialogOpen = false" />
        <q-btn
          color="primary"
          rounded
          unelevated
          :label="t('common.save')"
          :loading="templateSaving"
          @click="saveTemplate"
        />
      </template>
    </AppDialog>

    <!-- P0-5：State Schema 抽屉（open 为普通 prop，关闭走 close 事件） -->
    <GraphStateSchemaDrawer
      v-model:graph-def="graphDef"
      :open="schemaDrawerOpen"
      :is-dark="isDark"
      @close="schemaDrawerOpen = false"
      @change="markDirty"
    />
  </q-page>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute } from 'vue-router';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import GraphCheckpointPanel from '../components/graph/GraphCheckpointPanel.vue';
import GraphNodePalette from '../components/graph/GraphNodePalette.vue';
import GraphEditorCanvas from '../components/graph/GraphEditorCanvas.vue';
import GraphPropertyPanel from '../components/graph/GraphPropertyPanel.vue';
import GraphTimeTravelPanel from '../components/graph/GraphTimeTravelPanel.vue';
import GraphValidationPanel from '../components/graph/GraphValidationPanel.vue';
import GraphVersionPanel from '../components/graph/GraphVersionPanel.vue';
import GraphRunDialog from '../components/graph/GraphRunDialog.vue';
import GraphStateSchemaDrawer from '../components/graph/GraphStateSchemaDrawer.vue';
import { useGraphEditorPage } from '../features/graph/useGraphEditorPage';

const { t } = useI18n();

const propertyPanelRef = ref<InstanceType<typeof GraphPropertyPanel> | null>(null);

/** P0-5：State Schema 抽屉显隐 */
const schemaDrawerOpen = ref(false);

const {
  isDark,
  isNew,
  saving,
  dirty,
  runDialogOpen,
  runSessionId,
  runInitialState,
  runLoading,
  availableTools,
  availableModels,
  availableAgents,
  mergedValidationValid,
  validationIssues,
  validationDock,
  versionDialogOpen,
  versions,
  versionsLoading,
  rollingBackVersion,
  templateDialogOpen,
  templateName,
  templateCategory,
  templateSaving,
  importInputRef,
  templates,
  templatesLoading,
  graphDef,
  selectedNode,
  canSave,
  isTeamOwnedGraph,
  onSelectNode,
  onFocusPropertyPanel,
  markDirty,
  onSaveClick,
  canUndo,
  canRedo,
  undo,
  redo,
  undoRedo,
  requestTemplates,
  createFromTemplate,
  openRunDialog,
  executeRun,
  openVersionDialog,
  rollbackVersion,
  exportCurrentGraph,
  triggerImport,
  onImportFile,
  openTemplateDialog,
  saveTemplate,
  goBack,
  autoLayout,
  goToExecutions,
  inlineRunOpen,
  inlineRunTab,
  inlineExecId,
  inlineExecution,
  inlineExecNodeStates,
  inlineDisplayStatus,
  inlineLiveSteps,
  inlineTimeTravel,
  refreshInlineRun,
  closeInlineRun,
  reopenInlineRun,
  openInRunMonitor,
  selectInlineCheckpoint,
  runInlineTimeTravel,
  applyInlineEditState,
} = useGraphEditorPage();

const inlineStateJson = computed(() => {
  const state = inlineExecution.value?.currentState;
  if (!state || Object.keys(state).length === 0) return '';
  try {
    return JSON.stringify(state, null, 2);
  } catch {
    return '';
  }
});

const inlineCheckpointNodeId = computed(() => {
  const cp = inlineTimeTravel.selectedCheckpoint.value;
  if (!cp) return '';
  const stepMatch = inlineLiveSteps.value.find((s) => s.stepIndex === cp.step);
  return stepMatch?.nodeId || cp.source || '';
});

// R2-7：校验 dock 状态（底部面板 + 节点聚光灯）
const {
  panelOpen: validationPanelOpen,
  spotlightNodeId,
  validating: revalidating,
  errorCount: validationErrorCount,
  warningCount: validationWarningCount,
  nodeIssueMap,
  togglePanel: toggleValidationPanel,
  closePanel: closeValidationPanel,
  locateNode: locateValidationNode,
  clearSpotlight,
  revalidate: revalidateGraph,
} = validationDock;

function onLocateValidationNode(nodeId: string) {
  onSelectNode(nodeId);
  locateValidationNode(nodeId);
}

// R2-6：列表页详情面板「定位」跳转 —— 图加载完成后选中并聚光灯目标节点（一次性）
const route = useRoute();
let spotlightConsumed = false;
watch(
  [() => route.params.id, () => route.query.spotlight],
  () => {
    spotlightConsumed = false;
  },
  { flush: 'sync' },
);
watch(
  [() => graphDef.id, () => route.query.spotlight, () => graphDef.nodes.length],
  ([defId, target, len]) => {
    if (spotlightConsumed || len === 0) return;
    const expectedId = typeof route.params.id === 'string' ? route.params.id : '';
    if (expectedId && defId !== expectedId) return;
    if (typeof target === 'string' && target) {
      spotlightConsumed = true;
      onSelectNode(target);
      locateValidationNode(target);
    }
  },
  { immediate: true },
);

function handleFocusPropertyPanel(nodeId: string) {
  onFocusPropertyPanel(nodeId, propertyPanelRef.value?.$el ?? null);
}
</script>

<style scoped lang="sass">
.graph-inline-run-drawer
  display: flex
  flex-direction: column
  width: 340px
  min-width: 300px
  max-width: 380px
  height: 100%
  border-inline-start: 1px solid var(--nt-border-1)
  background: var(--nt-bg-1)
  overflow: hidden

.graph-inline-run-drawer__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)
  background: var(--nt-bg-2)

.graph-inline-run-drawer__meta
  display: grid
  min-width: 0
  flex: 1

.graph-inline-run-drawer__title
  font-size: var(--nt-fs-panel)
  font-weight: 600
  color: var(--nt-text-0)

.graph-inline-run-drawer__id
  font-size: var(--nt-fs-micro)
  font-family: var(--nt-font-mono, monospace)
  color: var(--nt-text-2)

.graph-inline-run-drawer__actions
  display: flex
  align-items: center
  gap: var(--nt-space-1)

.graph-inline-run-drawer__tabs
  display: flex
  gap: var(--nt-space-1)
  padding: var(--nt-space-2) var(--nt-space-3) 0
  border-bottom: 1px solid var(--nt-border-1)

.graph-inline-run-drawer__tab
  flex: 1
  min-height: 36px
  padding: var(--nt-space-1) var(--nt-space-2)
  border: 1px solid transparent
  border-bottom: 2px solid transparent
  border-radius: var(--nt-radius-s) var(--nt-radius-s) 0 0
  background: none
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  cursor: pointer
  &:hover
    color: var(--nt-text-0)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
  &--active
    color: var(--nt-accent)
    border-bottom-color: var(--nt-accent)
    font-weight: 600

.graph-inline-run-drawer__body
  display: grid
  align-content: start
  gap: var(--nt-space-3)
  flex: 1
  overflow-y: auto
  padding: var(--nt-space-3)

.graph-inline-run-drawer__error
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-danger)
  background: var(--nt-data-bg)
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)

.graph-inline-run-drawer__empty
  padding: var(--nt-space-4)
  text-align: center
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.graph-inline-run-drawer__steps
  display: grid
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

.graph-inline-step
  display: grid
  gap: var(--nt-space-1)
  width: 100%
  padding: var(--nt-space-2) var(--nt-space-3)
  text-align: left
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)
  cursor: pointer
  &:hover
    border-color: var(--nt-accent-border)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.graph-inline-step__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.graph-inline-step__idx
  font-family: var(--nt-font-mono, monospace)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-2)

.graph-inline-step__node
  flex: 1
  min-width: 0
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-0)

.graph-inline-step__err
  color: var(--nt-danger)
  font-size: var(--nt-fs-micro)

.graph-inline-run-drawer__state
  display: grid
  gap: var(--nt-space-1)

.graph-inline-run-drawer__label
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-2)
  font-weight: 600

.graph-inline-run-drawer__pre
  margin: 0
  padding: var(--nt-space-2)
  max-height: 200px
  overflow: auto
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)
  color: var(--nt-text-1)
  font-family: var(--nt-font-mono, monospace)
  font-size: var(--nt-fs-micro)
</style>
