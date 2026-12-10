// 「交给谁」的记忆与发送：每段对话记住选过的对象；交给编码工具直接派单（带在哪做 / 权限 / 模型），
// 交给同事作为这段对话的下一步；成功后清空输入框并通知会话中心刷新。
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick, ref } from 'vue';
import { loadTarget, saveTarget, toolTargetOf, SPIRIT_TARGET } from '../composerTarget';
import { CC_REFRESH_EVENT, useComposerDispatch } from '../composables/useComposerDispatch';
import type { ChatAttachment } from '../../../components/chat/types';

const dispatchCodingTask = vi.fn();
const dispatchTask = vi.fn();
const listArtifacts = vi.fn();
const notify = vi.fn();
vi.mock('../../coding/api', () => ({
  dispatchCodingTask: (...a: unknown[]) => dispatchCodingTask(...a),
  listDispatchTargets: vi.fn(),
}));
vi.mock('../../conversations/useTaskDispatch', () => ({ dispatchTask: (...a: unknown[]) => dispatchTask(...a) }));
vi.mock('../../artifact/api', () => ({ listArtifacts: (...a: unknown[]) => listArtifacts(...a) }));
vi.mock('quasar', () => ({ Notify: { create: (o: unknown) => notify(o) } }));

const t = (k: string, n?: Record<string, unknown>) => (n ? `${k}:${JSON.stringify(n)}` : k);

beforeEach(() => {
  localStorage.clear();
  for (const f of [dispatchCodingTask, dispatchTask, listArtifacts, notify]) f.mockReset();
});

describe('composer target memory', () => {
  it('remembers per conversation and falls back to the spirit', () => {
    const codex = toolTargetOf(
      {
        agentKey: 'codex',
        displayName: 'Codex',
        permissionMode: 'full',
        permissionModes: ['manual', 'full'],
        model: 'gpt-6-luna',
        effort: '',
        presetId: 'codex',
      } as never,
      [{ name: 'aranea-agents' }, { name: 'HotCraftFlow' }] as never,
    );
    expect(codex).toMatchObject({ project: 'aranea-agents', permission: 'full', model: 'gpt-6-luna' });
    saveTarget('s1', codex);
    expect(loadTarget('s1')).toEqual(codex);
    expect(loadTarget('s2')).toEqual(SPIRIT_TARGET);
    expect(loadTarget(undefined)).toEqual(SPIRIT_TARGET);
    // 上次用的项目会成为下次的默认
    expect(
      toolTargetOf(
        { agentKey: 'cc', permissionModes: ['manual'] } as never,
        [{ name: 'HotCraftFlow' }, { name: 'aranea-agents' }] as never,
      ).project,
    ).toBe('aranea-agents');
    saveTarget('s1', SPIRIT_TARGET);
    expect(localStorage.getItem('aranea.composer.to.s1')).toBeNull();
    localStorage.setItem('aranea.composer.to.s3', '{bad');
    expect(loadTarget('s3')).toEqual(SPIRIT_TARGET);
  });
});

function setup(sessionId = 's1', attachments: ChatAttachment[] = []) {
  const sid = ref<string | undefined>(sessionId);
  const inputText = ref('把登录页改成两栏');
  const atts = ref<ChatAttachment[]>(attachments);
  const d = useComposerDispatch({
    sessionId: sid,
    inputText,
    attachments: atts,
    removeAttachment: (id) => (atts.value = atts.value.filter((a) => a.id !== id)),
    spiritId: () => 'spirit-1',
    t,
  });
  return { d, sid, inputText, atts };
}

