<template>
  <q-dialog v-model="open" aria-labelledby="kb-action-title" :persistent="saving" @hide="emit('close')">
    <q-card class="kb-risk-dialog kb-board-glass kb-risk-action">
      <header class="kb-overview__head">
        <h2 id="kb-action-title"><q-icon name="warning_amber" size="20px" />{{ t('company.command.followRisk') }}</h2>
        <q-btn v-close-popup flat round dense icon="close" :disable="saving" :aria-label="t('company.close')" />
      </header>
      <p class="kb-risk-action__summary">{{ message }}</p>
      <div class="kb-risk-action__records" v-if="signal.records?.length">
        <strong>{{ t('company.command.riskRecords') }}</strong>
        <ul>
          <li v-for="record in signal.records" :key="record.id">
            <span>{{ record.title || record.id }}</span>
            <small
              >{{
                te('company.command.recordState.' + record.status)
                  ? t('company.command.recordState.' + record.status)
                  : record.status
              }}
              · {{ formatDate(record.updated_at) }}</small
            >
          </li>
        </ul>
      </div>
      <form v-if="!saved" @submit.prevent="submit" class="kb-risk-action__form">
        <q-input
          outlined
          dense
          v-model="title"
          :label="t('company.command.followTitle')"
          maxlength="180"
          :disable="saving"
        />
        <q-input
          outlined
          dense
          type="textarea"
          rows="2"
          v-model="note"
          :label="t('company.command.followNote')"
          :disable="saving"
        />
        <p v-if="error" role="alert">{{ error }}</p>
        <footer>
          <q-btn v-close-popup flat no-caps :label="t('company.close')" :disable="saving" />
          <q-btn
            data-test="risk-create-task"
            type="submit"
            unelevated
            color="primary"
            icon="add_task"
            :label="t('company.command.createFollowup')"
            :disable="!title.trim()"
            :loading="saving"
          />
        </footer>
      </form>
      <p v-else role="status">{{ t('company.command.followSaved') }} · {{ saved }}</p>
    </q-card>
  </q-dialog>
</template>
<script setup lang="ts">
import { ref, computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { OpsAnomaly } from '../../features/ceoboard/types';
import { createOfficeTask } from '../../features/office/api';
import { parseKratosApiError } from '../../utils/kratosError';

const props = defineProps<{ signal: OpsAnomaly }>();
const emit = defineEmits<{ close: [] }>();
const { t, te, locale } = useI18n();
const open = ref(true),
  saving = ref(false),
  saved = ref(''),
  error = ref('');
const message = computed(() =>
  te('ceoboard.ops.anomalies.' + props.signal.code)
    ? t('ceoboard.ops.anomalies.' + props.signal.code, props.signal.params ?? {})
    : props.signal.text,
);
const title = ref(t('company.command.followTitlePrefix') + message.value),
  note = ref('');
function formatDate(value: string) {
  const date = new Date(value);
  return Number.isFinite(+date)
    ? new Intl.DateTimeFormat(locale.value, {
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
      }).format(date)
    : '—';
}
async function submit() {
  if (saving.value || saved.value || !title.value.trim()) return;
  saving.value = true;
  error.value = '';
  try {
    const evidence = (props.signal.records ?? []).map((r) =>
      [r.id, r.title, r.status, r.updated_at].filter(Boolean).join(' · '),
    );
    const task = await createOfficeTask(
      title.value.trim(),
      [message.value, props.signal.id, ...evidence, note.value.trim()].filter(Boolean).join('\n'),
    );
    saved.value = task.title || title.value.trim();
  } catch (e) {
    error.value = parseKratosApiError(e).message || t('company.command.followFailed');
  } finally {
    saving.value = false;
  }
}
</script>
