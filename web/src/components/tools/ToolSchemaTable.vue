<template>
  <div class="td-schema">
    <div v-if="title || editable || showRawSwitch" class="td-table-head">
      <div class="td-table-head__left">
        <span v-if="title" class="td-table-head__title">{{ title }}</span>
        <span v-if="hint" class="td-table-head__hint">{{ hint }}</span>
      </div>
      <div class="td-table-head__actions">
        <q-btn
          v-if="editable && !showRaw"
          flat
          dense
          no-caps
          size="sm"
          icon="add"
          color="primary"
          :label="t('cap.tools.detail.schemaAddField')"
          @click="addRow"
        />
        <q-btn
          v-if="showRawSwitch && (rows.length > 0 || editable)"
          flat
          dense
          round
          size="sm"
          :icon="showRaw ? 'table_rows' : 'code'"
          :aria-label="t('cap.tools.detail.schemaRawToggle')"
          @click="toggleRaw"
        >
          <q-tooltip>{{
            showRaw ? t('toolsPage.schemaBuilder.fieldView') : t('cap.tools.detail.schemaRawToggle')
          }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <template v-if="showRaw">
      <tool-json-block v-if="!editable" :text="prettyRaw" />
      <template v-else>
        <q-input
          :model-value="rawDraft"
          type="textarea"
          outlined
          autogrow
          dense
          class="td-inline-input cap-mono"
          @update:model-value="onRawInput(String($event ?? '{}'))"
        />
        <p v-if="rawError" class="cap-note cap-note--alert q-mt-xs" role="alert">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <span class="cap-note__body">{{ rawError }}</span>
        </p>
      </template>
    </template>

    <template v-else-if="editable">
      <div v-if="editRows.length" class="td-table-wrap">
        <table class="td-table td-table--editable">
          <thead>
            <tr>
              <th class="td-schema__col-key">{{ t('cap.tools.detail.schemaColKey') }}</th>
              <th class="td-schema__col-title">{{ t('cap.tools.detail.schemaColTitle') }}</th>
              <th class="td-schema__col-type">{{ t('cap.tools.detail.schemaColType') }}</th>
              <th class="td-schema__col-req">{{ t('cap.tools.detail.schemaColRequired') }}</th>
              <th>{{ t('cap.tools.detail.schemaColDesc') }}</th>
              <th class="td-schema__col-act" />
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, idx) in editRows" :key="idx">
              <td class="td-schema__col-key">
                <q-input
                  :model-value="row.key"
                  dense
                  outlined
                  class="td-inline-input cap-mono"
                  :placeholder="t('cap.tools.detail.kvKeyPlaceholder')"
                  @update:model-value="updateEditRow(idx, { key: String($event ?? '') })"
                />
              </td>
              <td class="td-schema__col-title">
                <q-input
                  :model-value="row.title"
                  dense
                  outlined
                  class="td-inline-input"
                  @update:model-value="updateEditRow(idx, { title: String($event ?? '') })"
                />
              </td>
              <td class="td-schema__col-type">
                <q-select
                  :model-value="row.type"
                  dense
                  outlined
                  emit-value
                  map-options
                  options-dense
                  class="td-inline-input"
                  :options="typeOptions"
                  @update:model-value="updateEditRow(idx, { type: $event as SchemaFieldType })"
                />
              </td>
              <td class="td-schema__col-req">
                <q-toggle
                  :model-value="row.required"
                  dense
                  color="primary"
                  @update:model-value="updateEditRow(idx, { required: Boolean($event) })"
                />
              </td>
              <td>
                <q-input
                  :model-value="row.description"
                  dense
                  outlined
                  class="td-inline-input"
                  @update:model-value="updateEditRow(idx, { description: String($event ?? '') })"
                />
              </td>
              <td class="td-schema__col-act">
                <q-btn
                  flat
                  dense
                  round
                  size="sm"
                  icon="close"
                  :aria-label="t('toolsPage.schemaBuilder.removeField')"
                  @click="removeRow(idx)"
                >
                  <q-tooltip>{{ t('toolsPage.schemaBuilder.removeField') }}</q-tooltip>
                </q-btn>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="td-empty-line">{{ emptyText || t('toolsPage.schemaBuilder.empty') }}</div>
    </template>

    <template v-else>
      <div v-if="rows.length" class="td-table-wrap">
        <table class="td-table">
          <thead>
            <tr>
              <th>{{ t('cap.tools.detail.schemaColKey') }}</th>
              <th>{{ t('cap.tools.detail.schemaColType') }}</th>
              <th>{{ t('cap.tools.detail.schemaColRequired') }}</th>
              <th>{{ t('cap.tools.detail.schemaColDesc') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in rows" :key="row.key">
              <td>
                <div class="td-cell-main cap-mono">{{ row.key }}</div>
                <div v-if="row.title && row.title !== row.key" class="td-cell-sub">{{ row.title }}</div>
              </td>
              <td>
                <span class="td-type-pill cap-mono">{{ row.type }}</span>
              </td>
              <td>
                <span class="td-req-pill" :class="{ 'td-req-pill--yes': row.required }">
                  {{ row.required ? t('cap.tools.detail.schemaRequiredYes') : t('cap.tools.detail.schemaRequiredNo') }}
                </span>
              </td>
              <td>
                <div class="td-cell-desc">{{ row.description || '—' }}</div>
                <div v-if="row.enumText" class="td-cell-sub cap-mono">
                  {{ t('cap.tools.detail.schemaEnumPrefix') }}{{ row.enumText }}
                </div>
                <div v-if="row.defaultText" class="td-cell-sub cap-mono">
                  {{ t('cap.tools.detail.schemaDefaultPrefix') }}{{ row.defaultText }}
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="td-empty-line">{{ emptyText || t('cap.tools.detail.schemaNoFields') }}</div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  buildSchemaFromFields,
  emptySchemaField,
  parseSchemaFields,
  type SchemaFieldRow,
  type SchemaFieldType,
} from '../../features/tools/jsonSchemaBuilder';
import { prettyJSON } from './toolUi';
import ToolJsonBlock from './ToolJsonBlock.vue';

type ReadonlySchemaRow = {
  key: string;
  title: string;
  type: string;
  required: boolean;
  description: string;
  enumText: string;
  defaultText: string;
};

const props = withDefaults(
  defineProps<{
    schemaJson: string;
    title?: string;
    hint?: string;
    emptyText?: string;
    editable?: boolean;
    showRawSwitch?: boolean;
  }>(),
  {
    title: '',
    hint: '',
    emptyText: '',
    editable: false,
    showRawSwitch: true,
  },
);

const emit = defineEmits<{ 'update:schemaJson': [value: string] }>();

const { t } = useI18n();
const showRaw = ref(false);
const editRows = ref<SchemaFieldRow[]>([]);
const rawDraft = ref('');
const rawError = ref('');

const typeOptions = computed(() => [
  { label: t('toolsPage.schemaBuilder.typeString'), value: 'string' },
  { label: t('toolsPage.schemaBuilder.typeNumber'), value: 'number' },
  { label: t('toolsPage.schemaBuilder.typeInteger'), value: 'integer' },
  { label: t('toolsPage.schemaBuilder.typeBoolean'), value: 'boolean' },
]);

const prettyRaw = computed(() => prettyJSON(props.schemaJson || '{}'));

const rows = computed<ReadonlySchemaRow[]>(() => {
  try {
    const parsed = JSON.parse(props.schemaJson || '{}') as {
      properties?: Record<string, Record<string, unknown>>;
      required?: string[];
    };
    const properties = parsed?.properties ?? {};
    const requiredSet = new Set(parsed?.required ?? []);
    return Object.entries(properties).map(([key, def]) => {
      const itemType =
        def.type === 'array' && def.items && typeof def.items === 'object' && 'type' in def.items
          ? `${String((def.items as { type?: unknown }).type ?? 'any')}[]`
          : String(def.type ?? 'string');
      return {
        key,
        title: typeof def.title === 'string' ? def.title : '',
        type: itemType,
        required: requiredSet.has(key),
        description: typeof def.description === 'string' ? def.description : '',
        enumText: Array.isArray(def.enum) ? def.enum.map(String).join(' / ') : '',
        defaultText: def.default !== undefined ? JSON.stringify(def.default) : '',
      };
    });
  } catch {
    return [];
  }
});

watch(
  () => props.schemaJson,
  (val) => {
    if (!props.editable) return;
    if (showRaw.value) {
      rawDraft.value = prettyJSON(val || '{}');
      rawError.value = '';
      return;
    }
    if (val === buildSchemaFromFields(editRows.value)) return;
    editRows.value = parseSchemaFields(val);
  },
  { immediate: true },
);

function emitEditSchema() {
  emit('update:schemaJson', buildSchemaFromFields(editRows.value));
}

function updateEditRow(idx: number, patch: Partial<SchemaFieldRow>) {
  const row = editRows.value[idx];
  if (!row) return;
  Object.assign(row, patch);
  emitEditSchema();
}

function addRow() {
  editRows.value.push(emptySchemaField());
}

function removeRow(idx: number) {
  editRows.value.splice(idx, 1);
  emitEditSchema();
}

function onRawInput(val: string) {
  rawDraft.value = val;
  try {
    JSON.parse(val || '{}');
    rawError.value = '';
    emit('update:schemaJson', val);
  } catch (err) {
    rawError.value = err instanceof Error ? err.message : t('toolsPage.invalidJsonFallback');
  }
}

function toggleRaw() {
  if (!showRaw.value) {
    rawDraft.value = prettyRaw.value;
    rawError.value = '';
  } else if (props.editable && !rawError.value) {
    editRows.value = parseSchemaFields(rawDraft.value);
  }
  showRaw.value = !showRaw.value;
}
</script>
