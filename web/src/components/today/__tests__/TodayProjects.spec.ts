import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import TodayProjects from '../TodayProjects.vue';
import type { OfficeProjectRow } from '../../../features/office/types';
import { uiProjectsZh } from '../../../i18n/locales/ui-projects';
import zh from '../../../i18n/locales/zh-CN';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  missingWarn: false,
  fallbackWarn: false,
  messages: {
    'zh-CN': {
      ...zh,
      projects: uiProjectsZh,
    },
  },
});

function sampleProj(overrides: Partial<OfficeProjectRow>): OfficeProjectRow {
  return {
    id: 'prj_1',
    code: 'CCGS-M2',
    name: '大荒志核心战斗原型 M2',
    category: 'product_rd',
    stage: 'active',
    health: 'on_track',
    effective_health: 'on_track',
    overdue_days: 0,
    priority: 'urgent',
    goal: '',
    risk_note: '',
    company_id: '',
    company_name: '游戏开发公司',
    owner_kind: 'me',
    owner_id: '',
    owner_name: '我',
    coding_project_name: '',
    repo_path: '',
    progress_pct: 40,
    effective_progress_pct: 40,
    start_date: '',
    target_date: '',
    completed_at: '',
    task_total: 4,
    task_done: 2,
    task_doing: 1,
    milestone_total: 3,
    milestone_done: 1,
    milestones: [],
    created_at: '',
    updated_at: '',
    ...overrides,
  };
}

describe('TodayProjects 面板（五阶段 + 三态健康度双维度）', () => {
  it('展示立项项目阶段与逾期天数，支持按「进行中 / 已延期 / 规划验收」切换筛选', async () => {
    const projects: OfficeProjectRow[] = [
      sampleProj({
        id: 'p_delayed',
        name: '大荒志核心战斗原型 M2',
        stage: 'active',
        effective_health: 'delayed',
        overdue_days: 4,
        effective_progress_pct: 35,
      }),
      sampleProj({
        id: 'p_active',
        code: 'MEDIA-Q4',
        name: '短视频冬季增长战役',
        stage: 'active',
        effective_health: 'on_track',
        overdue_days: 0,
        effective_progress_pct: 65,
      }),
      sampleProj({
        id: 'p_plan',
        code: 'MED-KB1',
        name: '专科患者随访知识库一期',
        stage: 'planning',
        effective_health: 'at_risk',
        overdue_days: 0,
        effective_progress_pct: 15,
      }),
    ];

    const wrapper = mount(TodayProjects, {
      props: { projects, status: 'ok' },
      global: {
        plugins: [i18n],
        stubs: {
          'router-link': { template: '<a><slot /></a>' },
          'q-btn': { template: '<button @click="$emit(\'click\')"><slot /></button>' },
          'q-tooltip': true,
        },
      },
    });

    expect(wrapper.findAll('.today-proj')).toHaveLength(3);
    expect(wrapper.text()).toContain('已延期 · 逾期 4 天');
    expect(wrapper.text()).toContain('进行中');
    expect(wrapper.text()).toContain('规划中');

    // 点击「延期」筛选只剩 1 项
    const tabs = wrapper.findAll('.today-projects__tab');
    const delayedTab = tabs.find((b) => b.text().includes('延期'));
    expect(delayedTab).toBeTruthy();
    await delayedTab!.trigger('click');
    expect(wrapper.findAll('.today-proj')).toHaveLength(1);
    expect(wrapper.text()).toContain('大荒志核心战斗原型 M2');

    // 点击「规划」只剩规划项
    const planTab = tabs.find((b) => b.text().includes('规划'));
    await planTab!.trigger('click');
    expect(wrapper.findAll('.today-proj')).toHaveLength(1);
    expect(wrapper.text()).toContain('专科患者随访知识库一期');

    // 点击卡片触发 open 事件
    await wrapper.find('.today-proj').trigger('click');
    expect(wrapper.emitted('open')?.[0]?.[0]).toMatchObject({ id: 'p_plan' });
  });
});
