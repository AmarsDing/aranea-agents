<template>
  <AppDialog
    :model-value="open"
    :title="editingId ? t('toolsPage.editor.editTitle') : t('toolsPage.editor.createTitle')"
    :subtitle="editingId ? form.display_name || form.key : ''"
    size="xl"
    card-class="tool-editor-dialog"
    :loading="saving"
    @update:model-value="onDialogUpdate"
  >
    <template #header-prefix>
      <q-btn
        flat
        dense
        round
        icon="arrow_back"
        :aria-label="t('toolsPage.editor.back')"
        :disable="saving"
        @click="tryClose"
      >
        <q-tooltip>{{ t('toolsPage.editor.back') }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        round
        icon="help_outline"
        :aria-label="t('toolsPage.editor.help')"
        @click="helpOpen = true"
      >
        <q-tooltip>{{ t('toolsPage.editor.help') }}</q-tooltip>
      </q-btn>
    </template>

    <template #header-actions>
      <span v-if="dirty" class="tool-editor-header__dirty">
        <span class="cap-dot cap-dot--watch" aria-hidden="true" />
        未保存
      </span>
      <q-btn
        flat
        dense
        no-caps
        no-wrap
        :label="t('toolsPage.editor.cancel')"
        :disable="saving"
        @click="tryClose"
      >
        <q-tooltip>{{ t('toolsPage.editor.cancel') }}</q-tooltip>
      </q-btn>
      <q-btn
        unelevated
        dense
        no-caps
        no-wrap
        color="primary"
        icon="save"
        :label="t('toolsPage.editor.save')"
        :loading="saving"
        @click="$emit('save')"
      >
        <q-tooltip>{{ t('toolsPage.editor.save') }} (Ctrl+S)</q-tooltip>
      </q-btn>
      <span class="tool-editor-header__divider" aria-hidden="true" />
    </template>

    <div
      class="tool-editor-shell__body"
      @keydown.ctrl.s.prevent="$emit('save')"
      @keydown.meta.s.prevent="$emit('save')"
    >
      <aside class="tool-editor-aside" aria-label="工具配置导航">
        <div class="tool-editor-aside__nav">
          <div class="tool-editor-aside__nav-title">{{ t('toolsPage.editor.navTitle') }}</div>
          <button
            v-for="(section, idx) in navSections"
            :key="section.id"
            type="button"
            class="tool-editor-aside__nav-item"
            :class="{ 'tool-editor-aside__nav-item--active': activeSection === section.id }"
            @click="scrollToSection(section.id)"
          >
            <span class="tool-editor-aside__nav-num cap-mono">{{ idx + 1 }}</span>
            <span class="tool-editor-aside__nav-text">
              <span class="tool-editor-aside__nav-label">{{ section.label }}</span>
              <span class="tool-editor-aside__nav-hint">{{ section.hint }}</span>
            </span>
          </button>
        </div>

        <div class="tool-editor-aside__validation">
          <div class="tool-editor-aside__nav-title">{{ t('toolsPage.editor.validationTitle') }}</div>
          <div v-for="check in validationChecks" :key="check.key" class="tool-editor-aside__check">
            <span class="cap-dot" :class="check.ok ? 'cap-dot--ok' : 'cap-dot--watch'" aria-hidden="true" />
            <span class="tool-editor-aside__check-label" :class="{ 'tool-editor-aside__check-label--warn': !check.ok }">
              {{ check.label }}
            </span>
          </div>
        </div>

        <div v-if="editingId && diffLines.length" class="tool-editor-aside__diff">
          <div class="tool-editor-aside__nav-title">
            {{ t('toolsPage.editor.diffTitle') }}
            <span class="tool-editor-aside__diff-count cap-mono">{{ diffLines.length }}</span>
          </div>
          <div class="tool-editor-aside__diff-list">
            <div v-for="(line, i) in diffLines.slice(0, 6)" :key="i" class="tool-editor-aside__diff-line" :title="line">
              {{ line }}
            </div>
            <div v-if="diffLines.length > 6" class="tool-editor-aside__diff-more">
              {{ t('toolsPage.editor.diffMore', { count: diffLines.length - 6 }) }}
            </div>
          </div>
        </div>
      </aside>

      <main class="tool-editor-main">
        <div ref="scrollContainer" class="tool-editor-main__scroll" @scroll="onScroll">
          <div class="tool-editor-main__content">
            <!-- 1. 基础信息 -->
            <section id="section-basic" class="tool-editor-section">
              <header class="tool-editor-section__header">
                <span class="tool-editor-section__step cap-mono">1</span>
                <h3 class="tool-editor-section__title">{{ t('toolsPage.editor.basicTitle') }}</h3>
                <button type="button" class="app-hint-btn" aria-label="查看基础信息说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ t('toolsPage.editor.basicDesc') }}
                  </q-tooltip>
                </button>
              </header>

              <div v-if="!editingId" class="tool-template-grid">
                <button
                  v-for="tpl in templates"
                  :key="tpl.id"
                  type="button"
                  class="tool-template-card"
                  :class="{ 'tool-template-card--active': selectedTemplate === tpl.id }"
                  @click="$emit('apply-template', tpl.id)"
                >
                  <span class="tool-template-card__label">{{ tpl.label }}</span>
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="260px">
                    {{ tpl.caption }}
                  </q-tooltip>
                </button>
              </div>

              <div class="tool-editor-basic-grid">
                <div class="tool-editor-basic-grid__row-2">
                  <tool-field-hint-input
                    :model-value="form.key"
                    :label="t('toolsPage.editor.fieldKey')"
                    :hint="hints.key"
                    :disable="Boolean(editingId)"
                    mono
                    @update:model-value="$emit('patch-form', { key: $event })"
                  />
                  <tool-field-hint-input
                    :model-value="form.display_name"
                    :label="t('toolsPage.editor.fieldName')"
                    :hint="hints.display_name"
                    @update:model-value="$emit('patch-form', { display_name: $event })"
                  />
                </div>

                <div class="tool-editor-basic-grid__row-3">
                  <q-input
                    :model-value="form.category"
                    dense
                    outlined
                    class="cap-mono"
                    :label="t('toolsPage.editor.fieldCategory')"
                    @update:model-value="$emit('patch-form', { category: String($event ?? 'custom') })"
                  >
                    <q-tooltip v-if="hints.category" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                      {{ hints.category }}
                    </q-tooltip>
                  </q-input>

                  <q-select
                    v-if="!editingId"
                    :model-value="form.source"
                    dense
                    outlined
                    emit-value
                    map-options
                    :label="t('toolsPage.editor.fieldSource')"
                    :options="sourceOptions"
                    @update:model-value="$emit('patch-form', { source: String($event ?? 'external') })"
                  >
                    <q-tooltip v-if="hints.source" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                      {{ hints.source }}
                    </q-tooltip>
                  </q-select>
                  <q-input
                    v-else
                    :model-value="form.source"
                    dense
                    outlined
                    readonly
                    class="cap-mono"
                    :label="t('toolsPage.editor.fieldSource')"
                  >
                    <q-tooltip v-if="hints.source" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                      {{ hints.source }}
                    </q-tooltip>
                  </q-input>

                  <q-select
                    :model-value="form.risk_level"
                    dense
                    outlined
                    emit-value
                    map-options
                    :label="t('toolsPage.editor.fieldRisk')"
                    :options="riskOptions"
                    @update:model-value="$emit('patch-form', { risk_level: String($event ?? 'low') })"
                  >
                    <q-tooltip v-if="hints.risk_level" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                      {{ hints.risk_level }}
                    </q-tooltip>
                  </q-select>
                </div>

                <q-input
                  class="tool-editor-basic-grid__desc"
                  :model-value="form.description"
                  dense
                  outlined
                  autogrow
                  type="textarea"
                  :label="t('toolsPage.editor.fieldDesc')"
                  @update:model-value="$emit('patch-form', { description: String($event ?? '') })"
                >
                  <q-tooltip v-if="hints.description" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ hints.description }}
                  </q-tooltip>
                </q-input>
              </div>
            </section>

            <!-- 2. 运行策略 -->
            <section id="section-policy" class="tool-editor-section">
              <header class="tool-editor-section__header">
                <span class="tool-editor-section__step cap-mono">2</span>
                <h3 class="tool-editor-section__title">{{ t('toolsPage.editor.policyTitle') }}</h3>
                <button type="button" class="app-hint-btn" aria-label="查看运行策略说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ t('toolsPage.editor.policyDesc') }}
                  </q-tooltip>
                </button>
              </header>

              <div v-if="registryLocked" class="cap-note tool-editor-note" role="note">
                <q-icon name="lock_outline" size="16px" aria-hidden="true" />
                <span class="cap-note__body">{{ t('toolsPage.editor.registryBanner') }}</span>
              </div>

              <tool-policy-toggle-list
                :form="form"
                :registry-locked="registryLocked"
                @patch-form="$emit('patch-form', $event)"
              />

              <div class="cap-note cap-note--info tool-editor-note">
                <q-icon name="info_outline" size="16px" aria-hidden="true" />
                <span class="cap-note__body">
                  {{ t('toolsPage.editor.agentConfigPre')
                  }}<router-link :to="{ name: 'agents' }" class="tool-editor-note__link">{{
                    t('toolsPage.editor.agentConfigLink')
                  }}</router-link
                  >{{ t('toolsPage.editor.agentConfigPost') }}
                </span>
              </div>
            </section>

            <!-- 3. 调用参数 -->
            <section id="section-params" class="tool-editor-section">
              <header class="tool-editor-section__header">
                <span class="tool-editor-section__step cap-mono">3</span>
                <h3 class="tool-editor-section__title">{{ t('toolsPage.editor.paramsTitle') }}</h3>
                <button type="button" class="app-hint-btn" aria-label="查看调用参数说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                    <div>{{ t('toolsPage.editor.paramsDesc') }}</div>
                    <div class="q-mt-xs">
                      {{ t('toolsPage.editor.paramsWhen') }}{{ t('toolsPage.editor.paramsWhenText') }}
                      {{ t('toolsPage.editor.paramsAfter') }}{{ t('toolsPage.editor.paramsAfterText') }}
                    </div>
                  </q-tooltip>
                </button>
              </header>

              <tool-schema-builder
                :model-value="form.parameters_schema_json"
                :title="t('toolsPage.editor.paramsBuilderTitle')"
                :hint="hints.parameters_schema_json"
                :readonly="schemaReadonly"
                @update:model-value="$emit('patch-form', { parameters_schema_json: $event })"
              />

              <q-expansion-item dense dense-toggle :label="t('toolsPage.editor.resultExpLabel')" class="tool-editor-exp">
                <div class="tool-editor-exp__body">
                  <tool-schema-builder
                    :model-value="form.result_schema_json"
                    :title="t('toolsPage.editor.resultBuilderTitle')"
                    :hint="`${t('toolsPage.editor.resultDesc')} ${hints.result_schema_json}`"
                    :readonly="schemaReadonly"
                    @update:model-value="$emit('patch-form', { result_schema_json: $event })"
                  />
                </div>
              </q-expansion-item>
            </section>

            <!-- 4. 管理员配置 -->
            <section id="section-config" class="tool-editor-section">
              <header class="tool-editor-section__header">
                <span class="tool-editor-section__step cap-mono">4</span>
                <h3 class="tool-editor-section__title">{{ t('toolsPage.editor.configTitle') }}</h3>
                <button type="button" class="app-hint-btn" aria-label="查看管理员配置说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                    <div>{{ t('toolsPage.editor.configDesc') }}</div>
                    <div class="q-mt-xs">
                      {{ t('toolsPage.editor.configWhen') }}{{ t('toolsPage.editor.configWhenText') }}
                      {{ t('toolsPage.editor.configAfter') }}{{ t('toolsPage.editor.configAfterText') }}
                    </div>
                  </q-tooltip>
                </button>
              </header>

              <q-expansion-item
                dense
                dense-toggle
                :default-opened="!hasConfigSchema"
                :label="t('toolsPage.editor.configSchemaExpLabel')"
                class="tool-editor-exp"
              >
                <div class="tool-editor-exp__body">
                  <tool-schema-builder
                    :model-value="form.config_schema_json"
                    :title="t('toolsPage.editor.configSchemaBuilderTitle')"
                    :hint="`${t('toolsPage.editor.configSchemaDesc')} ${hints.config_schema_json}`"
                    :readonly="schemaReadonly"
                    @update:model-value="$emit('patch-form', { config_schema_json: $event })"
                  />
                </div>
              </q-expansion-item>

              <div class="tool-editor-section__subhead">
                <span class="tool-editor-section__subtitle">{{ t('toolsPage.editor.currentConfig') }}</span>
                <button
                  v-if="hints.config_json"
                  type="button"
                  class="app-hint-btn"
                  aria-label="查看当前配置说明"
                >
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ hints.config_json }}
                  </q-tooltip>
                </button>
              </div>

              <div v-if="form.key === 'web_research'" class="cap-note cap-note--info tool-editor-note">
                <q-icon name="info_outline" size="16px" aria-hidden="true" />
                <span class="cap-note__body">
                  {{ t('toolsPage.editor.webResearchPre')
                  }}<router-link :to="{ name: 'settings' }" class="tool-editor-note__link">{{
                    t('toolsPage.editor.webResearchLink')
                  }}</router-link
                  >{{ t('toolsPage.editor.webResearchPost') }}
                </span>
              </div>

              <template v-if="hasConfigSchema">
                <tool-schema-form
                  :schema-json="form.config_schema_json"
                  :model-value="form.config_json"
                  @update:model-value="$emit('patch-form', { config_json: $event })"
                />
              </template>
              <q-input
                v-else
                :model-value="form.config_json"
                type="textarea"
                outlined
                autogrow
                dense
                class="cap-mono"
                :label="t('toolsPage.editor.configJsonLabel')"
                :readonly="schemaReadonly"
                :error="Boolean(jsonErrors.config_json)"
                :error-message="jsonErrors.config_json"
                @update:model-value="$emit('patch-form', { config_json: String($event ?? '{}') })"
              >
                <q-tooltip v-if="hints.config_json" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                  {{ hints.config_json }}
                </q-tooltip>
              </q-input>

              <div v-if="extraConfigKeys.length" class="cap-note tool-editor-note" role="alert">
                <q-icon name="warning_amber" size="16px" aria-hidden="true" />
                <span class="cap-note__body">
                  {{ t('toolsPage.editor.extraKeysBanner', { keys: extraConfigKeys.join(', ') }) }}
                </span>
              </div>
            </section>

            <!-- 5. 高级选项 -->
            <section id="section-advanced" class="tool-editor-section">
              <header class="tool-editor-section__header">
                <span class="tool-editor-section__step cap-mono">5</span>
                <h3 class="tool-editor-section__title">{{ t('toolsPage.editor.advancedTitle') }}</h3>
                <button type="button" class="app-hint-btn" aria-label="查看高级选项说明">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                    <div>{{ t('toolsPage.editor.advancedDesc') }}</div>
                    <div class="q-mt-xs">
                      {{ t('toolsPage.editor.advancedWhen') }}{{ t('toolsPage.editor.advancedWhenText') }}
                      {{ t('toolsPage.editor.advancedAfter') }}{{ t('toolsPage.editor.advancedAfterText') }}
                    </div>
                  </q-tooltip>
                </button>
              </header>

              <div v-if="registryLocked" class="cap-note cap-note--info tool-editor-note">
                <q-icon name="lock_outline" size="16px" aria-hidden="true" />
                <span class="cap-note__body">{{ t('toolsPage.editor.advancedRegistryBanner') }}</span>
              </div>

              <div class="tool-editor-exp-stack">
                <q-expansion-item dense dense-toggle :label="t('toolsPage.editor.defaultConfigExp')" class="tool-editor-exp">
                  <div class="tool-editor-exp__body column q-gutter-sm">
                    <ul v-if="defaultDiffLines.length" class="app-registry-muted-caption q-pl-md q-ma-none">
                      <li v-for="(line, i) in defaultDiffLines" :key="i">{{ line }}</li>
                    </ul>
                    <q-input
                      :model-value="form.default_config_json"
                      type="textarea"
                      outlined
                      autogrow
                      dense
                      class="cap-mono"
                      :label="t('toolsPage.editor.defaultConfigLabel')"
                      :readonly="registryLocked"
                      :error="Boolean(jsonErrors.default_config_json)"
                      :error-message="jsonErrors.default_config_json"
                      @update:model-value="$emit('patch-form', { default_config_json: String($event ?? '{}') })"
                    />
                    <div v-if="!registryLocked" class="row justify-end">
                      <q-btn
                        flat
                        dense
                        round
                        size="sm"
                        icon="content_copy"
                        :aria-label="t('toolsPage.editor.copyFromCurrent')"
                        @click="$emit('patch-form', { default_config_json: form.config_json })"
                      >
                        <q-tooltip>{{ t('toolsPage.editor.copyFromCurrent') }}</q-tooltip>
                      </q-btn>
                    </div>
                  </div>
                </q-expansion-item>

                <q-expansion-item dense dense-toggle :label="t('toolsPage.editor.metadataExp')" class="tool-editor-exp">
                  <div class="tool-editor-exp__body">
                    <q-input
                      :model-value="form.metadata_json"
                      type="textarea"
                      outlined
                      autogrow
                      dense
                      class="cap-mono"
                      :label="t('toolsPage.editor.metadataLabel')"
                      :readonly="registryLocked"
                      :error="Boolean(jsonErrors.metadata_json)"
                      :error-message="jsonErrors.metadata_json"
                      @update:model-value="$emit('patch-form', { metadata_json: String($event ?? '{}') })"
                    />
                  </div>
                </q-expansion-item>

                <q-expansion-item dense dense-toggle :label="t('toolsPage.editor.rawExp')" class="tool-editor-exp">
                  <div class="tool-editor-exp__body column q-gutter-sm">
                    <q-input
                      v-for="field in rawFields"
                      :key="field.key"
                      :model-value="form[field.key]"
                      type="textarea"
                      outlined
                      autogrow
                      dense
                      class="cap-mono"
                      :label="field.label"
                      :readonly="registryLocked"
                      :error="Boolean(jsonErrors[field.key])"
                      :error-message="jsonErrors[field.key]"
                      @update:model-value="$emit('patch-form', { [field.key]: String($event ?? '{}') })"
                    />
                  </div>
                </q-expansion-item>
              </div>
            </section>
          </div>
        </div>
      </main>
    </div>

    <tool-editor-help-drawer v-model:open="helpOpen" />
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import { toolCreateTemplates, toolFieldHints, isRegistryLockedTool } from '../../features/tools/toolEditorCopy';
import { configExtraKeys, configDiffSummary } from '../../features/tools/jsonSchemaBuilder';
import type { ToolUpsertInput } from '../../features/tools/types';
import {
  toolEditorJsonKeys,
  validateToolJsonFields,
  riskLevelOptions,
  sourceSuggestions,
  diffToolFormLines,
} from './toolUi';
import ToolFieldHintInput from './editor/ToolFieldHintInput.vue';
import ToolEditorHelpDrawer from './editor/ToolEditorHelpDrawer.vue';
import ToolPolicyToggleList from './editor/ToolPolicyToggleList.vue';
import ToolSchemaBuilder from './editor/ToolSchemaBuilder.vue';
import ToolSchemaForm from './ToolSchemaForm.vue';

