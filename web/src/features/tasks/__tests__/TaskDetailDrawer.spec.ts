import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import zh from '../../../i18n/locales/zh-CN';
import type { OfficeTaskRow } from '../../office/types';
import type { DelegatedRow } from '../../today/logic';
import TaskDetailDrawer from '../components/TaskDetailDrawer.vue';

const officeApi = vi.hoisted(() => ({
  assignOfficeTask: vi.fn(),
  deleteOfficeTask: vi.fn(),
  deleteTaskFile: vi.fn(),
  downloadTaskFile: vi.fn(),
  fetchTaskFile: vi.fn(),
  listTaskEvents: vi.fn(async () => []),
  listTaskFiles: vi.fn(async () => []),
  scheduleTask: vi.fn(),
  setOfficeTaskStatus: vi.fn(),
  TASK_FILE_MAX_BYTES: 50 * 1024 * 1024,
  TASK_FILES_MAX: 20,
  updateOfficeTask: vi.fn(),
  uploadTaskFile: vi.fn(),
}));

const dispatchMocks = vi.hoisted(() => ({
  dispatch: vi.fn(),
  sendFollowUp: vi.fn(),
  sendFiles: vi.fn(),
  ensureRecipients: vi.fn(async () => undefined),
}));

vi.mock('../../office/api', () => officeApi);
vi.mock('../useTaskDispatch', () => ({ useTaskDispatch: () => dispatchMocks }));
vi.mock('../../chat/api', () => ({
  retrySession: vi.fn(),
  stopGeneration: vi.fn(),
}));
vi.mock('../../../composables/useAppConfirm', () => ({
  confirm: vi.fn(async () => true),
}));

const makeTask = (extra: Partial<OfficeTaskRow> = {}): OfficeTaskRow => ({
  id: 't-1',
  title: '整理季度复盘',
  body: '',
  source: 'manual',
  source_ref: '',
  status: 'doing',
  assignee_kind: '',
  assignee_id: '',
  assignee_name: '',
  session_id: '',
  due_at: '',
  file_count: 0,
  created_at: '2026-12-06T08:00:00Z',
  updated_at: '2026-12-06T08:56:00Z',
  ...extra,
});

const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zh } });

const mountDrawer = async (task: OfficeTaskRow, run: DelegatedRow | null = null) => {
  const wrapper = mount(TaskDetailDrawer, {
    props: {
      open: true,
      task,
      run,
      now: new Date('2026-12-06T09:00:00Z'),
    },
    global: {
      plugins: [i18n],
      directives: { 'close-popup': {} },
      stubs: {
        AppDialog: {
          props: {
            title: String,
            subtitle: String,
            modelValue: Boolean,
            icon: String,
            inlineSubtitle: Boolean,
          },
          template:
            '<div class="app-dialog-stub" :data-subtitle="subtitle" :data-icon="icon" :data-inline-subtitle="String(inlineSubtitle)"><slot /><div class="actions"><slot name="actions" /></div></div>',
        },
        TaskRecipientMenu: true,
        'q-icon': { props: ['name'], template: '<i class="q-icon-stub" :data-icon="name" />' },
        'q-btn': {
          props: {
            label: String,
            color: String,
            unelevated: Boolean,
            outline: Boolean,
            flat: Boolean,
            icon: String,
            disable: Boolean,
            loading: Boolean,
          },
          emits: ['click'],
          template:
            '<button type="button" class="q-btn-stub" :data-color="color" :data-unelevated="String(unelevated)" :disabled="disable" @click="$emit(\'click\')">{{ label }}<slot /></button>',
        },
        'q-input': {
          props: ['modelValue', 'placeholder', 'label'],
          emits: ['update:modelValue', 'blur'],
          template:
            '<textarea class="q-input-stub" :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" @blur="$emit(\'blur\')" />',
        },
        'q-menu': { template: '<div class="q-menu-stub"><slot /></div>' },
        'q-list': { template: '<div><slot /></div>' },
        'q-item': { template: '<div><slot /></div>' },
        'q-item-section': { template: '<div><slot /></div>' },
        'router-link': { props: ['to'], template: '<a class="router-link-stub"><slot /></a>' },
      },
    },
  });
  await flushPromises();
  return wrapper;
};