describe('useComposerDispatch', () => {
  it('dispatches to a coding tool under this conversation with the chosen settings', async () => {
    const { d, inputText, atts } = setup('s1', [{ id: 'f1', name: 'spec.md', progress: 1 }]);
    listArtifacts.mockResolvedValue({ items: [{ id: 'f1', name: 'spec.md', storage_uri: 'E:\\data\\spec.md' }] });
    dispatchCodingTask.mockResolvedValue({ task: { id: 'task-1', status: 'running' } });
    const refreshed = vi.fn();
    window.addEventListener(CC_REFRESH_EVENT, refreshed);
    d.setTarget({
      kind: 'tool',
      agentKey: 'codex',
      name: 'Codex',
      presetId: 'codex',
      project: 'aranea-agents',
      workspaceMode: 'project_dir',
      permission: 'full',
      permissionModes: ['manual', 'full'],
      model: 'gpt-6-luna',
      effort: 'medium',
    });
    await d.dispatch();
    expect(dispatchCodingTask).toHaveBeenCalledTimes(1);
    const req = dispatchCodingTask.mock.calls[0]![0];
    expect(req).toMatchObject({
      sessionId: 's1',
      agentKey: 'codex',
      projectQuery: 'aranea-agents',
      origin: 'composer',
      workspaceMode: 'project_dir',
      permission: 'full',
      model: 'gpt-6-luna',
      effort: 'medium',
    });
    expect(req.prompt).toContain('把登录页改成两栏');
    expect(req.prompt).toContain('E:\\data\\spec.md');
    expect(inputText.value).toBe('');
    expect(atts.value).toHaveLength(0);
    expect(refreshed).toHaveBeenCalledTimes(1);
    window.removeEventListener(CC_REFRESH_EVENT, refreshed);
    // 这段对话记住了 Codex
    expect(localStorage.getItem('aranea.composer.to.s1')).toContain('codex');
  });

  it('keeps the text when the dispatch fails, and refuses attachments without a local path', async () => {
    const { d, inputText } = setup('s1', [{ id: 'f1', name: 'a.png', progress: 1 }]);
    d.setTarget({
      kind: 'tool',
      agentKey: 'codex',
      name: 'Codex',
      presetId: '',
      project: 'p',
      workspaceMode: '',
      permission: '',
      permissionModes: [],
      model: '',
      effort: '',
    });
    listArtifacts.mockResolvedValue({ items: [{ id: 'f1', name: 'a.png', storage_uri: 's3://bucket/a.png' }] });
    await d.dispatch();
    expect(dispatchCodingTask).not.toHaveBeenCalled();
    expect(inputText.value).toBe('把登录页改成两栏');
    listArtifacts.mockResolvedValue({ items: [] });
    dispatchCodingTask.mockRejectedValue(new Error('boom'));
    await d.dispatch();
    expect(inputText.value).toBe('把登录页改成两栏');
    expect(notify).toHaveBeenLastCalledWith(expect.objectContaining({ type: 'negative' }));
  });

  it('hands off to a colleague as the next step of this conversation', async () => {
    const { d, inputText } = setup('s9');
    dispatchTask.mockResolvedValue({ ok: true, anchorId: 's9', sessionId: 'n1', registered: true });
    d.setTarget({ kind: 'agent', id: 'a1', key: 'fe', name: '前端工程师' });
    await d.dispatch();
    expect(dispatchTask).toHaveBeenCalledWith(
      expect.objectContaining({
        mode: 'handoff',
        anchorId: 's9',
        target: { kind: 'agent', id: 'a1', key: 'fe', name: '前端工程师' },
        body: '把登录页改成两栏',
      }),
    );
    expect(inputText.value).toBe('');
  });

  it('dispatches to a deterministic Flow workflow and notifies navigation callback', async () => {
    const onDispatched = vi.fn();
    const sid = ref<string | undefined>(undefined);
    const inputText = ref('按顺序流水线生成季度经营分析报告');
    const atts = ref<ChatAttachment[]>([]);
    const d = useComposerDispatch({
      sessionId: sid,
      inputText,
      attachments: atts,
      removeAttachment: () => undefined,
      spiritId: () => 'spirit-1',
      onDispatched,
      t,
    });
    dispatchTask.mockResolvedValue({ ok: true, anchorId: 'anchor-flow-9', sessionId: '', registered: true });
    d.setTarget({
      kind: 'flow',
      graphId: 'pipeline',
      name: '顺序流水线',
      inputKeys: ['user_input', 'input'],
      requiredFields: [],
      state: {},
    });
    await d.dispatch();
    expect(dispatchTask).toHaveBeenCalledWith(
      expect.objectContaining({
        mode: 'new',
        target: {
          kind: 'flow',
          graphId: 'pipeline',
          name: '顺序流水线',
          inputKeys: ['user_input', 'input'],
          state: {},
        },
      }),
    );
    expect(onDispatched).toHaveBeenCalledWith({ anchorId: 'anchor-flow-9', sessionId: 'anchor-flow-9' });
    expect(inputText.value).toBe('');
  });

  it('switching conversations loads that conversation’s choice', async () => {
    saveTarget('s2', { kind: 'team', id: 't1', key: '', name: '评审团队' });
    const { d, sid } = setup('s1');
    expect(d.target.value.kind).toBe('spirit');
    sid.value = 's2';
    await nextTick();
    expect(d.target.value).toMatchObject({ kind: 'team', id: 't1' });
  });
});