const props = defineProps<{
  open: boolean;
  editingId: string;
  form: ToolUpsertInput;
  /** 打开编辑器时的表单快照（store.originalForm），用于「变更预览」真差分。 */
  originalForm: ToolUpsertInput;
  saving: boolean;
  dirty: boolean;
  jsonErrors: Record<string, string>;
  selectedTemplate: string;
  activeSection?: string;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  save: [];
  close: [];
  'request-close': [];
  'apply-template': [id: string];
  'patch-form': [p: Record<string, unknown>];
  'update:activeSection': [value: string];
}>();

const { t } = useI18n();

const helpOpen = ref(false);
const localSection = ref('basic');
const activeSection = computed({
  get: () => props.activeSection || localSection.value,
  set: (v: string) => {
    localSection.value = v;
    emit('update:activeSection', v);
  },
});
const scrollContainer = ref<HTMLElement | null>(null);

watch(
  () => props.activeSection,
  (id) => {
    if (!id || !props.open) return;
    if (id === localSection.value) return;
    scrollToSection(id);
  },
);

const hints = computed(() => toolFieldHints());
const templates = computed(() => toolCreateTemplates());
const sourceOptions = computed(() => sourceSuggestions());
const riskOptions = computed(() => riskLevelOptions());

const navSections = computed(() => [
  { id: 'basic', label: t('toolsPage.editor.navBasic'), hint: t('toolsPage.editor.navBasicHint'), icon: 'info' },
  { id: 'policy', label: t('toolsPage.editor.navPolicy'), hint: t('toolsPage.editor.navPolicyHint'), icon: 'policy' },
  {
    id: 'params',
    label: t('toolsPage.editor.navParams'),
    hint: t('toolsPage.editor.navParamsHint'),
    icon: 'data_object',
  },
  { id: 'config', label: t('toolsPage.editor.navConfig'), hint: t('toolsPage.editor.navConfigHint'), icon: 'tune' },
  {
    id: 'advanced',
    label: t('toolsPage.editor.navAdvanced'),
    hint: t('toolsPage.editor.navAdvancedHint'),
    icon: 'more_horiz',
  },
]);

