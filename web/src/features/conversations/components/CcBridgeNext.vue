<template>
  <!--
    编码任务结束后：接着做（同工具 / 换工具）、从某个检查点重来。都是新任务，工作树从这次的进度或检查点起步，
    原任务不动。交给谁用下拉选（附能否直接干活、额度节奏），说明收在感叹号里。
  -->
  <section class="cc-next" :aria-label="t('cc.bridge.next.label')">
    <div class="cc-next__head">
      <b>{{ redoFrom ? t('cc.bridge.next.redoing', { seq: redoFrom.seq }) : t('cc.bridge.next.label') }}</b>
      <AppHintTip :text="t('cc.bridge.next.hint')" />
      <button v-if="redoFrom" type="button" class="cc-next__link" @click="cancelRedo">
        {{ t('cc.bridge.next.cancelRedo') }}
      </button>
    </div>
    <div class="cc-next__row">
      <q-select
        v-model="agentKey"
        class="cc-next__to"
        dense
        outlined
        emit-value
        map-options
        options-dense
        :label="t('cc.bridge.next.to')"
        :options="agentOptions"
        :disable="busy"
      >
        <template #option="{ itemProps, opt }">
          <q-item v-bind="itemProps">
            <q-item-section>
              <q-item-label>{{ opt.label }}</q-item-label>
              <q-item-label caption>{{ opt.caption }}</q-item-label>
            </q-item-section>
          </q-item>
        </template>
      </q-select>
      <q-input
        ref="promptEl"
        v-model="prompt"
        class="cc-next__prompt"
        dense
        outlined
        autogrow
        type="textarea"
        :placeholder="t('cc.bridge.next.placeholder')"
        :disable="busy"
        @keydown.ctrl.enter.prevent="send"
        @keydown.meta.enter.prevent="send"
      />
      <q-btn
        unelevated
        no-caps
        color="primary"
        class="cc-next__send"
        :label="t('cc.bridge.next.send')"
        :loading="busy"
        :disable="!canSend"
        @click="send"
      />
    </div>
    <details v-if="checkpoints.length" class="cc-next__cps">
      <summary>
        {{ t('cc.bridge.next.checkpoints', { n: checkpoints.length }) }}
        <AppHintTip :text="t('cc.bridge.next.checkpointsHint')" />
      </summary>
      <ol>
        <li v-for="cp in checkpoints" :key="cp.ref" :class="{ 'cc-next__cp--on': redoFrom?.ref === cp.ref }">
          <span class="cc-next__seq">#{{ cp.seq }}</span>
          <span class="cc-next__kind">{{ kindLabel(cp.kind) }}</span>
          <span class="cc-next__lbl" :title="cp.label">{{ firstLine(cp.label) }}</span>
          <span v-if="cp.kind === 'run_end' && cp.filesChanged" class="cc-next__diff">
            {{ t('cc.bridge.next.diff', { files: cp.filesChanged, ins: cp.insertions ?? 0, del: cp.deletions ?? 0 }) }}
          </span>
          <time class="cc-next__time" :datetime="cp.createdAt">{{ timeOf(cp.createdAt) }}</time>
          <button type="button" class="cc-next__link" :disabled="busy" @click="startRedo(cp)">
            {{ t('cc.bridge.next.redo') }}
          </button>
        </li>
      </ol>
    </details>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Notify, type QInput } from 'quasar';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import {
  continueCodingTask,
  listDispatchTargets,
  listTaskCheckpoints,
  type CodingCheckpoint,
  type DispatchTarget,
} from '../../coding/api';
import { parseKratosApiError } from '../../../utils/kratosError';
import { randomUUID } from '../../../utils/uuid';
import { targetCaption } from '../dispatchTargets';

const props = defineProps<{ taskId: string; agentKey: string }>();
const emit = defineEmits<{ continued: [taskId: string] }>();
const { t } = useI18n();

const targets = ref<DispatchTarget[]>([]);
const checkpoints = ref<CodingCheckpoint[]>([]);
const agentKey = ref(props.agentKey);
const prompt = ref('');
const busy = ref(false);
const redoFrom = ref<CodingCheckpoint | null>(null);
const promptEl = ref<QInput | null>(null);
// 同一次提交重试用同一个请求号（不重复派）；内容一改就换新的
let requestId = randomUUID();
watch([agentKey, prompt, redoFrom], () => {
  requestId = randomUUID();
});

const agentOptions = computed(() =>
  targets.value
    .filter((a) => a.enabled || a.agentKey === props.agentKey)
    .map((a) => ({
      value: a.agentKey ?? '',
      label:
        a.agentKey === props.agentKey
          ? t('cc.bridge.next.same', { name: a.displayName || a.agentKey })
          : a.displayName || a.agentKey || '',
      caption: targetCaption(a, t),
    })),
);
const canSend = computed(
  () => !busy.value && Boolean(agentKey.value) && (prompt.value.trim() !== '' || redoFrom.value),
);

const firstLine = (s?: string) => (s ?? '').split('\n').find((l) => l.trim()) ?? '';
const kindLabel = (kind?: string) => {
  const key = `cc.bridge.next.kind.${kind ?? ''}`;
  const label = t(key);
  return label === key ? (kind ?? '') : label;
};
const timeOf = (iso?: string) => {
  const d = iso ? new Date(iso) : null;
  return d && !Number.isNaN(d.getTime()) ? d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '';
};

async function load() {
  const [list, cps] = await Promise.allSettled([listDispatchTargets(), listTaskCheckpoints(props.taskId)]);
  if (list.status === 'fulfilled') targets.value = list.value.agents ?? [];
  if (cps.status === 'fulfilled') checkpoints.value = cps.value;
}
onMounted(() => void load());
watch(
  () => props.taskId,
  () => {
    agentKey.value = props.agentKey;
    prompt.value = '';
    redoFrom.value = null;
    void load();
  },
);

async function startRedo(cp: CodingCheckpoint) {
  redoFrom.value = cp;
  if (cp.kind === 'run_start' && !prompt.value.trim()) prompt.value = cp.label ?? '';
  await nextTick();
  promptEl.value?.focus();
}
function cancelRedo() {
  redoFrom.value = null;
}

async function send() {
  if (!canSend.value) return;
  busy.value = true;
  try {
    const res = await continueCodingTask({
      id: props.taskId,
      prompt: prompt.value.trim(),
      agentKey: agentKey.value,
      checkpoint: redoFrom.value?.ref,
      requestId,
    });
    const who = targets.value.find((a) => a.agentKey === agentKey.value)?.displayName || agentKey.value;
    Notify.create({ type: 'positive', message: t('cc.bridge.next.sent', { who }) });
    prompt.value = '';
    redoFrom.value = null;
    if (res.task?.id) emit('continued', res.task.id);
  } catch (err) {
    Notify.create({ type: 'negative', message: t('cc.bridge.next.failed', { msg: parseKratosApiError(err).message }) });
  } finally {
    busy.value = false;
  }
}
</script>
