import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { usePlatformStore } from '../../stores/platform';
import { confirm } from '../../composables/useAppConfirm';
import { isForbiddenApiError, parseKratosApiError } from '../../utils/kratosError';
import { listAgents } from '../agents/api';
import type { Agent } from '../agents/types';
import { SPIRIT_AGENT_KEY } from '../spirit/types';
import { listTeams } from '../teams/api';
import type { Team } from '../teams/types';
import type { PlatformResourceInput } from '../platform/types';
import {
  buildTaxonomyKey,
  nextTaxonomySortOrder,
  parseIsSystem,
  type TaxonomyLevel,
} from '../platform/taxonomyTreeUtils';
import { TEAM_AGENT_LIST_LIMIT } from '../constants/queryLimits';
import type { TreeRailCompany } from '../../components/organization/treeRail';
import {
  agentsByNode,
  blockingTeams,
  companiesOf,
  companyCounts,
  companyLeadOf,
  companyMatchCount,
  deleteImpact,
  deptCounts,
  deptLeadOf,
  deptMatchCount,
  departmentsOf,
  findNode,
  isOfficeDept,
  moveSibling,
  positionMatches,
  positionsOf,
  teamsByDepartment,
  type OrgNode,
} from './orgChart';

const RESOURCE = 'organization' as const;
const SELECTION_KEY = 'aranea:org-chart:selection:v1';

type Selection = { company: string; dept: string };

function readSelection(): Selection {
  try {
    const raw = JSON.parse(localStorage.getItem(SELECTION_KEY) || '{}') as Partial<Selection>;
    return { company: String(raw.company ?? ''), dept: String(raw.dept ?? '') };
  } catch {
    return { company: '', dept: '' };
  }
}

function writeSelection(sel: Selection) {
  try {
    localStorage.setItem(SELECTION_KEY, JSON.stringify(sel));
  } catch {
    /* 选择记忆只是便利，存不了就算了 */
  }
}

/** 检视面板：看一个节点 / 编辑它 / 在某个父节点下新建。 */
export type OrgInspector =
  | { mode: 'closed' }
  | { mode: 'view'; nodeId: string }
  | { mode: 'edit'; nodeId: string }
  | { mode: 'create'; level: TaxonomyLevel; parentId: string };

export type OrgNodeForm = { name: string; description: string; enabled: boolean; leadAgentId: string };

export type SoloPresetKey = 'fullstack' | 'aiProduct';

export type SoloPresetDeptSpec = {
  name: string;
  description: string;
  positions: Array<{ name: string; description: string }>;
};

export type SoloPresetSpec = {
  key: SoloPresetKey;
  title: string;
  badge: string;
  defaultCompanyName: string;
  companyDescription: string;
  departments: SoloPresetDeptSpec[];
};

export function mergeCompanyLeadMetadata(rawMetadataJson: string | undefined, leadAgentId: string): string {
  let meta: Record<string, unknown> = {};
  try {
    const parsed: unknown = JSON.parse(rawMetadataJson || '{}');
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      meta = { ...(parsed as Record<string, unknown>) };
    }
  } catch {
    meta = {};
  }
  const trimmed = leadAgentId.trim();
  if (trimmed) {
    meta.company_lead_agent_id = trimmed;
  } else {
    delete meta.company_lead_agent_id;
  }
  return JSON.stringify(meta);
}