describe('TaskDetailDrawer（第三版蓝图排版与业务交互）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    officeApi.listTaskFiles.mockResolvedValue([]);
    officeApi.listTaskEvents.mockResolvedValue([]);
  });

  it('个人进行中任务：展示 2×2 属性网格、3 步进度轨、以「完成」为主按钮，并默认折叠委派附言', async () => {
    const wrapper = await mountDrawer(makeTask({ status: 'doing' }));

    const facts = wrapper.findAll('.tk-facts__cell');
    expect(facts).toHaveLength(4);
    expect(wrapper.find('.tk-facts').text()).toContain('由我负责');
    expect(wrapper.find('#tk-detail-due').exists()).toBe(true);

    const steps = wrapper.findAll('.tk-steps__item');
    expect(steps).toHaveLength(3);
    expect(steps.map((s) => s.get('.tk-steps__label').text())).toEqual(['待办', '进行中', '已完成']);
    expect(steps[0]!.classes()).toContain('tk-steps__item--done');
    expect(steps[1]!.classes()).toContain('tk-steps__item--on');

    expect(wrapper.find('.tk-exec__title').text()).toContain('当前由你推进');
    const primaryBtn = wrapper.find('.tk-exec__acts .q-btn-stub[data-unelevated="true"]');
    expect(primaryBtn.text()).toContain('完成');

    // 委派附言默认收起，点击后展开
    expect(wrapper.find('.tk-exec__note-panel').exists()).toBe(false);
    await wrapper.get('.tk-exec__note-toggle').trigger('click');
    expect(wrapper.find('.tk-exec__note-panel').exists()).toBe(true);

    // 顶部待办图标与「下达任务 月日 时分」同行、第二行「任务：」前缀、底部倒数第二行行动卡 + 最底行阶段进度轨
    const dialogStub = wrapper.get('.app-dialog-stub');
    expect(dialogStub.attributes('data-icon')).toBe('pending_actions');
    expect(dialogStub.attributes('data-inline-subtitle')).toBe('true');
    expect(dialogStub.attributes('data-subtitle')).toMatch(/^下达任务 \d{2}月\d{2}日 \d{2}:\d{2}$/);
    expect(wrapper.get('.tk-detail__title-prefix').text()).toBe('任务：');
    const detailHtml = wrapper.get('.tk-detail').html();
    const schedIdx = detailHtml.indexOf('日程安排');
    const execIdx = detailHtml.indexOf('tk-exec__title');
    const stepsIdx = detailHtml.indexOf('tk-steps--bottom');
    expect(execIdx).toBeGreaterThan(schedIdx);
    expect(stepsIdx).toBeGreaterThan(execIdx);
  });

  it('AI 待验收任务：展示 4 步进度轨、当前步骤播报与退回修改表单', async () => {
    const aiTask = makeTask({
      status: 'doing',
      assignee_kind: 'agent',
      assignee_id: 'writer',
      assignee_name: '文案助手',
      session_id: 'sess-1',
    });
    const run: DelegatedRow = {
      id: 'sess-1',
      title: '整理季度复盘',
      agentKey: '文案助手',
      state: 'review',
      at: '2026-12-06T08:58:00Z',
      to: '/chat?session=sess-1',
      officeTaskId: 't-1',
      detail: '已生成复盘初稿并附上关键指标摘要',
    };
    const wrapper = await mountDrawer(aiTask, run);

    const steps = wrapper.findAll('.tk-steps__item');
    expect(steps).toHaveLength(4);
    expect(steps[2]!.classes()).toContain('tk-steps__item--on');
    expect(wrapper.find('.tk-exec__title').text()).toContain('成果待验收');
    expect(wrapper.find('.tk-exec__step').text()).toContain('已生成复盘初稿并附上关键指标摘要');
    expect(wrapper.find('label[for="tk-detail-follow"]').text()).toBe('填写退回修改意见');
  });

  it('排入日程表单：展开后显示带可见标签的开始/结束时间字段', async () => {
    const wrapper = await mountDrawer(makeTask());
    const schedBtn = wrapper.findAll('.q-btn-stub').find((b) => b.text().includes('排入日程'))!;
    await schedBtn.trigger('click');
    expect(wrapper.find('label[for="tk-sched-start"]').text()).toBe('开始时间');
    expect(wrapper.find('label[for="tk-sched-end"]').text()).toBe('结束时间');
  });
});
