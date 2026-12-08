import { defineComponent } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useOrgChart } from '../useOrgChart';

const mocks = vi.hoisted(() => ({
  notify: vi.fn(),
  push: vi.fn(),
  loadTaxonomyTree: vi.fn(),
  addResource: vi.fn(),
  editResource: vi.fn(),
  removeResource: vi.fn(),
  reorderOrganizationNodes: vi.fn(),
  listAgents: vi.fn(),
  listTeams: vi.fn(),
}));

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: mocks.notify }),
}));
vi.mock('vue-router', () => ({
  useRouter: () => ({ push: mocks.push }),
}));
vi.mock('../../../stores/platform', () => ({
  usePlatformStore: () => ({
    taxonomyTree: [],
    loadTaxonomyTree: mocks.loadTaxonomyTree,
    addResource: mocks.addResource,
    editResource: mocks.editResource,
    removeResource: mocks.removeResource,
    reorderOrganizationNodes: mocks.reorderOrganizationNodes,
  }),
}));
vi.mock('../../agents/api', () => ({
  listAgents: mocks.listAgents,
}));
vi.mock('../../teams/api', () => ({
  listTeams: mocks.listTeams,
}));

const testI18n = createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false });

function mountOrgChart() {
  let state!: ReturnType<typeof useOrgChart>;
  const Host = defineComponent({
    setup() {
      state = useOrgChart();
      return () => null;
    },
  });
  const wrapper = mount(Host, {
    global: {
      plugins: [testI18n],
    },
  });
  return { wrapper, state };
}

describe('useOrgChart submitSoloWizard', () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.clearAllMocks();
    mocks.loadTaxonomyTree.mockResolvedValue(undefined);
    mocks.listAgents.mockResolvedValue([]);
    mocks.listTeams.mockResolvedValue([]);
  });

  it('prevents concurrent re-entry when submitSoloWizard is invoked twice rapidly', async () => {
    let resolveCompany!: (val: { id: string }) => void;
    let seq = 0;
    mocks.addResource.mockImplementation((_res: string, payload: { level: string }) => {
      if (payload.level === 'company') {
        return new Promise<{ id: string }>((resolve) => {
          resolveCompany = resolve;
        });
      }
      seq += 1;
      return Promise.resolve({ id: `node-${seq}` });
    });

    const { wrapper, state } = mountOrgChart();
    await flushPromises();

    state.openSoloWizard();
    state.wizardForm.companyName = 'My Solo Studio';

    const first = state.submitSoloWizard();
    const second = state.submitSoloWizard();
    resolveCompany({ id: 'co-1' });
    await Promise.all([first, second]);

    const companyCalls = mocks.addResource.mock.calls.filter((call) => call[1]?.level === 'company');
    expect(companyCalls).toHaveLength(1);
    expect(state.soloWizardOpen.value).toBe(false);
    wrapper.unmount();
  });

  it('reloads, selects created company, closes wizard and warns when a later department/position fails', async () => {
    let callCount = 0;
    mocks.addResource.mockImplementation((_res: string, payload: { level: string }) => {
      callCount += 1;
      if (payload.level === 'company') return Promise.resolve({ id: 'co-partial' });
      if (callCount === 2) return Promise.resolve({ id: 'dept-1' });
      return Promise.reject(new Error('position write timeout'));
    });

    const { wrapper, state } = mountOrgChart();
    await flushPromises();
    mocks.loadTaxonomyTree.mockClear();

    state.openSoloWizard();
    state.wizardForm.companyName = 'Partial Studio';
    await state.submitSoloWizard();

    expect(mocks.loadTaxonomyTree).toHaveBeenCalledTimes(1);
    expect(state.soloWizardOpen.value).toBe(false);
    expect(mocks.notify).toHaveBeenCalledWith(
      expect.objectContaining({
        type: 'warning',
        message: expect.stringContaining('domains.orgSolo.partialCreatedToast'),
      }),
    );
    wrapper.unmount();
  });
});
