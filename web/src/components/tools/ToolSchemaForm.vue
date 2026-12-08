<template>
  <div class="schema-form">
    <div v-if="hasProperties" class="td-table-wrap">
      <table class="td-table td-table--form">
        <tbody>
          <tr v-for="(def, key) in properties" :key="key">
            <th class="schema-form__cell-label" scope="row">
              <div class="schema-form__label-row">
                <span class="schema-form__title">{{ def.title || key }}</span>
                <span v-if="requiredSet.has(key)" class="td-req-pill td-req-pill--yes">
                  {{ $t('cap.tools.detail.schemaRequiredYes') }}
                </span>
                <button v-if="def.description" type="button" class="app-hint-btn" :aria-label="`${def.title || key}说明`">
                  <q-icon name="error_outline" size="14px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                    {{ def.description }}
                  </q-tooltip>
                </button>
              </div>
              <div v-if="def.title && def.title !== key" class="td-cell-sub cap-mono">{{ key }}</div>
            </th>
            <td class="schema-form__cell-control">
              <q-toggle
                v-if="def.type === 'boolean'"
                :model-value="Boolean(getValue(key))"
                dense
                color="primary"
                :label="getValue(key) ? $t('cap.tools.detail.kvBoolOn') : $t('cap.tools.detail.kvBoolOff')"
                @update:model-value="setValue(key, $event)"
              />

              <q-select
                v-else-if="def.enum"
                :model-value="getValue(key)"
                :options="def.enum"
                dense
                outlined
                emit-value
                options-dense
                class="td-inline-input"
                @update:model-value="setValue(key, $event)"
              />

              <q-input
                v-else-if="def.type === 'number' || def.type === 'integer'"
                :model-value="getInputValue(key)"
                type="number"
                dense
                outlined
                clearable
                class="td-inline-input cap-mono"
                @update:model-value="setNumberValue(key, $event)"
              />

              <q-input
                v-else-if="isPassword(def)"
                :model-value="getInputValue(key)"
                :type="showPassword[key] ? 'text' : 'password'"
                dense
                outlined
                class="td-inline-input"
                @update:model-value="setValue(key, $event)"
              >
                <template #append>
                  <q-icon
                    :name="showPassword[key] ? 'visibility_off' : 'visibility'"
                    size="16px"
                    class="cursor-pointer"
                    @click="togglePassword(key)"
                  />
                </template>
              </q-input>

              <div v-else-if="def.type === 'object'" class="schema-form__nested">
                <tool-schema-form
                  :schema-json="objectSchemaJson(def)"
                  :model-value="getObjectValue(key)"
                  @update:model-value="setValue(key, $event)"
                />
              </div>

              <div v-else-if="def.type === 'array' && def.items?.type === 'string'" class="schema-form__array">
                <div v-for="(_, idx) in getArrayValue(key)" :key="idx" class="schema-form__array-row">
                  <q-input
                    :model-value="getArrayValue(key)[idx]"
                    dense
                    outlined
                    class="td-inline-input col"
                    @update:model-value="setArrayItem(key, idx, String($event ?? ''))"
                  />
                  <q-btn
                    flat
                    dense
                    round
                    icon="close"
                    size="sm"
                    :aria-label="$t('toolsPage.schemaForm.removeItem')"
                    @click="removeArrayItem(key, idx)"
                  />
                </div>
                <q-btn
                  flat
                  dense
                  no-caps
                  icon="add"
                  size="sm"
                  color="primary"
                  :label="$t('toolsPage.schemaForm.add')"
                  @click="addArrayItem(key)"
                />
              </div>

              <q-input
                v-else
                :model-value="getInputValue(key)"
                dense
                outlined
                class="td-inline-input"
                @update:model-value="setValue(key, $event)"
              />
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else class="td-empty-line">{{ $t('toolsPage.schemaForm.empty') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue';

type SchemaProperty = {
  type?: string;
  title?: string;
  description?: string;
  enum?: string[];
  default?: unknown;
  format?: string;
  items?: { type?: string };
  properties?: Record<string, unknown>;
};

const props = defineProps<{
  schemaJson: string;
  modelValue: string;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

const showPassword = reactive<Record<string, boolean>>({});

const schema = computed(() => {
  try {
    return JSON.parse(props.schemaJson || '{}');
  } catch {
    return {};
  }
});

const properties = computed<Record<string, SchemaProperty>>(() => schema.value.properties ?? {});

const requiredSet = computed(() => new Set<string>(Array.isArray(schema.value.required) ? schema.value.required : []));

const hasProperties = computed(() => Object.keys(properties.value).length > 0);

const data = computed<Record<string, unknown>>(() => {
  try {
    return JSON.parse(props.modelValue || '{}');
  } catch {
    return {};
  }
});

function isPassword(def: SchemaProperty): boolean {
  return def.format === 'password' || def.format === 'secret';
}

function togglePassword(key: string) {
  showPassword[key] = !showPassword[key];
}

function getValue(key: string): string | number | boolean | null {
  const v = data.value[key] ?? properties.value[key]?.default ?? '';
  if (typeof v === 'boolean' || typeof v === 'number') return v;
  return v == null ? null : String(v);
}

function getInputValue(key: string): string | number | null {
  const v = getValue(key);
  if (typeof v === 'boolean') return v ? 1 : 0;
  return v;
}

function getArrayValue(key: string): string[] {
  const v = data.value[key];
  if (Array.isArray(v)) return v as string[];
  return [];
}

function getObjectValue(key: string): string {
  const v = data.value[key];
  if (v && typeof v === 'object') return JSON.stringify(v, null, 2);
  return '{}';
}

function objectSchemaJson(def: SchemaProperty): string {
  return JSON.stringify({ type: 'object', properties: def.properties ?? {} });
}

function setValue(key: string, val: unknown) {
  let parsed = val;
  if (typeof val === 'string' && properties.value[key]?.type === 'object') {
    try {
      parsed = JSON.parse(val);
    } catch {
      parsed = val;
    }
  }
  const next = { ...data.value, [key]: parsed };
  emit('update:modelValue', JSON.stringify(next, null, 2));
}

/** 数字字段：清空（null/''）→ 移除 key 回退默认；非法中间输入忽略，避免 Number('')=0 误写。 */
function setNumberValue(key: string, val: string | number | null) {
  if (val === null || val === '') {
    const next = { ...data.value };
    delete next[key];
    emit('update:modelValue', JSON.stringify(next, null, 2));
    return;
  }
  const n = Number(val);
  if (Number.isNaN(n)) return;
  setValue(key, n);
}

function setArrayItem(key: string, idx: number, val: string) {
  const arr = [...getArrayValue(key)];
  arr[idx] = val;
  const next = { ...data.value, [key]: arr };
  emit('update:modelValue', JSON.stringify(next, null, 2));
}

function addArrayItem(key: string) {
  const arr = [...getArrayValue(key), ''];
  const next = { ...data.value, [key]: arr };
  emit('update:modelValue', JSON.stringify(next, null, 2));
}

function removeArrayItem(key: string, idx: number) {
  const arr = [...getArrayValue(key)];
  arr.splice(idx, 1);
  const next = { ...data.value, [key]: arr };
  emit('update:modelValue', JSON.stringify(next, null, 2));
}
</script>