const registryLocked = computed(() => isRegistryLockedTool(props.form));
const schemaReadonly = computed(() => registryLocked.value);

const hasConfigSchema = computed(() => {
  try {
    const s = JSON.parse(props.form.config_schema_json || '{}');
    return s.properties && Object.keys(s.properties).length > 0;
  } catch {
    return false;
  }
});

const extraConfigKeys = computed(() => configExtraKeys(props.form.config_json, props.form.config_schema_json));

const defaultDiffLines = computed(() => configDiffSummary(props.form.config_json, props.form.default_config_json));

const diffLines = computed(() => {
  if (!props.editingId) return [];
  return diffToolFormLines(
    props.form as unknown as Record<string, unknown>,
    props.originalForm as unknown as Record<string, unknown>,
  );
});

const validationChecks = computed(() => {
  const keys = [...toolEditorJsonKeys];
  const fieldObj = keys.reduce(
    (acc, k) => {
      acc[k] = props.form[k];
      return acc;
    },
    {} as Record<string, string>,
  );
  const errors = validateToolJsonFields(fieldObj, keys);
  return [
    {
      key: 'required',
      label: t('toolsPage.editor.checkRequired'),
      ok: Boolean(props.form.key.trim() && props.form.display_name.trim()),
    },
    { key: 'json', label: t('toolsPage.editor.checkJson'), ok: Object.keys(errors).length === 0 },
    { key: 'extra', label: t('toolsPage.editor.checkExtra'), ok: extraConfigKeys.value.length === 0 },
  ];
});

