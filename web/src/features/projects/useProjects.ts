import { computed, ref } from 'vue';
import { fetchOrgGraph } from '../ceoboard/company';
import { listCodingProjects, type CodingProject } from '../coding/api';
import type { CompanyNode } from '../company/tree';
import {
  addOfficeProjectMilestone,
  createOfficeProject,
  deleteOfficeProject,
  deleteOfficeProjectMilestone,
  getOfficeProject,
  listOfficeProjects,
  listOfficeTasks,
  setOfficeProjectStage,
  updateOfficeProject,
  updateOfficeProjectMilestone,
  type CreateOfficeProjectInput,
  type UpdateOfficeProjectPatch,
} from '../office/api';
import type {
  OfficeProjectHealth,
  OfficeProjectMilestoneRow,
  OfficeProjectRow,
  OfficeProjectStage,
  OfficeTaskRow,
} from '../office/types';
import type { BlockStatus } from '../today/useTodaySide';
import { evaluateProjectView, summarizeProjects } from './model';

export type ProjectOwnerOption = {
  key: string;
  kind: 'me' | 'agent';
  id: string;
  name: string;
  companyId?: string;
  roleHint?: string;
};

export function useProjects(nowGetter?: () => Date) {
  const rawProjects = ref<OfficeProjectRow[]>([]);
  const companies = ref<CompanyNode[]>([]);
  const codingDirs = ref<CodingProject[]>([]);
  const status = ref<BlockStatus>('loading');
  const errorMessage = ref('');
  const busyIds = ref<Set<string>>(new Set());

  const projects = computed<OfficeProjectRow[]>(() => {
    const now = nowGetter ? nowGetter() : new Date();
    return rawProjects.value.map((p) => evaluateProjectView(p, now));
  });

  const summary = computed(() => summarizeProjects(projects.value));

  const delayedOrRiskProjects = computed(() =>
    projects.value.filter(
      (p) => p.stage !== 'completed' && (p.effective_health === 'delayed' || p.effective_health === 'at_risk'),
    ),
  );

  const ownerOptions = computed<ProjectOwnerOption[]>(() => {
    const opts: ProjectOwnerOption[] = [];
    for (const comp of companies.value) {
      if (comp.ceo?.id) {
        opts.push({
          key: `agent:${comp.ceo.id}`,
          kind: 'agent',
          id: comp.ceo.id,
          name: comp.ceo.name,
          companyId: comp.id,
          roleHint: comp.name,
        });
      }
      for (const dept of comp.depts ?? []) {
        if (dept.lead?.id && !opts.some((o) => o.id === dept.lead!.id)) {
          opts.push({
            key: `agent:${dept.lead.id}`,
            kind: 'agent',
            id: dept.lead.id,
            name: dept.lead.name,
            companyId: comp.id,
            roleHint: `${comp.name} · ${dept.name}`,
          });
        }
      }
    }
    return opts;
  });

  function markBusy(id: string, on: boolean) {
    const next = new Set(busyIds.value);
    if (on) next.add(id);
    else next.delete(id);
    busyIds.value = next;
  }

  function replaceProjectInList(updated: OfficeProjectRow) {
    const idx = rawProjects.value.findIndex((p) => p.id === updated.id);
    if (idx >= 0) {
      const copy = [...rawProjects.value];
      copy[idx] = updated;
      rawProjects.value = copy;
    } else {
      rawProjects.value = [updated, ...rawProjects.value];
    }
  }

  async function loadCatalogs() {
    const [orgRes, dirRes] = await Promise.allSettled([fetchOrgGraph(), listCodingProjects()]);
    if (orgRes.status === 'fulfilled') companies.value = orgRes.value.companies ?? [];
    if (dirRes.status === 'fulfilled') codingDirs.value = dirRes.value ?? [];
  }

  async function load() {
    if (rawProjects.value.length === 0) status.value = 'loading';
    errorMessage.value = '';
    try {
      const [list] = await Promise.all([listOfficeProjects({ limit: 200 }), loadCatalogs()]);
      rawProjects.value = list;
      status.value = 'ok';
    } catch (err) {
      status.value = 'error';
      errorMessage.value = err instanceof Error ? err.message : 'error';
    }
  }

  async function reloadOne(id: string): Promise<OfficeProjectRow> {
    const fresh = await getOfficeProject(id);
    replaceProjectInList(fresh);
    return fresh;
  }

  async function create(input: CreateOfficeProjectInput): Promise<OfficeProjectRow> {
    const created = await createOfficeProject(input);
    await load();
    return created;
  }

  async function update(id: string, patch: UpdateOfficeProjectPatch): Promise<OfficeProjectRow> {
    markBusy(id, true);
    try {
      const updated = await updateOfficeProject(id, patch);
      replaceProjectInList(updated);
      return updated;
    } finally {
      markBusy(id, false);
    }
  }

  async function setStage(
    id: string,
    input: {
      stage?: OfficeProjectStage | '';
      health?: OfficeProjectHealth;
      risk_note?: string;
      target_date?: string;
    },
  ): Promise<OfficeProjectRow> {
    markBusy(id, true);
    try {
      const updated = await setOfficeProjectStage(id, input);
      replaceProjectInList(updated);
      return updated;
    } finally {
      markBusy(id, false);
    }
  }

  async function remove(id: string): Promise<void> {
    markBusy(id, true);
    try {
      await deleteOfficeProject(id);
      rawProjects.value = rawProjects.value.filter((p) => p.id !== id);
    } finally {
      markBusy(id, false);
    }
  }

  async function addMilestone(projectId: string, title: string, targetDate = ''): Promise<OfficeProjectRow> {
    await addOfficeProjectMilestone(projectId, title, targetDate);
    return reloadOne(projectId);
  }

  async function toggleMilestone(
    projectId: string,
    milestone: OfficeProjectMilestoneRow,
    done: boolean,
  ): Promise<OfficeProjectRow> {
    await updateOfficeProjectMilestone(milestone.id, { done });
    return reloadOne(projectId);
  }

  async function removeMilestone(projectId: string, milestoneId: string): Promise<OfficeProjectRow> {
    await deleteOfficeProjectMilestone(milestoneId);
    return reloadOne(projectId);
  }

  async function fetchLinkedTasks(projectId: string): Promise<OfficeTaskRow[]> {
    const [activeRes, doneRes] = await Promise.allSettled([
      listOfficeTasks('active', 100, '', projectId),
      listOfficeTasks('done', 50, '', projectId),
    ]);
    const active = activeRes.status === 'fulfilled' ? activeRes.value : [];
    const done = doneRes.status === 'fulfilled' ? doneRes.value : [];
    const seen = new Set<string>();
    const out: OfficeTaskRow[] = [];
    for (const tk of [...active, ...done]) {
      if (!seen.has(tk.id)) {
        seen.add(tk.id);
        out.push(tk);
      }
    }
    return out;
  }

  return {
    projects,
    companies,
    codingDirs,
    ownerOptions,
    summary,
    delayedOrRiskProjects,
    status,
    errorMessage,
    busyIds,
    load,
    loadCatalogs,
    reloadOne,
    create,
    update,
    setStage,
    remove,
    addMilestone,
    toggleMilestone,
    removeMilestone,
    fetchLinkedTasks,
  };
}
