import { beforeEach, describe, expect, it, vi } from 'vitest';

// 对话页检查报告 C6：交接给同事的资料由服务端复制到新会话，不再下载再上传。
const m = vi.hoisted(() => ({
  copyArtifact: vi.fn(),
  uploadArtifact: vi.fn(),
  createSession: vi.fn(),
  sendMessage: vi.fn(),
  createOfficeTask: vi.fn(),
  addOfficeTaskExecution: vi.fn(),
}));
vi.mock('../../artifact/api', () => ({ copyArtifact: m.copyArtifact, uploadArtifact: m.uploadArtifact }));
vi.mock('../../chat/api', () => ({ sendMessage: m.sendMessage }));
vi.mock('../../session/api', () => ({
  createSession: m.createSession,
  deleteSession: vi.fn(),
  patchSessionMetadata: vi.fn(),
}));
vi.mock('../../office/api', () => ({
  createOfficeTask: m.createOfficeTask,
  addOfficeTaskExecution: m.addOfficeTaskExecution,
}));
vi.mock('../../coding/api', () => ({ dispatchCodingTask: vi.fn() }));
vi.mock('../../fleet/api', () => ({ createRun: vi.fn(), createTerminal: vi.fn() }));
vi.mock('../../graph/api', () => ({ executeGraph: vi.fn() }));

import { dispatchTask } from '../useTaskDispatch';
import type { ArtifactMeta } from '../../artifact/types';

const meta = (id: string, sessionId: string) => ({ id, session_id: sessionId, name: `${id}.txt` }) as ArtifactMeta;

describe('dispatchTask 交接资料', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    m.createSession.mockResolvedValue({ id: 'sess-new' });
    m.sendMessage.mockResolvedValue({ status: 'accepted' });
    m.copyArtifact.mockImplementation(async (id: string, sid: string) => meta(`${id}-copy`, sid));
  });

  it('来自其他会话的资料用服务端复制，本会话的不复制', async () => {
    const res = await dispatchTask({
      mode: 'handoff',
      title: '任务',
      body: '',
      target: { kind: 'agent', id: 'ag-1', key: 'writer', name: '写手' },
      materials: [{ meta: meta('bag-file', 'sess-bag') }, { meta: meta('own-file', 'sess-new') }],
      deliver: ['doc'],
      buildHand: () => '交接单',
      spiritId: 'spirit',
      recordTitle: '资料袋',
      anchorId: 'sess-bag',
    });
    expect(res.ok).toBe(true);
    expect(m.copyArtifact).toHaveBeenCalledTimes(1);
    expect(m.copyArtifact).toHaveBeenCalledWith('bag-file', 'sess-new');
    expect(m.uploadArtifact).not.toHaveBeenCalled();
    const sent = m.sendMessage.mock.calls[0]?.[0];
    expect(sent.options.attachments).toEqual([{ id: 'bag-file-copy' }, { id: 'own-file' }]);
  });
});
