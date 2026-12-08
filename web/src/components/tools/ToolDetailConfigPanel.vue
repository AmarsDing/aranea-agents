<template>
  <div class="tool-detail-config-panel">
    <p v-if="tool?.key === 'web_research'" class="cap-note cap-note--info" role="note">
      <q-icon name="info" size="16px" aria-hidden="true" />
      <span class="cap-note__body">
        {{ t('toolsPage.configPanel.webResearchPre') }}
        <router-link :to="{ name: 'settings' }" class="cap-note__link">{{
          t('toolsPage.configPanel.webResearchLink')
        }}</router-link
        >{{ t('toolsPage.configPanel.webResearchPost') }}
      </span>
    </p>

    <!-- 1. 核心：运行配置值（表格化控件，默认不暴露原始 JSON） -->
    <section class="td-section">
      <div class="td-section__head">
        <div class="td-section__title-group">
          <h3 class="td-section__title">{{ t('cap.tools.detail.configCurrentTitle') }}</h3>
          <p class="td-section__hint">{{ t('toolsPage.configPanel.hint') }}</p>
        </div>
        <div class="td-section__actions">
          <q-btn
            v-if="hasDefaultConfig && hasModifiedFromDefault"
            flat
            dense
            no-caps
            size="sm"
            icon="restart_alt"
            :label="t('cap.tools.detail.configResetDefaults')"
            @click="resetToDefaults"
          />
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="save"
            :label="t('toolsPage.configPanel.save')"
            :loading="saving"
            :disable="!tool?.id"
            @click="$emit('save')"
          />
        </div>
      </div>

      <tool-schema-form
        v-if="hasConfigSchema"
        :schema-json="tool!.config_schema_json"
        :model-value="configJson"
        @update:model-value="$emit('update:configJson', $event)"
      />
      <tool-key-value-table
        v-else
        :model-value="configJson"
        :empty-text="t('cap.tools.detail.kvEmptyConfig')"
        @update:model-value="$emit('update:configJson', $event)"
      />

      <p v-if="extraKeys.length" class="cap-note q-mt-sm" role="status">
        <q-icon name="warning_amber" size="16px" aria-hidden="true" />
        <span class="cap-note__body">
          {{ t('toolsPage.configPanel.undeclaredKeys', { keys: extraKeys.join(', ') }) }}
        </span>
        <q-btn
          flat
          dense
          no-caps
          size="sm"
          color="warning"
          :label="t('cap.tools.detail.configCleanExtra')"
          @click="cleanExtraKeys"
        />
      </p>
    </section>

    <!-- 2. 默认配置对比表 -->
    <section v-if="defaultDiffRows.length" class="td-section">
      <q-expansion-item dense-toggle :default-opened="false" class="td-collapse">
        <template #header>
          <div class="td-collapse__head">
            <span class="td-section__title">{{ t('cap.tools.detail.configDiffTitle') }}</span>
            <span v-if="modifiedCount" class="td-pill td-pill--warn">
              {{ t('cap.tools.detail.configDiffModified') }} {{ modifiedCount }}
            </span>
          </div>
        </template>
        <div class="td-collapse__body">
          <div class="td-table-wrap">
            <table class="td-table">
              <thead>
                <tr>
                  <th>{{ t('cap.tools.detail.configDiffColKey') }}</th>
                  <th>{{ t('cap.tools.detail.configDiffColDefault') }}</th>
                  <th>{{ t('cap.tools.detail.configDiffColCurrent') }}</th>
                  <th class="td-col-status">{{ t('cap.tools.detail.configDiffColState') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in defaultDiffRows" :key="row.key">
                  <td class="cap-mono">{{ row.key }}</td>
                  <td class="cap-mono td-cell-muted">{{ row.defaultVal }}</td>
                  <td class="cap-mono">{{ row.currentVal }}</td>
                  <td class="td-col-status">
                    <span
                      class="td-status-badge"
                      :class="row.modified ? 'td-status-badge--warn' : 'td-status-badge--ok'"
                    >
                      <i class="cap-dot" :class="row.modified ? 'cap-dot--watch' : 'cap-dot--ok'" aria-hidden="true" />
                      {{
                        row.modified ? t('cap.tools.detail.configDiffModified') : t('cap.tools.detail.configDiffSame')
                      }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </q-expansion-item>
    </section>

    <!-- 3. 次要：配置字段定义（表格化编辑 Schema，默认折叠） -->
    <section class="td-section">
      <q-expansion-item dense-toggle :default-opened="false" class="td-collapse">
        <template #header>
          <div class="td-collapse__head">
            <span class="td-section__title">{{ t('cap.tools.detail.configSchemaTitle') }}</span>
            <span class="td-cell-sub">{{ t('cap.tools.detail.configSchemaHint') }}</span>
          </div>
        </template>
        <div class="td-collapse__body">
          <tool-schema-table
            :schema-json="schemaEditJson"
            editable
            show-raw-switch
            @update:schema-json="onSchemaEdit"
          />
          <div v-if="schemaEditDirty && !schemaParseError" class="td-section__foot">
            <q-btn
              unelevated
              dense
              no-caps
              size="sm"
              color="primary"
              icon="check"
              :label="t('cap.tools.detail.schemaApply')"
              @click="$emit('update:configSchemaJson', schemaEditJson)"
            />
          </div>
        </div>
      </q-expansion-item>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { configExtraKeys } from '../../features/tools/jsonSchemaBuilder';
import { prettyJSON } from './toolUi';
import type { Tool } from '../../features/tools/types';
import ToolSchemaForm from './ToolSchemaForm.vue';
import ToolKeyValueTable from './ToolKeyValueTable.vue';
import ToolSchemaTable from './ToolSchemaTable.vue';

const props = defineProps<{
  tool: Tool | null;
  configJson: string;
  saving: boolean;
}>();

const emit = defineEmits<{
  save: [];
  'update:configJson': [value: string];
  'update:configSchemaJson': [value: string];
}>();

const { t } = useI18n();

function parseObj(raw?: string): Record<string, unknown> {
  try {
    const v = JSON.parse(raw || '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

function isSecretKey(key: string): boolean {
  return /(secret|token|password|api_?key|passwd|credential)/i.test(key);
}

function formatCellValue(key: string, val: unknown): string {
  if (val === undefined) return '—';
  if (isSecretKey(key) && typeof val === 'string' && val.length > 0) return '••••••••';
  if (typeof val === 'boolean') return val ? t('cap.tools.detail.kvBoolOn') : t('cap.tools.detail.kvBoolOff');
  if (typeof val === 'object' && val !== null) return JSON.stringify(val);
  return String(val);
}

const hasConfigSchema = computed(() => {
  const s = parseObj(props.tool?.config_schema_json);
  const p = s.properties;
  return Boolean(p && typeof p === 'object' && Object.keys(p).length > 0);
});

const extraKeys = computed(() => {
  if (!props.tool || !hasConfigSchema.value) return [];
  return configExtraKeys(props.configJson, props.tool.config_schema_json);
});

const defaultObj = computed(() => parseObj(props.tool?.default_config_json));
const currentObj = computed(() => parseObj(props.configJson));
const hasDefaultConfig = computed(() => Object.keys(defaultObj.value).length > 0);

const defaultDiffRows = computed(() => {
  if (!hasDefaultConfig.value) return [];
  const keys = Array.from(new Set([...Object.keys(defaultObj.value), ...Object.keys(currentObj.value)])).sort();
  return keys.map((key) => {
    const defV = defaultObj.value[key];
    const curV = currentObj.value[key];
    const effectiveCur = curV === undefined ? defV : curV;
    const modified = JSON.stringify(effectiveCur) !== JSON.stringify(defV);
    return {
      key,
      defaultVal: formatCellValue(key, defV),
      currentVal: formatCellValue(key, effectiveCur),
      modified,
    };
  });
});

const modifiedCount = computed(() => defaultDiffRows.value.filter((r) => r.modified).length);
const hasModifiedFromDefault = computed(() => modifiedCount.value > 0);

const prettySchemaJson = computed(() => prettyJSON(props.tool?.config_schema_json || '{}'));
const schemaEditJson = ref('');
const schemaParseError = ref('');

watch(
  () => [props.tool?.id, props.tool?.config_schema_json],
  () => {
    schemaEditJson.value = prettySchemaJson.value;
    schemaParseError.value = '';
  },
  { immediate: true },
);

function onSchemaEdit(val: string) {
  schemaEditJson.value = val;
  try {
    JSON.parse(val || '{}');
    schemaParseError.value = '';
  } catch (err) {
    schemaParseError.value = err instanceof Error ? err.message : t('toolsPage.invalidJsonFallback');
  }
}

const schemaEditDirty = computed(() => {
  try {
    const a = JSON.stringify(JSON.parse(schemaEditJson.value || '{}'));
    const b = JSON.stringify(JSON.parse(prettySchemaJson.value || '{}'));
    return a !== b;
  } catch {
    return false;
  }
});

function resetToDefaults() {
  emit('update:configJson', JSON.stringify(defaultObj.value, null, 2));
}

function cleanExtraKeys() {
  if (!extraKeys.value.length) return;
  const next = { ...currentObj.value };
  for (const key of extraKeys.value) delete next[key];
  emit('update:configJson', JSON.stringify(next, null, 2));
}
</script>
