<template>
  <!--
    Harness › 运行与治理 › Hook 规则：在生命周期节点上挂的护栏。
    投递记录走顶部子页签，不再在页头重复一个按钮；阻断 / 出错记录在插件运行记录里。
  -->
  <q-page class="app-standard-page app-registry-page op-page hooks-page">
    <Teleport defer to="#app-tab-actions">
      <q-btn
        outline
        dense
        no-caps
        icon="history"
        class="hooks-toolbar-btn"
        :label="t('ops.hooks.blocked')"
        to="/plugins/runs"
      />
      <q-btn
        outline
        dense
        no-caps
        color="primary"
        icon="add"
        class="hooks-toolbar-btn"
        :label="t('hooksPage.btnCreate')"
        @click="openCreate"
      />
    </Teleport>

    <AppPageToolbar>
      <q-input
        v-model="search"
        class="app-page-toolbar__search"
        dense
        outlined
        clearable
        debounce="200"
        :label="t('hooksPage.search')"
      >
        <template #prepend><q-icon name="search" /></template>
      </q-input>
      <q-select
        v-model="filterPoint"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        emit-value
        map-options
        :label="t('hooksPage.filterPoint')"
        :options="callbackPointOptions"
      />
      <template #actions>
        <q-btn
          flat
          round
          dense
          icon="restart_alt"
          class="hooks-toolbar-btn"
          :aria-label="t('hooksPage.btnReset')"
          @click="resetFilters"
        >
          <q-tooltip>{{ t('hooksPage.btnReset') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          round
          dense
          icon="refresh"
          class="hooks-toolbar-btn"
          :aria-label="t('hooksPage.btnRefresh')"
          :loading="loading"
          @click="loadRows"
        >
          <q-tooltip>{{ t('hooksPage.btnRefresh') }}</q-tooltip>
        </q-btn>
      </template>
    </AppPageToolbar>

    <AppStatePanel
      v-if="pageState === 'error'"
      class="q-mb-md"
      variant="error"
      :description="error"
      :action-label="t('hooksPage.retry')"
      action-icon="refresh"
      @action="loadRows"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" class="q-mb-md" variant="forbidden" />
    <AppStatePanel v-else-if="pageState === 'loading'" variant="loading" :rows="4" />
    <OpsGuide
      v-else-if="pageState === 'empty'"
      data-state="empty"
      icon="webhook"
      :title="t('ops.hooks.guide.title')"
      :description="t('ops.hooks.guide.desc')"
      :steps="[t('ops.hooks.guide.step1'), t('ops.hooks.guide.step2'), t('ops.hooks.guide.step3')]"
      :action-label="t('hooksPage.btnCreate')"
      @action="openCreate"
    />

    <template v-else>
      <AppStatePanel
        v-if="pageState === 'partial'"
        class="q-mb-md"
        variant="partial"
        dense
        :description="error"
        :action-label="t('hooksPage.retry')"
        action-icon="refresh"
        @action="loadRows"
      />

      <div class="app-registry-table-shell">
        <HooksTable
          :rows="pagedRows"
          :loading="loading"
          :toggling-id="busyId"
          @toggle-enabled="toggleEnabled"
          @edit="openEdit"
          @remove="confirmDelete"
        />

        <AppRegistryPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :page-max="pageMax"
          :total="total"
          :loading="loading"
          :label="t('hooksPage.paginationLabel')"
        />
      </div>
    </template>

    <AppDialog
      v-model="editorOpen"
      persistent
      size="xl"
      :title="editingId ? t('hooksPage.dialogTitleEdit') : t('hooksPage.dialogTitleCreate')"
    >
      <div class="hooks-editor-form">
        <div class="op-form-grid-2">
          <q-input v-model="form.key" dense outlined :label="t('hooksPage.fieldKey')" :disable="Boolean(editingId)" />
          <q-input v-model="form.name" dense outlined :label="t('hooksPage.fieldName')" />
          <q-toggle v-model="form.enabled" :label="t('hooksPage.fieldEnabled')" />
        </div>
        <q-input
          v-model="form.description"
          dense
          outlined
          type="textarea"
          autogrow
          :label="t('hooksPage.fieldDescription')"
        />
        <callback-editor v-model="form.rule" v-model:sort-order="form.sort_order" v-model:valid="formValid" />
      </div>
      <template #actions>
        <q-btn flat no-caps :label="t('hooksPage.btnCancel')" @click="editorOpen = false" />
        <q-btn
          color="primary"
          unelevated
          no-caps
          :label="t('hooksPage.btnSave')"
          :loading="saving"
          :disable="!formValid || !form.key?.trim() || !form.name?.trim()"
          @click="saveHook"
        />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import OpsGuide from '../components/ops/OpsGuide.vue';
import AppPageToolbar from '../components/layout/AppPageToolbar.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import CallbackEditor from '../components/hooks/CallbackEditor.vue';
import HooksTable from '../components/hooks/HooksTable.vue';
import { useHooksPage } from '../features/hooks/useHooksPage';
import { resolvePageState } from './pageState';

const {
  t,
  loading,
  saving,
  error,
  forbidden,
  search,
  filterPoint,
  callbackPointOptions,
  editorOpen,
  editingId,
  busyId,
  form,
  formValid,
  page,
  pageSize,
  total,
  pagedRows,
  pageMax,
  resetFilters,
  loadRows,
  openCreate,
  openEdit,
  saveHook,
  toggleEnabled,
  confirmDelete,
} = useHooksPage();

/** 五态判定：错误优先于空态；有数据时刷新失败只加 partial 横幅，列表照常可用。 */
const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: pagedRows.value.length,
    forbidden: forbidden.value,
  }),
);
</script>

<style scoped lang="sass">
.hooks-toolbar-btn
  white-space: nowrap
  flex-shrink: 0

.hooks-editor-form
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)
  width: 100%
</style>
