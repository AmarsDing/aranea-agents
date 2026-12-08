// Container: approved — 「记一条」与「改正」共用的对话框：改正只改内容；新建可选类型和写给谁。提交由页面处理。
<template>
  <AppDialog
    :model-value="open"
    :title="mode === 'refine' ? t('memoryPage.detail.refine') : t('memoryPage.create.title')"
    size="sm"
    persistent
    :loading="saving"
    @update:model-value="emit('update:open', !!$event)"
  >
    <div class="mem-form">
      <q-input
        v-model="statement"
        outlined
        autogrow
        autofocus
        :label="t('memoryPage.create.statement')"
        :rules="[(v: string) => !!v.trim() || t('memoryPage.create.statementRequired')]"
        @keydown.ctrl.enter.prevent="submit"
      />
      <div v-if="mode === 'create'" class="mem-form__row">
        <q-select
          v-model="factKind"
          outlined
          dense
          emit-value
          map-options
          options-dense
          :label="t('memoryPage.create.kind')"
          :options="kindOptions"
        />
        <q-select
          v-model="owner"
          outlined
          dense
          emit-value
          map-options
          options-dense
          :label="t('memoryPage.create.owner')"
          :options="ownerOptions"
        >
          <template #after>
            <AppHintTip :text="t('memoryPage.create.ownerTip')" />
          </template>
        </q-select>
      </div>
    </div>
    <template #actions>
      <q-btn
        flat
        no-caps
        :label="t('memoryPage.create.cancel')"
        :disable="saving"
        @click="emit('update:open', false)"
      />
      <q-btn
        unelevated
        no-caps
        color="primary"
        :label="mode === 'refine' ? t('memoryPage.detail.refine') : t('memoryPage.create.submit')"
        :disable="!statement.trim() || (mode === 'refine' && statement.trim() === initial.trim())"
        :loading="saving"
        @click="submit"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../../components/common/AppDialog.vue';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import { kindKey } from '../memoryLabels';
import type { NewMemoryInput } from '../composables/useMemoryLibrary';

const props = defineProps<{
  open: boolean;
  mode: 'refine' | 'create';
  /** 改正时的原文 */
  initial: string;
  agentName: string;
  saving: boolean;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  refine: [statement: string];
  create: [input: NewMemoryInput];
}>();

const { t } = useI18n();

const statement = ref('');
const factKind = ref('preference');
const owner = ref<NewMemoryInput['owner']>('agent');

// 与后端持久化白名单对齐（biz/memory_write_pipeline.go factKindWhitelist）+ 笔记
const kindOptions = computed(() =>
  ['preference', 'goal', 'constraint', 'decision', 'profile', 'relationship', 'note', 'fact'].map((value) => ({
    label: t(`memoryPage.kind.${kindKey(value)}`),
    value,
  })),
);
const ownerOptions = computed(() => [
  { value: 'agent', label: t('memoryPage.create.ownerAgent', { name: props.agentName || 'Agent' }) },
  { value: 'shared', label: t('memoryPage.create.ownerShared') },
  { value: 'workspace', label: t('memoryPage.create.ownerWorkspace') },
]);

watch(
  () => props.open,
  (open) => {
    if (!open) return;
    statement.value = props.mode === 'refine' ? props.initial : '';
    factKind.value = 'preference';
    owner.value = 'agent';
  },
);

function submit() {
  const text = statement.value.trim();
  if (!text) return;
  if (props.mode === 'refine') emit('refine', text);
  else emit('create', { statement: text, factKind: factKind.value, owner: owner.value });
}
</script>
