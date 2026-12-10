<template>
  <q-dialog v-model="open" aria-labelledby="kb-risk-heading" @hide="onHide">
    <q-card class="kb-risk-dialog kb-board-glass">
      <header class="kb-overview__head">
        <h2 id="kb-risk-heading"><q-icon name="warning_amber" size="20px" />{{ t('company.overview.risks') }}</h2>
        <q-btn v-close-popup flat round dense icon="close" :aria-label="t('company.close')" />
      </header>
      <div class="kb-risk-dialog__body">
        <button v-if="stuck" type="button" class="kb-risk-dialog__item" @click="showQueue">
          <q-icon name="report_problem" size="20px" class="kb-overview__delayed" />
          <span>{{ t('company.overview.stuckTasks', { n: stuck }) }}</span>
          <q-icon name="chevron_right" size="20px" />
        </button>
        <p v-if="queuePartial || stuck === undefined" class="kb-overview__state" role="status">
          {{ t('company.overview.taskRiskUnavailable') }}
        </p>

        <section aria-labelledby="kb-risk-projects">
          <h3 id="kb-risk-projects">{{ t('company.overview.projects') }}</h3>
          <p v-if="projectStatus !== 'ok'" class="kb-overview__state" role="status">
            {{ t(projectStatus === 'loading' ? 'company.overview.reading' : 'company.overview.projectUnavailable') }}
          </p>
          <p v-else-if="!projects.length" class="kb-overview__state">{{ t('company.overview.noProjectRisks') }}</p>
          <router-link
            v-for="project in projects"
            :key="project.id"
            class="kb-risk-dialog__item"
            :to="{ name: 'projects', query: { project: project.id } }"
            @click="open = false"
          >
            <q-icon name="flag" size="20px" :class="`kb-overview__${project.effective_health}`" />
            <span>{{ project.name }}</span>
            <span :class="`kb-overview__${project.effective_health}`">{{
              t(`projects.health.${project.effective_health}`)
            }}</span>
          </router-link>
        </section>

        <section aria-labelledby="kb-risk-signals">
          <h3 id="kb-risk-signals">{{ t('company.overview.business') }}</h3>
          <p v-if="businessStatus !== 'ok'" class="kb-overview__state" role="status">
            {{ t(businessStatus === 'loading' ? 'company.overview.reading' : 'company.overview.businessUnavailable') }}
          </p>
          <p v-else-if="!signals.length" class="kb-overview__state">{{ t('company.overview.noBusinessRisks') }}</p>
          <component
            :is="isBoardFollowup(signal) ? 'button' : signal.drill?.path ? 'router-link' : 'div'"
            v-for="signal in signals"
            :key="signal.id"
            class="kb-risk-dialog__item"
            :to="normalizeBoardSignalPath(signal.drill?.path)"
            @click="openSignal(signal)"
          >
            <q-icon
              name="warning_amber"
              size="20px"
              :class="signal.level === 'red' ? 'kb-overview__delayed' : 'kb-overview__at_risk'"
            />
            <span>{{ signalText(signal) }}</span>
            <q-icon v-if="signal.drill?.path || isBoardFollowup(signal)" name="chevron_right" size="20px" />
          </component>
        </section>
      </div>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { isBoardFollowup } from '../../features/company/commandFacts';
import { useI18n } from 'vue-i18n';
import type { OpsAnomaly } from '../../features/ceoboard/types';
import { normalizeBoardSignalPath } from '../../features/company/tree';
import type { TreeStatus } from '../../features/company/useCompanyTree';
import type { OfficeProjectRow } from '../../features/office/types';

defineProps<{
  stuck?: number;
  queuePartial: boolean;
  projects: readonly OfficeProjectRow[];
  projectStatus: TreeStatus;
  signals: readonly OpsAnomaly[];
  businessStatus: TreeStatus;
}>();
const open = defineModel<boolean>({ required: true });
const emit = defineEmits<{ close: []; queue: []; signal: [value: OpsAnomaly] }>();
const { t, te } = useI18n();
let openQueueOnHide = false;

function signalText(signal: OpsAnomaly) {
  const key = `ceoboard.ops.anomalies.${signal.code}`;
  return te(key) ? t(key, signal.params ?? {}) : signal.text;
}

let chosen: OpsAnomaly | undefined;
function openSignal(value: OpsAnomaly) {
  if (isBoardFollowup(value)) chosen = value;
  if (chosen || value.drill?.path) open.value = false;
}
function showQueue() {
  openQueueOnHide = true;
  open.value = false;
}

function onHide() {
  if (chosen) {
    const value = chosen;
    chosen = undefined;
    emit('signal', value);
    return;
  }
  if (openQueueOnHide) {
    openQueueOnHide = false;
    emit('queue');
  } else {
    emit('close');
  }
}
</script>
