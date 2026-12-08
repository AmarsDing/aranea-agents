<template>
  <div class="column q-gutter-sm tool-schema-builder">
    <div class="tool-schema-builder__head">
      <div class="tool-schema-builder__title-wrap">
        <span class="tool-schema-builder__title">{{ title }}</span>
        <button v-if="hint" type="button" class="app-hint-btn" :aria-label="`${title}说明`">
          <q-icon name="error_outline" size="14px" aria-hidden="true" />
          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
            {{ hint }}
          </q-tooltip>
        </button>
      </div>
      <div class="tool-schema-builder__actions">
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="add"
          :aria-label="$t('toolsPage.schemaBuilder.addField')"
          :disable="readonly"
          @click="addRow"
        >
          <q-tooltip>{{ $t('toolsPage.schemaBuilder.addField') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          size="sm"
          :icon="showJson ? 'view_list' : 'data_object'"
          :aria-label="showJson ? $t('toolsPage.schemaBuilder.fieldView') : 'JSON'"
          @click="toggleJson"
        >
          <q-tooltip>{{ showJson ? $t('toolsPage.schemaBuilder.fieldView') : '切换 JSON 源码视图' }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <div v-if="!showJson" class="column q-gutter-sm">
      <div v-for="(row, idx) in rows" :key="row.key || `row-${idx}`" class="tool-schema-builder__field-card">
        <div class="app-form-field-grid app-form-field-grid--2col">
          <q-input
            :model-value="row.key"
            dense
            outlined
            :label="$t('toolsPage.schemaBuilder.fieldKey')"
            :readonly="readonly"
            @update:model-value="updateRow(idx, { key: String($event ?? '') })"
          />
          <q-select
            :model-value="row.type"
            dense
            outlined
            emit-value
            map-options
            :label="$t('toolsPage.schemaBuilder.fieldType')"
            :readonly="readonly"
            :disable="readonly"
            :options="typeOptions"
            @update:model-value="updateRow(idx, { type: $event as SchemaFieldType })"
          />
          <q-input
            :model-value="row.title"
            dense
            outlined
            :label="$t('toolsPage.schemaBuilder.fieldTitle')"
            :readonly="readonly"
            @update:model-value="updateRow(idx, { title: String($event ?? '') })"
          />
          <q-toggle
            :model-value="row.required"
            :label="$t('toolsPage.schemaBuilder.fieldRequired')"
            dense
            :disable="readonly"
            @update:model-value="updateRow(idx, { required: Boolean($event) })"
          />
          <q-input
            class="app-grid-span-full"
            :model-value="row.description"
            dense
            outlined
            :label="$t('toolsPage.schemaBuilder.fieldDesc')"
            :readonly="readonly"
            @update:model-value="updateRow(idx, { description: String($event ?? '') })"
          />
          <q-input
            v-if="row.type === 'string'"
            class="app-grid-span-full"
            :model-value="row.enumValues"
            dense
            outlined
            :label="$t('toolsPage.schemaBuilder.fieldEnum')"
            :readonly="readonly"
            @update:model-value="updateRow(idx, { enumValues: String($event ?? '') })"
          />
        </div>
        <div v-if="!readonly" class="row justify-end q-mt-xs">
          <q-btn
            flat
            dense
            round
            icon="delete"
            size="sm"
            class="app-registry-icon-btn"
            :aria-label="$t('toolsPage.schemaBuilder.removeField')"
            @click="removeRow(idx)"
          >
            <q-tooltip>{{ $t('toolsPage.schemaBuilder.removeField') }}</q-tooltip>
          </q-btn>
        </div>
      </div>
      <div v-if="!rows.length" class="app-registry-muted-caption">{{ $t('toolsPage.schemaBuilder.empty') }}</div>
    </div>

    <q-input
      v-else
      :model-value="modelValue"
      type="textarea"
      outlined
      autogrow
      dense
      class="app-field-long"
      :label="title + ' (JSON)'"
      :readonly="readonly"
      @update:model-value="$emit('update:modelValue', String($event ?? '{}'))"
    />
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
} from '../../../features/tools/jsonSchemaBuilder';

const props = defineProps<{
  modelValue: string;
  title: string;
  hint: string;
  readonly?: boolean;
}>();

const emit = defineEmits<{ 'update:modelValue': [value: string] }>();

const showJson = ref(false);
const rows = ref<SchemaFieldRow[]>([]);

const { t } = useI18n();

const typeOptions = computed(() => [
  { label: t('toolsPage.schemaBuilder.typeString'), value: 'string' },
  { label: t('toolsPage.schemaBuilder.typeNumber'), value: 'number' },
  { label: t('toolsPage.schemaBuilder.typeInteger'), value: 'integer' },
  { label: t('toolsPage.schemaBuilder.typeBoolean'), value: 'boolean' },
]);

function syncRowsFromJson(json: string) {
  rows.value = parseSchemaFields(json);
}

watch(
  () => props.modelValue,
  (v) => {
    if (showJson.value) return;
    // 回声比较：传入值与本组件 rows 当前产出一致 → 这是 emit 回流，跳过；
    // 不一致 → 外部变更（如 applyTemplate 替换 schema），必须重同步 rows，
    // 否则下一次行编辑会用旧 rows 覆盖外部刚注入的 schema。
    if (v === buildSchemaFromFields(rows.value)) return;
    syncRowsFromJson(v);
  },
  { immediate: true },
);

function emitSchema() {
  emit('update:modelValue', buildSchemaFromFields(rows.value));
}

function updateRow(idx: number, patch: Partial<SchemaFieldRow>) {
  const row = rows.value[idx];
  if (!row) return;
  Object.assign(row, patch);
  emitSchema();
}

function addRow() {
  rows.value.push(emptySchemaField());
  emitSchema();
}

function removeRow(idx: number) {
  rows.value.splice(idx, 1);
  emitSchema();
}

function toggleJson() {
  if (!showJson.value) {
    emitSchema();
  } else {
    syncRowsFromJson(props.modelValue);
  }
  showJson.value = !showJson.value;
}
</script>
