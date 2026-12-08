<template>
  <section v-if="task.sessionResumeAvailable && !resumed" class="registry-inspector-section">
    <h3>{{ $t('codingWorkflow.resume.heading') }}</h3>
    <p class="registry-inspector-description">{{ $t('codingWorkflow.resume.hint') }}</p>
    <q-form class="registry-inspector-stack" :aria-busy="busy" @submit.prevent="submit">
      <q-input
        v-model="continuation" outlined type="textarea"
        :label="$t('codingWorkflow.resume.continuation')"
        :disable="busy" :maxlength="3000"
      />
      <p v-if="error" role="alert" class="text-negative">{{ error }}</p>
      <q-btn
        type="submit" color="primary" unelevated no-caps
        :label="$t('codingWorkflow.resume.submit')"
        :disable="!continuation.trim()" :loading="busy"
      />
    </q-form>
  </section>
  <p v-else-if="resumed" class="registry-inspector-description" role="status">{{ $t('codingWorkflow.resume.accepted') }}</p>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { parseKratosApiError } from '../../utils/kratosError';
import { resumeCodingSession, type CodingTask } from './api';

const props = defineProps<{ task: CodingTask }>();
const emit = defineEmits<{ resumed: [task: CodingTask] }>();
const continuation = ref('');
const busy = ref(false);
const resumed = ref(false);
const error = ref('');

async function submit() {
  if (!props.task.id || !continuation.value.trim() || busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    const current = await resumeCodingSession(props.task.id, continuation.value.trim());
    resumed.value = true;
    emit('resumed', current);
  } catch (cause) {
    error.value = parseKratosApiError(cause).message;
  } finally {
    busy.value = false;
  }
}
</script>