export function buildSoloCompanyPresets(t: (key: string) => string): SoloPresetSpec[] {
  return [
    {
      key: 'fullstack',
      title: t('domains.orgSolo.presets.fullstack.title'),
      badge: t('domains.orgSolo.presets.fullstack.badge'),
      defaultCompanyName: t('domains.orgSolo.presets.fullstack.defaultCompanyName'),
      companyDescription: t('domains.orgSolo.presets.fullstack.companyDesc'),
      departments: [
        {
          name: t('domains.orgSolo.presets.fullstack.deptProduct'),
          description: t('domains.orgSolo.presets.fullstack.deptProductDesc'),
          positions: [
            {
              name: t('domains.orgSolo.presets.fullstack.posProductPlanner'),
              description: t('domains.orgSolo.presets.fullstack.posProductPlannerDesc'),
            },
            {
              name: t('domains.orgSolo.presets.fullstack.posSystemArchitect'),
              description: t('domains.orgSolo.presets.fullstack.posSystemArchitectDesc'),
            },
          ],
        },
        {
          name: t('domains.orgSolo.presets.fullstack.deptEngineering'),
          description: t('domains.orgSolo.presets.fullstack.deptEngineeringDesc'),
          positions: [
            {
              name: t('domains.orgSolo.presets.fullstack.posBackend'),
              description: t('domains.orgSolo.presets.fullstack.posBackendDesc'),
            },
            {
              name: t('domains.orgSolo.presets.fullstack.posFrontend'),
              description: t('domains.orgSolo.presets.fullstack.posFrontendDesc'),
            },
            {
              name: t('domains.orgSolo.presets.fullstack.posQa'),
              description: t('domains.orgSolo.presets.fullstack.posQaDesc'),
            },
          ],
        },
        {
          name: t('domains.orgSolo.presets.fullstack.deptGrowth'),
          description: t('domains.orgSolo.presets.fullstack.deptGrowthDesc'),
          positions: [
            {
              name: t('domains.orgSolo.presets.fullstack.posTechContent'),
              description: t('domains.orgSolo.presets.fullstack.posTechContentDesc'),
            },
            {
              name: t('domains.orgSolo.presets.fullstack.posUserSupport'),
              description: t('domains.orgSolo.presets.fullstack.posUserSupportDesc'),
            },
          ],
        },
      ],
    },
    {
      key: 'aiProduct',
      title: t('domains.orgSolo.presets.aiProduct.title'),
      badge: t('domains.orgSolo.presets.aiProduct.badge'),
      defaultCompanyName: t('domains.orgSolo.presets.aiProduct.defaultCompanyName'),
      companyDescription: t('domains.orgSolo.presets.aiProduct.companyDesc'),
      departments: [
        {
          name: t('domains.orgSolo.presets.aiProduct.deptAiCore'),
          description: t('domains.orgSolo.presets.aiProduct.deptAiCoreDesc'),
          positions: [
            {
              name: t('domains.orgSolo.presets.aiProduct.posPromptArch'),
              description: t('domains.orgSolo.presets.aiProduct.posPromptArchDesc'),
            },
            {
              name: t('domains.orgSolo.presets.aiProduct.posEvalTuning'),
              description: t('domains.orgSolo.presets.aiProduct.posEvalTuningDesc'),
            },
          ],
        },
        {
          name: t('domains.orgSolo.presets.aiProduct.deptAppEng'),
          description: t('domains.orgSolo.presets.aiProduct.deptAppEngDesc'),
          positions: [
            {
              name: t('domains.orgSolo.presets.aiProduct.posFullstack'),
              description: t('domains.orgSolo.presets.aiProduct.posFullstackDesc'),
            },
            {
              name: t('domains.orgSolo.presets.aiProduct.posProductUx'),
              description: t('domains.orgSolo.presets.aiProduct.posProductUxDesc'),
            },
            {
              name: t('domains.orgSolo.presets.aiProduct.posQaAuto'),
              description: t('domains.orgSolo.presets.aiProduct.posQaAutoDesc'),
            },
          ],
        },
        {
          name: t('domains.orgSolo.presets.aiProduct.deptBizGrowth'),
          description: t('domains.orgSolo.presets.aiProduct.deptBizGrowthDesc'),
          positions: [
            {
              name: t('domains.orgSolo.presets.aiProduct.posGrowthMarketing'),
              description: t('domains.orgSolo.presets.aiProduct.posGrowthMarketingDesc'),
            },
            {
              name: t('domains.orgSolo.presets.aiProduct.posCustomerSuccess'),
              description: t('domains.orgSolo.presets.aiProduct.posCustomerSuccessDesc'),
            },
          ],
        },
      ],
    },
  ];
}

