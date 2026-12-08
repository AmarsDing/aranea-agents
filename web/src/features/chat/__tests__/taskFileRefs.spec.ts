import { describe, expect, it } from 'vitest';
import { recordTaskInputFiles, resolveTaskFiles } from '../taskFileRefs';
import type { Task, Step } from '../v2Types';
import type { Message } from '../../../domain/types';
import type { ArtifactMeta } from '../../artifact/types';

function mkTask(over: Partial<Task>): Task {
  return {
    ID: 'tk-1',
    SessionID: 'sess-1',
    UserMessage: '请分析这份财报并生成总结文档',
    Status: 'completed',
    Seq: 1,
    Version: 1,
    CreatedAt: '2026-12-07T08:00:00Z',
    UpdatedAt: '2026-12-07T08:01:00Z',
    CompletedAt: '2026-12-07T08:01:00Z',
    ...over,
  };
}

function mkArt(over: Partial<ArtifactMeta>): ArtifactMeta {
  return {
    id: 'art-1',
    session_id: 'sess-1',
    name: 'file.pdf',
    mime_type: 'application/pdf',
    size: 1024,
    sha256: '',
    storage_kind: 'local',
    storage_uri: '',
    version: 1,
    created_at: '2026-12-07T08:00:00Z',
    ...over,
  };
}

describe('resolveTaskFiles', () => {
  it('separates user-submitted attachments from AI-produced deliverables across tasks', () => {
    const t1 = mkTask({ ID: 'tk-1', Seq: 1, CreatedAt: '2026-12-07T08:00:00Z' });
    const t2 = mkTask({
      ID: 'tk-2',
      Seq: 2,
      UserMessage: '再导出成 PPT',
      CreatedAt: '2026-12-07T08:05:00Z',
    });

    const messages: Message[] = [
      {
        id: 'm1',
        session_id: 'sess-1',
        role: 'user',
        content_markdown: '请分析这份财报并生成总结文档',
        attachments_count: 1,
        attachments: [{ id: 'art-in-1', name: 'q3-report.pdf', mime_type: 'application/pdf', size: 20480 }],
        created_at: '2026-12-07T08:00:01Z',
      },
      {
        id: 'm2',
        session_id: 'sess-1',
        role: 'user',
        content_markdown: '再导出成 PPT',
        attachments_count: 0,
        created_at: '2026-12-07T08:05:01Z',
      },
    ];

    const artifacts: ArtifactMeta[] = [
      mkArt({ id: 'art-in-1', name: 'q3-report.pdf', size: 20480, created_at: '2026-12-07T07:59:55Z' }),
      mkArt({
        id: 'art-out-1',
        name: 'summary.md',
        mime_type: 'text/markdown',
        size: 4096,
        created_at: '2026-12-07T08:00:45Z',
      }),
      mkArt({
        id: 'art-out-2',
        name: 'deck.pptx',
        mime_type: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
        size: 51200,
        created_at: '2026-12-07T08:05:30Z',
      }),
    ];

    const t1Steps: Step[] = [
      {
        ID: 'st-1',
        TurnID: 'turn-1',
        TaskID: 'tk-1',
        SessionID: 'sess-1',
        SpiritSessionID: 'sess-1',
        Kind: 'action',
        AuthorAgentKey: 'spirit',
        Seq: 1,
        Version: 1,
        Content: '',
        Reasoning: '',
        ToolName: 'write_artifact',
        ToolCallID: 'c1',
        ToolArgs: null,
        ToolResult: { artifact_id: 'art-out-1', name: 'summary.md' },
        ToolDurationMs: 120,
        ToolErrorCode: '',
        Status: 'completed',
        IsFinal: false,
        StartedAt: '2026-12-07T08:00:40Z',
        CompletedAt: '2026-12-07T08:00:45Z',
      },
    ];

    const r1 = resolveTaskFiles(t1, [t1, t2], t1Steps, messages, artifacts);
    expect(r1.inputs.map((f) => f.id)).toEqual(['art-in-1']);
    expect(r1.outputs.map((f) => f.id)).toEqual(['art-out-1']);

    const r2 = resolveTaskFiles(t2, [t1, t2], [], messages, artifacts);
    expect(r2.inputs).toEqual([]);
    expect(r2.outputs.map((f) => f.id)).toEqual(['art-out-2']);
  });

  it('attributes pre-send uploaded images on v2 sessions with empty v1 messages to the follow-up task inputs', () => {
    const t1 = mkTask({
      ID: 'tk-old',
      Seq: 1,
      CreatedAt: '2026-12-07T08:00:00Z',
      CompletedAt: '2026-12-07T08:01:00Z',
    });
    const t2 = mkTask({
      ID: 'tk-img',
      Seq: 2,
      UserMessage: '你帮我看看图片中的内容都什么',
      CreatedAt: '2026-12-07T08:10:00Z',
      CompletedAt: '2026-12-07T08:10:25Z',
    });
    const imgArt = mkArt({
      id: 'art-img-1',
      name: 'image.png',
      mime_type: 'image/png',
      created_at: '2026-12-07T08:09:42Z',
    });

    const r2 = resolveTaskFiles(t2, [t1, t2], [], [], [imgArt]);
    expect(r2.inputs.map((f) => f.id)).toEqual(['art-img-1']);
    expect(r2.outputs).toEqual([]);
  });

  it('shows recorded task input attachments immediately before sessionArtifacts reloads', () => {
    const t = mkTask({ ID: 'tk-recorded', SessionID: 'sess-rec', UserMessage: '看图' });
    recordTaskInputFiles('sess-rec', 'tk-recorded', '看图', [
      { id: 'art-fast', name: 'snap.png', mime_type: 'image/png', previewUrl: 'blob:snap' },
    ]);
    const res = resolveTaskFiles(t, [t], [], [], []);
    expect(res.inputs).toHaveLength(1);
    expect(res.inputs[0]).toMatchObject({ id: 'art-fast', name: 'snap.png', previewUrl: 'blob:snap' });
  });

  it('never classifies unsent composer draft images or post-completion uploads as previous task AI outputs', () => {
    const prev = mkTask({
      ID: 'tk-prev',
      Seq: 1,
      CreatedAt: '2026-12-07T08:00:00Z',
      CompletedAt: '2026-12-07T08:00:30Z',
    });
    const draftImg = mkArt({
      id: 'art-draft-img',
      name: '00adef99.png',
      mime_type: 'image/png',
      created_at: '2026-12-07T08:02:00Z',
    });

    const withDraftId = resolveTaskFiles(prev, [prev], [], [], [draftImg], ['art-draft-img']);
    expect(withDraftId.outputs).toEqual([]);
    expect(withDraftId.inputs).toEqual([]);

    // 即使未传 draftAttachmentIds，超出 CompletedAt + 3s 的新上传文件也不得归为上一轮 AI 产出
    const byCompletionBound = resolveTaskFiles(prev, [prev], [], [], [draftImg]);
    expect(byCompletionBound.outputs).toEqual([]);
  });
});
