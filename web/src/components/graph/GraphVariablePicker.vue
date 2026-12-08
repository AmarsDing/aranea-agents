<template>
  <q-input
    ref="inputRef"
    :model-value="modelValue"
    dense
    outlined
    :label="label"
    autogrow
    type="textarea"
    class="app-field-md"
    @blur="recordSelection"
    @keyup="recordSelection"
    @click="recordSelection"
    @update:model-value="onInputModelUpdate"
  >
    <template #append>
      <q-btn
        flat
        dense
        round
        icon="data_object"
        size="sm"
        data-test="graph-var-picker-btn"
        :aria-label="t('domains.graphEditor.insertVariable')"
        @mousedown.prevent="recordSelection"
      >
        <q-tooltip>{{ t('domains.graphEditor.insertVariable') }}</q-tooltip>
        <q-menu v-model="showPicker" anchor="bottom right" self="top right" :offset="[0, 4]">
          <q-list dense class="app-menu-min-200 graph-variable-picker">
            <template v-if="nodes.length === 0 && stateFields.length === 0">
              <q-item>
                <q-item-section class="text-caption">{{ t('domains.graphEditor.noUpstreamVariables') }}</q-item-section>
              </q-item>
            </template>
            <template v-if="nodes.length > 0">
              <q-item-label header>{{ t('domains.graphEditor.upstreamNodeOutputs') }}</q-item-label>
              <q-item
                v-for="node in nodes"
                :key="node.id"
                clickable
                data-test="graph-var-node-item"
                @click="insertVariable(node.id, 'output')"
              >
                <q-item-section side>
                  <q-badge :color="nodeTypeColor(node.type)" :label="node.type" />
                </q-item-section>
                <q-item-section>
                  <q-item-label>{{ graphNodeDisplayLabel(node) }}</q-item-label>
                  <q-item-label caption>{{ '{{' + node.id + '.output}' + '}' }}</q-item-label>
                </q-item-section>
              </q-item>
            </template>
            <template v-if="stateFields.length > 0">
              <q-separator v-if="nodes.length > 0" />
              <q-item-label header>{{ t('domains.graphEditor.stateFieldsHeader') }}</q-item-label>
              <q-item
                v-for="field in stateFields"
                :key="field.name"
                clickable
                data-test="graph-var-state-item"
                @click="insertVariable('state', field.name)"
              >
                <q-item-section side>
                  <q-badge color="grey" label="state" />
                </q-item-section>
                <q-item-section>
                  <q-item-label>{{ field.name }}</q-item-label>
                  <q-item-label caption>{{ '{{state.' + field.name + '}' + '}' }}</q-item-label>
                </q-item-section>
              </q-item>
            </template>
          </q-list>
        </q-menu>
      </q-btn>
    </template>
  </q-input>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { NodeDef, StateFieldDef } from '../../features/graph/types';
import { graphNodeDisplayLabel } from '../../features/orchestration/teamNodeDisplay';

const props = defineProps<{
  modelValue: string;
  label?: string;
  nodes: NodeDef[];
  stateFields: StateFieldDef[];
}>();

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

const { t } = useI18n();

const showPicker = ref(false);
const inputRef = ref<{
  nativeEl?: HTMLTextAreaElement | HTMLInputElement | null;
  input?: HTMLTextAreaElement | HTMLInputElement | null;
  $el?: HTMLElement | null;
} | null>(null);
const savedSelection = ref<{ start: number; end: number } | null>(null);
const pendingCaret = ref<number | null>(null);

function applyCaret(pos: number) {
  const target = resolveNativeInput();
  if (!target || target.value.length < pos) return false;
  target.focus?.();
  target.setSelectionRange?.(pos, pos);
  return true;
}

watch(
  () => props.modelValue,
  () => {
    if (pendingCaret.value === null) return;
    const pos = pendingCaret.value;
    void nextTick(() => {
      if (applyCaret(pos)) {
        pendingCaret.value = null;
      }
    });
  },
);

function resolveNativeInput(): HTMLTextAreaElement | HTMLInputElement | null {
  const refVal = inputRef.value;
  if (!refVal) return null;
  if (refVal.nativeEl) return refVal.nativeEl;
  if (refVal.input) return refVal.input;
  if (refVal.$el && typeof refVal.$el.querySelector === 'function') {
    return refVal.$el.querySelector<HTMLTextAreaElement | HTMLInputElement>('textarea, input');
  }
  return null;
}

function recordSelection() {
  const el = resolveNativeInput();
  if (!el || typeof el.selectionStart !== 'number') return;
  savedSelection.value = {
    start: el.selectionStart,
    end: typeof el.selectionEnd === 'number' ? el.selectionEnd : el.selectionStart,
  };
}

function onInputModelUpdate(v: string | number | null) {
  emit('update:modelValue', String(v ?? ''));
  void nextTick(recordSelection);
}

function nodeTypeColor(type: string): string {
  const map: Record<string, string> = {
    llm: 'blue',
    agent: 'green',
    tool: 'amber',
    function: 'purple',
    router: 'grey',
    join: 'purple',
    hitl: 'orange',
  };
  return map[type] ?? 'grey';
}

function insertVariable(source: string, field: string) {
  const variable = `{{${source}.${field}}}`;
  const current = props.modelValue ?? '';
  const el = resolveNativeInput();
  let start = current.length;
  let end = current.length;

  if (savedSelection.value) {
    start = Math.min(Math.max(0, savedSelection.value.start), current.length);
    end = Math.min(Math.max(start, savedSelection.value.end), current.length);
  } else if (el && typeof el.selectionStart === 'number') {
    start = Math.min(Math.max(0, el.selectionStart), current.length);
    end = Math.min(Math.max(start, el.selectionEnd ?? start), current.length);
  }

  const nextValue = current.slice(0, start) + variable + current.slice(end);
  const nextCursor = start + variable.length;
  savedSelection.value = { start: nextCursor, end: nextCursor };
  pendingCaret.value = nextCursor;
  emit('update:modelValue', nextValue);
  showPicker.value = false;

  void nextTick(() => {
    if (pendingCaret.value !== null && applyCaret(pendingCaret.value)) {
      pendingCaret.value = null;
    }
  });
}
</script>