const rawFields = computed(() => [
  { key: 'parameters_schema_json' as const, label: t('toolsPage.editor.rawParams') },
  { key: 'result_schema_json' as const, label: t('toolsPage.editor.rawResult') },
  { key: 'config_schema_json' as const, label: t('toolsPage.editor.rawConfig') },
]);

const scrollSpySuppressUntil = ref(0);
let scrollSpyTimer: ReturnType<typeof setTimeout> | undefined;

function scrollToSection(id: string) {
  activeSection.value = id;
  const el = document.getElementById(`section-${id}`);
  const scroller = scrollContainer.value;
  if (!el || !scroller) return;
  scrollSpySuppressUntil.value = Date.now() + 800;
  clearTimeout(scrollSpyTimer);
  scrollSpyTimer = setTimeout(() => {
    scrollSpySuppressUntil.value = 0;
  }, 850);
  const top = el.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop - 16;
  scroller.scrollTo({ top, behavior: 'smooth' });
}

function onScroll() {
  if (Date.now() < scrollSpySuppressUntil.value) return;
  const scroller = scrollContainer.value;
  if (!scroller) return;
  const scrollerTop = scroller.getBoundingClientRect().top;
  const sections = navSections.value;
  for (let i = sections.length - 1; i >= 0; i--) {
    const el = document.getElementById(`section-${sections[i].id}`);
    if (el && el.getBoundingClientRect().top - scrollerTop - 32 <= 0) {
      activeSection.value = sections[i].id;
      break;
    }
  }
}

function tryClose() {
  if (props.dirty) {
    emit('request-close');
  } else {
    emit('close');
  }
}

function onDialogUpdate(val: boolean) {
  if (!val) {
    tryClose();
  }
}

onBeforeUnmount(() => {
  if (scrollSpyTimer) {
    clearTimeout(scrollSpyTimer);
    scrollSpyTimer = undefined;
  }
});
</script>
