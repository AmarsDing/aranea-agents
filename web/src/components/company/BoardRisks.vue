<template>
  <q-dialog v-model="open" aria-labelledby="kb-risk-heading" @hide="onHide">
    <q-card class="kb-risk-dialog kb-glass">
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
            <span class="kb-mono" :class="`kb-overview__${project.effective_health}`">{{
              project.overdue_days > 0
                ? t('company.command.overdueDays', { n: project.overdue_days })
                : t(`projects.health.${project.effective_health}`)
            }}</span>
          </router-link>
        </section>

        <section aria-labelledby="kb-risk-signals">
          <h3 id="kb-risk-signals">{{ t('company.overview.operationalSignals') }}</h3>
          <p v-if="!nonProjectSignals.length" class="kb-overview__state">{{ t('company.overview.noBusinessRisks') }}</p>
          <component
            :is="signal.to ? 'router-link' : 'button'"
            v-for="signal in nonProjectSignals"
            :key="signal.id"
            :type="signal.to ? undefined : 'button'"
            class="kb-risk-dialog__item"
            :to="signal.to"
            @click="onSignalClick(signal)"
          >
            <q-icon
              name="warning_amber"
              size="20px"
              :class="signal.level === 'red' ? 'kb-overview__delayed' : 'kb-overview__at_risk'"
            />
            <span>{{ signal.title }}</span>
            <q-icon v-if="signal.to || signal.nodeSelector" name="chevron_right" size="20px" />
          </component>
        </section>
      </div>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { CommandSignal, ProjectVarianceRow } from '../../features/company/commandFacts';
import type { TreeStatus } from '../../features/company/useCompanyTree';

const props = defineProps<{
  stuck?: number;
  queuePartial: boolean;
  projects: readonly ProjectVarianceRow[];
  projectStatus: TreeStatus;
  signals: readonly CommandSignal[];
}>();
const open = defineModel<boolean>({ required: true });
const emit = defineEmits<{ close: []; queue: []; selectNode: [selector: string] }>();
const { t } = useI18n();

const nonProjectSignals = computed(() => props.signals.filter((s) => s.kind !== 'project'));

let openQueueOnHide = false;
let pendingSelector = '';

function onSignalClick(signal: CommandSignal) {
  if (signal.nodeSelector) {
    pendingSelector = signal.nodeSelector;
    open.value = false;
  } else if (signal.to) {
    open.value = false;
  }
}

function showQueue() {
  openQueueOnHide = true;
  open.value = false;
}

function onHide() {
  if (pendingSelector) {
    const sel = pendingSelector;
    pendingSelector = '';
    emit('selectNode', sel);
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
