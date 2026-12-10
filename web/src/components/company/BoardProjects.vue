<template>
  <q-dialog v-model="open" :aria-labelledby="headingId" @hide="emit('close')">
    <q-card class="kb-risk-dialog kb-project-dialog kb-glass">
      <header class="kb-overview__head">
        <h2 :id="headingId"><q-icon name="view_timeline" size="20px" />{{ t('company.overview.projects') }}</h2>
        <q-btn
          flat
          round
          dense
          icon="open_in_new"
          :to="{ name: 'projects' }"
          :aria-label="t('company.overview.openProjects')"
        >
          <q-tooltip>{{ t('company.overview.openProjects') }}</q-tooltip>
        </q-btn>
        <q-btn v-close-popup flat round dense icon="close" :aria-label="t('company.close')" />
      </header>
      <div class="kb-overview__filters">
        <AppSelect v-model="company" :options="companyOptions" :aria-label="t('company.overview.projectCompany')" />
        <AppSelect v-model="stage" :options="stageOptions" :aria-label="t('company.overview.projectStage')" />
        <AppSelect v-model="health" :options="healthOptions" :aria-label="t('company.command.health')" />
      </div>
      <q-toggle v-if="stage === 'completed'" v-model="monthOnly" :label="t('company.command.projectMonth')" />
      <p v-if="projectStatus === 'loading'" class="kb-overview__state" role="status">
        {{ t('company.overview.reading') }}
      </p>
      <p v-if="projectStatus === 'error'" class="kb-overview__state kb-overview__state--error" role="alert">
        {{ t(projects ? 'company.overview.previousProjects' : 'company.overview.projectUnavailable') }}
      </p>
      <template v-if="projects">
        <p v-if="!filtered.length" class="kb-overview__state" role="status">{{ t('company.overview.noProjects') }}</p>
        <ul v-else class="kb-overview__list" :aria-label="t('company.overview.projects')">
          <li v-for="project in filtered" :key="project.id">
            <router-link class="kb-overview__project" :to="{ name: 'projects', query: { project: project.id } }">
              <span class="kb-overview__project-main">
                <strong :title="project.name">{{ project.name }}</strong>
                <small>
                  {{ project.company_name || t('company.overview.unassignedCompany') }} ·
                  {{ t(`projects.stage.${project.stage}`) }}
                  <span
                    v-if="project.overdue_days > 0 || project.effective_health !== 'on_track'"
                    :class="`kb-overview__${project.effective_health}`"
                  >
                    ·
                    {{
                      project.overdue_days > 0
                        ? t('company.command.overdueDays', { n: project.overdue_days })
                        : t(`projects.health.${project.effective_health}`)
                    }}
                  </span>
                  <span
                    v-else-if="typeof project.deviation_pct === 'number' && project.deviation_pct <= -15"
                    class="kb-overview__at_risk kb-mono"
                  >
                    · {{ t('company.command.deviationLag', { n: Math.abs(project.deviation_pct) }) }}
                  </span>
                </small>
              </span>
              <span class="kb-overview__progress">
                <span class="kb-mono">{{ project.effective_progress_pct }}%</span>
                <progress
                  :value="project.effective_progress_pct"
                  max="100"
                  :aria-label="t('projects.table.progress')"
                />
              </span>
            </router-link>
          </li>
        </ul>
        <p class="kb-overview__state kb-mono" aria-live="polite">
          {{
            t(
              projects.length >= BOARD_PROJECT_LIMIT
                ? 'company.overview.projectCapped'
                : 'company.overview.projectMatches',
              {
                shown: filtered.length,
                n: filtered.length,
                limit: BOARD_PROJECT_LIMIT,
              },
            )
          }}
        </p>
      </template>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppSelect from '../common/AppSelect.vue';
import type { ProjectVarianceRow } from '../../features/company/commandFacts';
import { BOARD_PROJECT_LIMIT, type TreeStatus } from '../../features/company/useCompanyTree';
import type { OfficeProjectHealth, OfficeProjectStage } from '../../features/office/types';
import { PROJECT_STAGES } from '../../features/projects/model';
import type { CompanyNode } from '../../features/company/tree';

const UNASSIGNED_KEY = '__unassigned__';

const props = defineProps<{
  companies: readonly CompanyNode[];
  projects?: readonly ProjectVarianceRow[];
  projectStatus: TreeStatus;
  initialStage: OfficeProjectStage | '';
  initialCompany?: string;
  initialHealth?: OfficeProjectHealth | '';
  month: Date;
}>();
const open = defineModel<boolean>({ required: true });
const emit = defineEmits<{ close: [] }>();
const { t } = useI18n();
const headingId = useId();
const company = ref('');
const stage = ref('');
const health = ref('');
const monthOnly = ref(false);

const healthOptions = computed(() => [
  { label: t('company.command.allHealth'), value: '' },
  ...(['on_track', 'at_risk', 'delayed'] as const).map((key) => ({ label: t(`projects.health.${key}`), value: key })),
]);
const companyOptions = computed(() => [
  { label: t('company.overview.allCompanies'), value: '' },
  ...props.companies.map((item) => ({ label: item.name, value: item.id })),
  { label: t('company.overview.unassignedCompany'), value: UNASSIGNED_KEY },
]);
const stageOptions = computed(() => [
  { label: t('company.overview.allStages'), value: '' },
  ...PROJECT_STAGES.map((value) => ({ label: t(`projects.stage.${value}`), value })),
]);

watch(companyOptions, (options) => {
  if (!options.some((option) => option.value === company.value)) company.value = '';
});

const filtered = computed(() =>
  (props.projects ?? []).filter((row) => {
    const matchCompany =
      !company.value || (company.value === UNASSIGNED_KEY ? !row.company_id : row.company_id === company.value);
    return (
      matchCompany &&
      (!stage.value || row.stage === stage.value) &&
      (!health.value || row.effective_health === health.value) &&
      (stage.value !== 'completed' || !monthOnly.value || completedThisMonth(row))
    );
  }),
);

watch(open, (visible) => {
  if (!visible) return;
  company.value = props.initialCompany ?? '';
  health.value = props.initialHealth ?? '';
  stage.value = props.initialStage;
  monthOnly.value = props.initialStage === 'completed';
});

function completedThisMonth(project: ProjectVarianceRow) {
  const completed = new Date(project.completed_at);
  return completed.getFullYear() === props.month.getFullYear() && completed.getMonth() === props.month.getMonth();
}
</script>