/**
 * 组织架构页：公司页签 → 部门栏 → 部门详情（主管、岗位与坐岗 Agent、所属团队）→ 右侧检视面板。
 * 数据：组织树走 platform store（Team 页也读同一棵树），Agent 与团队各读一次列表。
 */
export function useOrgChart() {
  const $q = useQuasar();
  const { t } = useI18n();
  const router = useRouter();
  const platformStore = usePlatformStore();

  const loading = ref(false);
  const loadError = ref('');
  const forbidden = ref(false);
  const saving = ref(false);
  const agents = ref<Agent[]>([]);
  const teams = ref<Team[]>([]);
  /** Agent / 团队读不到时只少了挂岗与团队信息，组织树照常可用。 */
  const sideError = ref('');
  const keyword = ref('');
  const selection = reactive<Selection>(readSelection());
  const inspector = ref<OrgInspector>({ mode: 'closed' });
  const form = reactive<OrgNodeForm>({ name: '', description: '', enabled: true, leadAgentId: '' });
  const soloWizardOpen = ref(false);
  const wizardSaving = ref(false);
  const wizardForm = reactive<{ preset: SoloPresetKey; companyName: string; leadAgentId: string }>({
    preset: 'fullstack',
    companyName: '',
    leadAgentId: '',
  });
  const soloPresets = computed(() => buildSoloCompanyPresets(t));

  const tree = computed(() => platformStore.taxonomyTree);
  const q = computed(() => keyword.value.trim().toLowerCase());
  const byNode = computed(() => agentsByNode(agents.value));
  const byDept = computed(() => teamsByDepartment(teams.value, agents.value, tree.value));

  const companies = computed(() =>
    companiesOf(tree.value).map((node) => ({
      node,
      counts: companyCounts(node, byNode.value, byDept.value),
      matches: q.value ? companyMatchCount(node, q.value, byNode.value) : null,
    })),
  );
  const company = computed<OrgNode | null>(
    () => companies.value.find((c) => c.node.id === selection.company)?.node ?? companies.value[0]?.node ?? null,
  );
  const companyLead = computed(() => (company.value ? companyLeadOf(company.value, agents.value) : null));
  const companyStats = computed(() => companies.value.find((c) => c.node.id === company.value?.id)?.counts ?? null);

  const departments = computed(() =>
    departmentsOf(company.value)
      .map((node) => ({
        node,
        office: isOfficeDept(node, company.value),
        counts: deptCounts(node, byNode.value, byDept.value),
        matches: q.value ? deptMatchCount(node, q.value, byNode.value) : null,
      }))
      .filter((d) => d.matches === null || d.matches > 0),
  );
  // 没选部门 = 公司概览（部门卡片）；选中的部门被搜索滤掉时也回到概览
  const dept = computed<OrgNode | null>(
    () => departments.value.find((d) => d.node.id === selection.dept)?.node ?? null,
  );
  /** 关键数点出来的筛选：空缺 / 已停用（概览里筛部门，部门里筛岗位） */
  const statFilter = ref<'' | 'vacant' | 'off'>('');
  const overviewDepts = computed(() =>
    departments.value.filter(
      (d) => !statFilter.value || (statFilter.value === 'vacant' ? d.counts.vacant > 0 : !d.node.enabled),
    ),
  );

  // 编制树：所有公司 → 部门，数字是岗位数（搜索时是命中数），空缺挂琥珀标签
  const railCompanies = computed<TreeRailCompany[]>(() =>
    companies.value.map(({ node, counts, matches }) => ({
      id: node.id,
      name: node.name,
      enabled: node.enabled,
      count: matches ?? counts.positions,
      departments: departmentsOf(node)
        .map((d) => ({
          d,
          c: deptCounts(d, byNode.value, byDept.value),
          m: q.value ? deptMatchCount(d, q.value, byNode.value) : null,
        }))
        .filter(({ m }) => m === null || m > 0)
        .map(({ d, c, m }) => ({
          id: d.id,
          name: d.name,
          enabled: d.enabled,
          count: m ?? c.positions,
          icon: isOfficeDept(d, node) ? 'shield' : undefined,
          tag: c.vacant ? t('orgChart.vacantShort', { n: c.vacant }) : undefined,
          tagTitle: c.vacant ? t('orgChart.vacantCount', { n: c.vacant }) : undefined,
        })),
    })),
  );
  const selectedKey = computed(() => dept.value?.id ?? company.value?.id ?? '');
  const deptIsOffice = computed(() => (dept.value ? isOfficeDept(dept.value, company.value) : false));
  const deptLead = computed(() => (dept.value ? deptLeadOf(dept.value, agents.value, byNode.value) : null));
  const deptTeams = computed(() => (dept.value ? (byDept.value.get(dept.value.id) ?? []) : []));
  const positions = computed(() => {
    const all = positionsOf(dept.value);
    const deptHit = q.value && dept.value && dept.value.name.toLowerCase().includes(q.value);
    return all
      .filter((p) => deptHit || positionMatches(p, q.value, byNode.value))
      .map((node) => ({ node, agents: byNode.value.get(node.id) ?? [] }))
      .filter(
        ({ node, agents: seated }) =>
          !statFilter.value || (statFilter.value === 'vacant' ? !seated.length : !node.enabled),
      );
  });
  const positionTotal = computed(() => positionsOf(dept.value).length);

  // 选中项落到实际存在的节点上并记住（换公司时部门跟着回到该公司的第一个）。
  watch([company, dept], ([c, d]) => {
    const next = { company: c?.id ?? '', dept: d?.id ?? '' };
    if (next.company !== selection.company || next.dept !== selection.dept) Object.assign(selection, next);
    writeSelection(next);
  });

  const inspected = computed<OrgNode | null>(() => {
    const ins = inspector.value;
    return ins.mode === 'view' || ins.mode === 'edit' ? findNode(tree.value, ins.nodeId) : null;
  });
  const inspectedAgents = computed(() => (inspected.value ? (byNode.value.get(inspected.value.id) ?? []) : []));
  const inspectedLevel = computed<TaxonomyLevel>(() => {
    const ins = inspector.value;
    if (ins.mode === 'create') return ins.level;
    return (inspected.value?.level as TaxonomyLevel) || 'position';
  });
  const inspectorParent = computed<OrgNode | null>(() => {
    const ins = inspector.value;
    if (ins.mode === 'create') return ins.parentId ? findNode(tree.value, ins.parentId) : null;
    return inspected.value?.parent_id ? findNode(tree.value, inspected.value.parent_id) : null;
  });

  function fail(err: unknown, fallbackKey: string) {
    const message = parseKratosApiError(err).message || t(fallbackKey);
    $q.notify({ type: 'negative', message });
  }

  async function load(opts?: { silent?: boolean }) {
    if (!opts?.silent) loading.value = true;
    loadError.value = '';
    forbidden.value = false;
    sideError.value = '';
    const side = Promise.allSettled([listAgents({ limit: TEAM_AGENT_LIST_LIMIT }), listTeams()]);
    try {
      await platformStore.loadTaxonomyTree(RESOURCE);
    } catch (err) {
      forbidden.value = isForbiddenApiError(err);
      loadError.value = parseKratosApiError(err).message || t('orgChart.loadFailed');
    }
    const [agentRes, teamRes] = await side;
    if (agentRes.status === 'fulfilled') agents.value = agentRes.value;
    if (teamRes.status === 'fulfilled') teams.value = teamRes.value;
    if (agentRes.status === 'rejected' || teamRes.status === 'rejected') sideError.value = t('orgChart.sidePartial');
    if (!opts?.silent) loading.value = false;
  }

  onMounted(() => void load());

  function selectCompany(id: string) {
    selection.company = id;
    selection.dept = '';
    statFilter.value = '';
    if (inspector.value.mode !== 'closed') inspector.value = { mode: 'closed' };
  }

  /** 编制树可以直接点别家公司的部门：公司跟着切过去 */
  function selectDept(id: string) {
    const parent = findNode(tree.value, id)?.parent_id;
    if (parent && parent !== selection.company) selection.company = parent;
    selection.dept = id;
    statFilter.value = '';
  }

  function onRailSelect(key: string) {
    if (companiesOf(tree.value).some((c) => c.id === key)) selectCompany(key);
    else selectDept(key);
  }

  function toggleStatFilter(key: string) {
    statFilter.value = statFilter.value === key ? '' : (key as 'vacant' | 'off');
  }

  function inspect(node: OrgNode) {
    inspector.value = { mode: 'view', nodeId: node.id };
  }

  function openEdit(node: OrgNode) {
    const leadAgentId =
      node.level === 'company'
        ? (companyLeadOf(node, agents.value)?.id ?? '')
        : node.level === 'department'
          ? node.dept_lead_agent_id || ''
          : '';
    Object.assign(form, {
      name: node.name,
      description: node.description || '',
      enabled: node.enabled,
      leadAgentId,
    });
    inspector.value = { mode: 'edit', nodeId: node.id };
  }

  function openCreate(level: TaxonomyLevel, parent: OrgNode | null) {
    const defaultLead =
      level === 'company'
        ? (agents.value.find((a) => a.agent_key === SPIRIT_AGENT_KEY || a.id === SPIRIT_AGENT_KEY)?.id ?? '')
        : '';
    Object.assign(form, { name: '', description: '', enabled: true, leadAgentId: defaultLead });
    inspector.value = { mode: 'create', level, parentId: parent?.id ?? '' };
  }

  function openSoloWizard() {
    const defaultPreset = soloPresets.value[0];
    const spirit = agents.value.find((a) => a.agent_key === SPIRIT_AGENT_KEY || a.id === SPIRIT_AGENT_KEY);
    wizardForm.preset = 'fullstack';
    wizardForm.companyName = defaultPreset?.defaultCompanyName ?? '';
    wizardForm.leadAgentId = spirit?.id ?? '';
    soloWizardOpen.value = true;
  }

  function selectSoloPreset(presetKey: SoloPresetKey) {
    const prev = soloPresets.value.find((p) => p.key === wizardForm.preset);
    const next = soloPresets.value.find((p) => p.key === presetKey);
    wizardForm.preset = presetKey;
    if (next && (!wizardForm.companyName.trim() || wizardForm.companyName.trim() === prev?.defaultCompanyName)) {
      wizardForm.companyName = next.defaultCompanyName;
    }
  }

  async function submitSoloWizard() {
    if (wizardSaving.value) return;
    const companyName = wizardForm.companyName.trim();
    if (!companyName) {
      $q.notify({ type: 'warning', message: t('domains.orgSolo.companyNameRequired') });
      return;
    }
    const spec = soloPresets.value.find((p) => p.key === wizardForm.preset) ?? soloPresets.value[0];
    if (!spec) return;
    wizardSaving.value = true;
    let createdCompanyId = '';
    let createdDepts = 0;
    let totalPositions = 0;
    try {
      const companySiblings = companiesOf(tree.value);
      const createdCompany = await platformStore.addResource(RESOURCE, {
        key: buildTaxonomyKey('company', companyName, ''),
        name: companyName,
        description: spec.companyDescription,
        enabled: true,
        sort_order: nextTaxonomySortOrder(companySiblings),
        parent_id: '',
        level: 'company',
        config_json: '{}',
        metadata_json: mergeCompanyLeadMetadata('{}', wizardForm.leadAgentId),
      });
      createdCompanyId = createdCompany.id;
      for (let dIdx = 0; dIdx < spec.departments.length; dIdx++) {
        const deptSpec = spec.departments[dIdx]!;
        const createdDept = await platformStore.addResource(RESOURCE, {
          key: buildTaxonomyKey('department', deptSpec.name, createdCompany.id),
          name: deptSpec.name,
          description: deptSpec.description,
          enabled: true,
          sort_order: (dIdx + 1) * 10,
          parent_id: createdCompany.id,
          level: 'department',
          config_json: '{}',
          metadata_json: '{}',
        });
        createdDepts += 1;
        for (let pIdx = 0; pIdx < deptSpec.positions.length; pIdx++) {
          const posSpec = deptSpec.positions[pIdx]!;
          await platformStore.addResource(RESOURCE, {
            key: buildTaxonomyKey('position', posSpec.name, createdDept.id),
            name: posSpec.name,
            description: posSpec.description,
            enabled: true,
            sort_order: (pIdx + 1) * 10,
            parent_id: createdDept.id,
            level: 'position',
            config_json: '{}',
            metadata_json: '{}',
          });
          totalPositions += 1;
        }
      }
      await load({ silent: true });
      selectCompany(createdCompany.id);
      soloWizardOpen.value = false;
      $q.notify({
        type: 'positive',
        message: t('domains.orgSolo.createdToast', {
          name: companyName,
          depts: createdDepts,
          positions: totalPositions,
        }),
      });
    } catch (err) {
      if (createdCompanyId) {
        await load({ silent: true });
        selectCompany(createdCompanyId);
        soloWizardOpen.value = false;
        const reason = parseKratosApiError(err).message || t('orgChart.saveFailed');
        $q.notify({
          type: 'warning',
          message: t('domains.orgSolo.partialCreatedToast', {
            name: companyName,
            depts: createdDepts,
            positions: totalPositions,
            reason,
          }),
        });
      } else {
        fail(err, 'orgChart.saveFailed');
      }
    } finally {
      wizardSaving.value = false;
    }
  }

  function closeInspector() {
    inspector.value = { mode: 'closed' };
  }

  async function save() {
    const name = form.name.trim();
    if (!name) {
      $q.notify({ type: 'warning', message: t('orgChart.nameRequired') });
      return;
    }
    const ins = inspector.value;
    saving.value = true;
    try {
      if (ins.mode === 'edit') {
        const targetNode = findNode(tree.value, ins.nodeId);
        const patch: Partial<PlatformResourceInput> = {
          name,
          description: form.description.trim(),
          enabled: form.enabled,
        };
        if (targetNode?.level === 'company') {
          patch.metadata_json = mergeCompanyLeadMetadata(targetNode.metadata_json, form.leadAgentId);
        } else if (targetNode?.level === 'department') {
          patch.dept_lead_agent_id = form.leadAgentId.trim();
        }
        await platformStore.editResource(RESOURCE, ins.nodeId, patch);
        await load({ silent: true });
        inspector.value = { mode: 'view', nodeId: ins.nodeId };
      } else if (ins.mode === 'create') {
        const parent = ins.parentId ? findNode(tree.value, ins.parentId) : null;
        const siblings = parent ? (parent.children ?? []) : companiesOf(tree.value);
        const payload: PlatformResourceInput = {
          key: buildTaxonomyKey(ins.level, name, ins.parentId),
          name,
          description: form.description.trim(),
          enabled: form.enabled,
          sort_order: nextTaxonomySortOrder(siblings),
          parent_id: ins.parentId,
          level: ins.level,
          config_json: '{}',
          metadata_json: ins.level === 'company' ? mergeCompanyLeadMetadata('{}', form.leadAgentId) : '{}',
          ...(ins.level === 'department' ? { dept_lead_agent_id: form.leadAgentId.trim() } : {}),
        };
        const created = await platformStore.addResource(RESOURCE, payload);
        await load({ silent: true });
        if (ins.level === 'company') selectCompany(created.id);
        if (ins.level === 'department') selectDept(created.id);
        inspector.value = { mode: 'view', nodeId: created.id };
      }
      $q.notify({ type: 'positive', message: t('orgChart.saved') });
    } catch (err) {
      fail(err, 'orgChart.saveFailed');
    } finally {
      saving.value = false;
    }
  }

  async function toggleEnabled(node: OrgNode) {
    if (parseIsSystem(node)) {
      $q.notify({ type: 'warning', message: t('organizationPage.systemNodeToggleDisabled') });
      return;
    }
    try {
      await platformStore.editResource(RESOURCE, node.id, { enabled: !node.enabled });
      await load({ silent: true });
      $q.notify({ type: 'positive', message: t(node.enabled ? 'orgChart.disabled' : 'orgChart.enabled') });
    } catch (err) {
      fail(err, 'orgChart.saveFailed');
    }
  }

  /** 部门的同级（不含总经理办公室，它固定在最前）或岗位的同级。 */
  function movableSiblings(node: OrgNode): OrgNode[] {
    const parent = findNode(tree.value, node.parent_id);
    if (node.level === 'position') return positionsOf(parent);
    if (node.level === 'department') return departmentsOf(parent).filter((d) => !isOfficeDept(d, parent));
    return companiesOf(tree.value);
  }

  function canMove(node: OrgNode, delta: -1 | 1) {
    return moveSibling(movableSiblings(node), node.id, delta) !== null;
  }

  async function move(node: OrgNode, delta: -1 | 1) {
    const ids = moveSibling(movableSiblings(node), node.id, delta);
    if (!ids) return;
    try {
      await platformStore.reorderOrganizationNodes(ids);
      await load({ silent: true });
    } catch (err) {
      fail(err, 'orgChart.reorderFailed');
    }
  }

  function deleteMessage(node: OrgNode): string {
    const impact = deleteImpact(node, byNode.value, byDept.value);
    if (node.level === 'position') {
      const seated = (byNode.value.get(node.id) ?? []).map((a) => a.display_name).join('、');
      return seated
        ? t('orgChart.deletePositionSeated', { name: node.name, agents: seated })
        : t('orgChart.deletePositionEmpty', { name: node.name });
    }
    return t(node.level === 'company' ? 'orgChart.deleteCompanyImpact' : 'orgChart.deleteDeptImpact', {
      name: node.name,
      ...impact,
    });
  }

  async function remove(node: OrgNode) {
    if (parseIsSystem(node)) {
      $q.notify({ type: 'warning', message: t('orgChart.systemNodeDelete') });
      return;
    }
    // 后端会拒绝：先说清楚是哪几个团队挡着，不让用户确认完才看到英文报错。
    const blocking = blockingTeams(node, byDept.value);
    if (blocking.length) {
      $q.notify({ type: 'warning', message: t('orgChart.deleteBlocked', { teams: blocking.join('、') }) });
      return;
    }
    const ok = await confirm({
      title: t('orgChart.deleteTitle', { level: t(`orgChart.level.${node.level}`) }),
      message: deleteMessage(node),
      confirmLabel: t('orgChart.delete'),
      cancelLabel: t('orgChart.cancel'),
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await platformStore.removeResource(RESOURCE, node.id);
      if (inspected.value?.id === node.id) closeInspector();
      await load({ silent: true });
      $q.notify({ type: 'positive', message: t('orgChart.deleted', { name: node.name }) });
    } catch (err) {
      fail(err, 'orgChart.deleteFailed');
    }
  }

  function openAgent(agent: Agent) {
    void router.push({ name: 'agent-settings', params: { id: agent.id } });
  }

  function openTeams(node: OrgNode, teamId?: string) {
    void router.push({ name: 'team', query: { department: node.id, ...(teamId ? { team: teamId } : {}) } });
  }

  return {
    loading,
    loadError,
    forbidden,
    sideError,
    saving,
    keyword,
    companies,
    company,
    companyLead,
    companyStats,
    departments,
    dept,
    deptIsOffice,
    deptLead,
    deptTeams,
    positions,
    positionTotal,
    inspector,
    inspected,
    inspectedAgents,
    inspectedLevel,
    inspectorParent,
    form,
    agents,
    byNode,
    byDept,
    load,
    selectCompany,
    selectDept,
    onRailSelect,
    railCompanies,
    selectedKey,
    statFilter,
    toggleStatFilter,
    overviewDepts,
    inspect,
    openEdit,
    openCreate,
    closeInspector,
    save,
    toggleEnabled,
    canMove,
    move,
    remove,
    openAgent,
    openTeams,
    isSystem: parseIsSystem,
    soloWizardOpen,
    wizardSaving,
    wizardForm,
    soloPresets,
    openSoloWizard,
    selectSoloPreset,
    submitSoloWizard,
  };
}
