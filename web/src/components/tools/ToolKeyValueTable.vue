<template>
  <div class="td-kv">
    <div v-if="title || !readonly" class="td-table-head">
      <span v-if="title" class="td-table-head__title">{{ title }}</span>
      <span v-else class="td-table-head__spacer" />
      <div class="td-table-head__actions">
        <q-btn
          v-if="!readonly"
          flat
          dense
          no-caps
          size="sm"
          icon="add"
          color="primary"
          :label="addLabel || t('cap.tools.detail.kvAddRow')"
          @click="addRow"
        />
      </div>
    </div>

    <div v-if="rows.length" class="td-table-wrap">
      <table class="td-table td-table--editable">
        <thead>
          <tr>
            <th class="td-kv__col-key">{{ keyHeader || t('cap.tools.detail.kvColKey') }}</th>
            <th v-if="!readonly" class="td-kv__col-type">{{ t('cap.tools.detail.kvColType') }}</th>
            <th>{{ t('cap.tools.detail.kvColValue') }}</th>
            <th v-if="!readonly" class="td-kv__col-act" />
          </tr>
        </thead>
        <tbody>
          <tr v-for="(row, idx) in rows" :key="row.uid">
            <td class="td-kv__col-key">
              <span v-if="readonly" class="cap-mono">{{ row.key }}</span>
              <q-input
                v-else
                :model-value="row.key"
                dense
                outlined
                class="td-inline-input cap-mono"
                :placeholder="t('cap.tools.detail.kvKeyPlaceholder')"
                @update:model-value="updateRow(idx, { key: String($event ?? '') })"
              />
            </td>
            <td v-if="!readonly" class="td-kv__col-type">
              <q-select
                :model-value="row.type"
                dense
                outlined
                emit-value
                map-options
                options-dense
                class="td-inline-input"
                :options="typeOptions"
                @update:model-value="onTypeChange(idx, $event as KvType)"
              />
            </td>
            <td>
              <template v-if="readonly">
                <span class="cap-mono td-kv__readonly-val">{{ formatReadonlyValue(row) }}</span>
              </template>
              <template v-else-if="row.type === 'boolean'">
                <q-toggle
                  :model-value="row.boolVal"
                  dense
                  color="primary"
                  :label="row.boolVal ? t('cap.tools.detail.kvBoolOn') : t('cap.tools.detail.kvBoolOff')"
                  @update:model-value="updateRow(idx, { boolVal: Boolean($event) })"
                />
              </template>
              <template v-else-if="row.type === 'number'">
                <q-input
                  :model-value="row.strVal"
                  type="number"
                  dense
                  outlined
                  class="td-inline-input cap-mono"
                  :placeholder="t('cap.tools.detail.kvValuePlaceholder')"
                  @update:model-value="updateRow(idx, { strVal: String($event ?? '') })"
                />
              </template>
              <template v-else-if="isSecretKey(row.key) && row.type === 'string'">
                <q-input
                  :model-value="row.strVal"
                  :type="revealed[row.uid] ? 'text' : 'password'"
                  dense
                  outlined
                  class="td-inline-input"
                  :placeholder="t('cap.tools.detail.kvValuePlaceholder')"
                  @update:model-value="updateRow(idx, { strVal: String($event ?? '') })"
                >
                  <template #append>
                    <q-icon
                      :name="revealed[row.uid] ? 'visibility_off' : 'visibility'"
                      size="16px"
                      class="cursor-pointer"
                      @click="revealed[row.uid] = !revealed[row.uid]"
                    />
                  </template>
                </q-input>
              </template>
              <template v-else>
                <q-input
                  :model-value="row.strVal"
                  dense
                  outlined
                  class="td-inline-input"
                  :class="{ 'cap-mono': row.type === 'json' }"
                  :placeholder="t('cap.tools.detail.kvValuePlaceholder')"
                  @update:model-value="updateRow(idx, { strVal: String($event ?? '') })"
                />
              </template>
            </td>
            <td v-if="!readonly" class="td-kv__col-act">
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="close"
                :aria-label="t('cap.common.remove')"
                @click="removeRow(idx)"
              >
                <q-tooltip>{{ t('cap.common.remove') }}</q-tooltip>
              </q-btn>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else class="td-empty-line">
      {{ emptyText || t('cap.tools.detail.kvEmptyConfig') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

type KvType = 'string' | 'number' | 'boolean' | 'json';

type KvRow = {
  uid: number;
  key: string;
  type: KvType;
  strVal: string;
  boolVal: boolean;
};

const props = withDefaults(
  defineProps<{
    modelValue: string;
    title?: string;
    keyHeader?: string;
    addLabel?: string;
    emptyText?: string;
    readonly?: boolean;
  }>(),
  {
    title: '',
    keyHeader: '',
    addLabel: '',
    emptyText: '',
    readonly: false,
  },
);

const emit = defineEmits<{ 'update:modelValue': [value: string] }>();

const { t } = useI18n();
const rows = ref<KvRow[]>([]);
const revealed = reactive<Record<number, boolean>>({});
let nextUid = 1;
let lastEmitted = '';

const typeOptions = computed(() => [
  { label: t('cap.tools.detail.kvTypeString'), value: 'string' },
  { label: t('cap.tools.detail.kvTypeNumber'), value: 'number' },
  { label: t('cap.tools.detail.kvTypeBoolean'), value: 'boolean' },
  { label: t('cap.tools.detail.kvTypeJson'), value: 'json' },
]);

function isSecretKey(key: string): boolean {
  return /(secret|token|password|api_?key|passwd|credential)/i.test(key);
}

function parseJsonToRows(raw: string): KvRow[] {
  let obj: unknown;
  try {
    obj = JSON.parse(raw || '{}');
  } catch {
    return [];
  }
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return [];
  return Object.entries(obj as Record<string, unknown>).map(([key, val]) => {
    if (typeof val === 'boolean') {
      return { uid: nextUid++, key, type: 'boolean', strVal: String(val), boolVal: val };
    }
    if (typeof val === 'number') {
      return { uid: nextUid++, key, type: 'number', strVal: String(val), boolVal: false };
    }
    if (val !== null && typeof val === 'object') {
      return { uid: nextUid++, key, type: 'json', strVal: JSON.stringify(val), boolVal: false };
    }
    return { uid: nextUid++, key, type: 'string', strVal: val == null ? '' : String(val), boolVal: false };
  });
}

function serializeRows(list: KvRow[]): string {
  const out: Record<string, unknown> = {};
  for (const row of list) {
    const k = row.key.trim();
    if (!k) continue;
    if (row.type === 'boolean') {
      out[k] = row.boolVal;
    } else if (row.type === 'number') {
      const n = Number(row.strVal);
      out[k] = row.strVal.trim() === '' || Number.isNaN(n) ? 0 : n;
    } else if (row.type === 'json') {
      try {
        out[k] = JSON.parse(row.strVal || 'null');
      } catch {
        out[k] = row.strVal;
      }
    } else {
      out[k] = row.strVal;
    }
  }
  return JSON.stringify(out, null, 2);
}

watch(
  () => props.modelValue,
  (val) => {
    if (val === lastEmitted) return;
    rows.value = parseJsonToRows(val);
    lastEmitted = val;
  },
  { immediate: true },
);

function emitCurrent() {
  const next = serializeRows(rows.value);
  lastEmitted = next;
  emit('update:modelValue', next);
}

function updateRow(idx: number, patch: Partial<KvRow>) {
  const target = rows.value[idx];
  if (!target) return;
  Object.assign(target, patch);
  emitCurrent();
}

function onTypeChange(idx: number, nextType: KvType) {
  const target = rows.value[idx];
  if (!target) return;
  target.type = nextType;
  if (nextType === 'boolean') {
    target.boolVal = target.strVal === 'true' || target.boolVal;
  } else if (nextType === 'number' && Number.isNaN(Number(target.strVal))) {
    target.strVal = '0';
  }
  emitCurrent();
}

function addRow() {
  rows.value.push({ uid: nextUid++, key: '', type: 'string', strVal: '', boolVal: false });
}

function removeRow(idx: number) {
  rows.value.splice(idx, 1);
  emitCurrent();
}

function formatReadonlyValue(row: KvRow): string {
  if (row.type === 'boolean') return row.boolVal ? t('cap.tools.detail.kvBoolOn') : t('cap.tools.detail.kvBoolOff');
  if (isSecretKey(row.key) && row.strVal) return '••••••••';
  return row.strVal || '—';
}
</script>
