import { ref, type ComputedRef, type InjectionKey } from 'vue';
import type { Message } from '../../domain/types';
import type { ArtifactMeta } from '../artifact/types';
import type { Step, Task } from './v2Types';
import { messageAttachmentsFromMessage } from './messageAttachments';
import { extractArtifactRef } from '../../components/chat/tools/toolDetailShared';
import { compareTasks } from '../../stores/chat/activityOrder';

export interface InlineFileRef {
  id: string;
  name: string;
  mimeType?: string;
  size?: number;
  createdAt?: string;
  previewUrl?: string;
  role: 'input' | 'output';
}

export interface ChatTaskFilesContext {
  messages: Message[];
  artifacts: ArtifactMeta[];
  /** 当前仍在输入框草稿中尚未发送的附件 ID，绝不能被误判为上一轮 AI 产出 */
  draftAttachmentIds?: string[];
}

export const CHAT_TASK_FILES_KEY: InjectionKey<ComputedRef<ChatTaskFilesContext>> = Symbol('chat-task-files-key');

interface RecordedTaskInput {
  sessionId: string;
  taskId: string;
  text: string;
  createdAtMs: number;
  files: InlineFileRef[];
}

const INPUT_CACHE_KEY = 'aranea:task-input-files:v1';
const MAX_RECORDED_TASKS = 80;
const recordedTaskInputsVersion = ref(0);
const recordedTaskInputs: RecordedTaskInput[] = loadRecordedTaskInputs();

function loadRecordedTaskInputs(): RecordedTaskInput[] {
  if (typeof localStorage === 'undefined') return [];
  try {
    const raw = localStorage.getItem(INPUT_CACHE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((row): row is RecordedTaskInput =>
      Boolean(row && typeof row.taskId === 'string' && Array.isArray(row.files)),
    );
  } catch {
    return [];
  }
}

function persistRecordedTaskInputs(): void {
  if (typeof localStorage === 'undefined') return;
  try {
    // 持久化时不保存短暂的 blob: previewUrl，仅存 artifact id 与元信息
    const serializable = recordedTaskInputs.slice(-MAX_RECORDED_TASKS).map((entry) => ({
      ...entry,
      files: entry.files.map(({ previewUrl: _drop, ...rest }) => rest),
    }));
    localStorage.setItem(INPUT_CACHE_KEY, JSON.stringify(serializable));
  } catch {
    /* ignore storage quota errors */
  }
}

/**
 * 记录用户在某条任务上提交的附件/图片，供 v2 TaskCard 立即回显（无需等待旧版 messageStore），
 * 并在刷新后保持映射。
 */
export function recordTaskInputFiles(
  sessionId: string,
  taskId: string,
  text: string,
  files: Array<{ id: string; name: string; mime_type?: string; previewUrl?: string }>,
): void {
  if (!sessionId || !taskId || !files.length) return;
  const cleanFiles: InlineFileRef[] = files
    .filter((f) => Boolean(f.id))
    .map((f) => ({
      id: f.id,
      name: f.name || f.id,
      mimeType: f.mime_type,
      previewUrl: f.previewUrl,
      createdAt: new Date().toISOString(),
      role: 'input' as const,
    }));
  if (!cleanFiles.length) return;
  const idx = recordedTaskInputs.findIndex((r) => r.taskId === taskId);
  const entry: RecordedTaskInput = {
    sessionId,
    taskId,
    text: normalizeText(text),
    createdAtMs: Date.now(),
    files: cleanFiles,
  };
  if (idx >= 0) recordedTaskInputs[idx] = entry;
  else recordedTaskInputs.push(entry);
  if (recordedTaskInputs.length > MAX_RECORDED_TASKS) {
    recordedTaskInputs.splice(0, recordedTaskInputs.length - MAX_RECORDED_TASKS);
  }
  recordedTaskInputsVersion.value += 1;
  persistRecordedTaskInputs();
}

export function adoptRecordedTaskInputFiles(oldTaskId: string, newTaskId: string): void {
  if (!oldTaskId || !newTaskId || oldTaskId === newTaskId) return;
  const entry = recordedTaskInputs.find((r) => r.taskId === oldTaskId);
  if (!entry) return;
  entry.taskId = newTaskId;
  recordedTaskInputsVersion.value += 1;
  persistRecordedTaskInputs();
}

function findRecordedInputs(task: Task, taskCreatedMs: number): InlineFileRef[] {
  // 读取响应式版本号，确保刚发送附件时 TaskCard 自动重新计算
  void recordedTaskInputsVersion.value;
  const byId = recordedTaskInputs.find((r) => r.taskId === task.ID);
  if (byId) return byId.files;
  const taskText = normalizeText(task.UserMessage);
  if (!taskText) return [];
  const candidates = recordedTaskInputs.filter((r) => r.sessionId === task.SessionID && r.text === taskText);
  if (candidates.length === 1) return candidates[0].files;
  if (candidates.length > 1 && Number.isFinite(taskCreatedMs)) {
    return [...candidates].sort(
      (a, b) => Math.abs(a.createdAtMs - taskCreatedMs) - Math.abs(b.createdAtMs - taskCreatedMs),
    )[0].files;
  }
  return [];
}

function parseMs(iso?: string | null): number {
  if (!iso) return Number.NaN;
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : Number.NaN;
}

function normalizeText(text?: string | null): string {
  return (text ?? '').trim();
}

export function getRecordedInputIdsForSession(sessionId: string): Set<string> {
  void recordedTaskInputsVersion.value;
  const out = new Set<string>();
  for (const entry of recordedTaskInputs) {
    if (entry.sessionId !== sessionId) continue;
    for (const f of entry.files) {
      if (f.id) out.add(f.id);
    }
  }
  return out;
}

/**
 * 将会话里的用户附件（交给 AI 的资料）与工具/会话产物（AI 产出的资料）
 * 精确归属到对应的 v2 Task，供对话消息流直接渲染预览与下载卡片。
 */
export function resolveTaskFiles(
  task: Task,
  allTasks: Task[],
  taskSteps: Step[],
  messages: Message[],
  artifacts: ArtifactMeta[],
  draftAttachmentIds: string[] = [],
): { inputs: InlineFileRef[]; outputs: InlineFileRef[] } {
  const draftIds = new Set(draftAttachmentIds.filter(Boolean));
  const artifactMap = new Map<string, ArtifactMeta>();
  for (const art of artifacts) {
    if (art.id && !draftIds.has(art.id)) artifactMap.set(art.id, art);
  }
  const activeArtifacts = artifacts.filter((art) => art.id && !draftIds.has(art.id));

  const orderedTasks = [...allTasks].sort(compareTasks);
  const taskIdx = orderedTasks.findIndex((item) => item.ID === task.ID);
  const taskCreatedMs = parseMs(task.CreatedAt);
  const nextTaskCreatedMs =
    taskIdx >= 0 && taskIdx + 1 < orderedTasks.length ? parseMs(orderedTasks[taskIdx + 1]?.CreatedAt) : Number.NaN;

  const userMessages = messages.filter((m) => m.role === 'user');
  const allUserAttachmentIds = new Set<string>();
  const userMessageAttachments = userMessages.map((msg) => {
    const refs = messageAttachmentsFromMessage(msg);
    for (const ref of refs) allUserAttachmentIds.add(ref.id);
    return { msg, refs, ms: parseMs(msg.created_at), text: normalizeText(msg.content_markdown) };
  });

  // 1) 为当前 Task 匹配对应的用户消息附件（优先本地发送记录 + 历史 message 附件）
  const inputsMap = new Map<string, InlineFileRef>();
  const addInput = (
    id: string,
    name?: string,
    mimeType?: string,
    size?: number,
    createdAt?: string,
    previewUrl?: string,
  ) => {
    if (!id) return;
    const existing = inputsMap.get(id);
    const meta = artifactMap.get(id);
    if (existing) {
      if (!existing.previewUrl && previewUrl) existing.previewUrl = previewUrl;
      return;
    }
    inputsMap.set(id, {
      id,
      name: meta?.name || name || id,
      mimeType: meta?.mime_type || mimeType,
      size: meta?.size ?? size,
      createdAt: meta?.created_at || createdAt,
      previewUrl,
      role: 'input',
    });
  };

  for (const rec of findRecordedInputs(task, taskCreatedMs)) {
    allUserAttachmentIds.add(rec.id);
    addInput(rec.id, rec.name, rec.mimeType, rec.size, rec.createdAt, rec.previewUrl);
  }

  const taskText = normalizeText(task.UserMessage);
  let matchedUserEntry: (typeof userMessageAttachments)[number] | undefined;

  if (taskText) {
    const textMatches = userMessageAttachments.filter((entry) => entry.text === taskText);
    if (textMatches.length === 1) {
      matchedUserEntry = textMatches[0];
    } else if (textMatches.length > 1 && Number.isFinite(taskCreatedMs)) {
      matchedUserEntry = [...textMatches].sort(
        (a, b) => Math.abs((a.ms || 0) - taskCreatedMs) - Math.abs((b.ms || 0) - taskCreatedMs),
      )[0];
    }
  }
  if (!matchedUserEntry && taskIdx >= 0 && taskIdx < userMessageAttachments.length) {
    const byIndex = userMessageAttachments[taskIdx];
    if (
      byIndex &&
      (!Number.isFinite(taskCreatedMs) ||
        !Number.isFinite(byIndex.ms) ||
        Math.abs(byIndex.ms - taskCreatedMs) <= 120_000)
    ) {
      matchedUserEntry = byIndex;
    }
  }
  if (matchedUserEntry) {
    for (const ref of matchedUserEntry.refs) {
      addInput(ref.id, ref.name, ref.mime_type, ref.size, matchedUserEntry.msg.created_at);
    }
  }

  // 2) 工具步骤直接产出的 artifact（优先识别为 AI 产出，防止与首轮时间窗冲突）
  const toolOutputIds = new Set<string>();
  const outputsMap = new Map<string, InlineFileRef>();
  const addOutput = (id: string, name?: string, mimeType?: string, size?: number, createdAt?: string) => {
    if (!id || outputsMap.has(id)) return;
    const meta = artifactMap.get(id);
    outputsMap.set(id, {
      id,
      name: meta?.name || name || id,
      mimeType: meta?.mime_type || mimeType,
      size: meta?.size ?? size,
      createdAt: meta?.created_at || createdAt,
      role: 'output',
    });
  };

  for (const step of taskSteps) {
    if (step.Kind !== 'action') continue;
    const ref = extractArtifactRef(step.ToolResult);
    if (!ref?.id) continue;
    toolOutputIds.add(ref.id);
    if (!allUserAttachmentIds.has(ref.id)) {
      addOutput(ref.id, ref.name, undefined, undefined, step.CompletedAt || step.StartedAt);
    }
  }

  // 3) 归属在发送本轮之前由用户上传的资料（包含首轮开始前、以及上轮结束后至本轮发送前上传的图片/文档）
  const preTaskInputIds = new Set<string>();
  for (const art of activeArtifacts) {
    if (!art.id || toolOutputIds.has(art.id)) continue;
    const artMs = parseMs(art.created_at);
    if (!Number.isFinite(artMs)) continue;
    // 找出每个非工具产物最合理的「前置上传」归属任务：第一个 CreatedAt >= artMs - 1500 且上轮结束时间 < artMs 的任务
    for (let i = 0; i < orderedTasks.length; i++) {
      const tk = orderedTasks[i];
      const tkStart = parseMs(tk.CreatedAt);
      if (!Number.isFinite(tkStart)) continue;
      const pTk = i > 0 ? orderedTasks[i - 1] : undefined;
      const pEnd = pTk ? parseMs(pTk.CompletedAt || pTk.CreatedAt) : Number.NEGATIVE_INFINITY;
      if (artMs > pEnd && artMs <= tkStart + 1500) {
        preTaskInputIds.add(art.id);
        if (i === taskIdx) {
          addInput(art.id, art.name, art.mime_type, art.size, art.created_at);
        }
        break;
      }
    }
  }

  // 4) 会话产物中落在本轮执行时间窗口内的非用户上传文件，归入本轮 AI 产出资料
  //    严守任务结束时间上限（CompletedAt + 3s），避免任务结束后新上传的草稿图片被误算为上一轮 AI 产出
  const taskCompletedMs = parseMs(task.CompletedAt);
  if (Number.isFinite(taskCreatedMs)) {
    for (const art of activeArtifacts) {
      if (!art.id || allUserAttachmentIds.has(art.id) || preTaskInputIds.has(art.id)) continue;
      const artMs = parseMs(art.created_at);
      if (!Number.isFinite(artMs)) continue;
      const afterStart = artMs > taskCreatedMs + 1500;
      const validCompleted = Number.isFinite(taskCompletedMs) && taskCompletedMs >= taskCreatedMs;
      const beforeEnd = !validCompleted || artMs <= taskCompletedMs + 3000;
      const beforeNext = !Number.isFinite(nextTaskCreatedMs) || artMs < nextTaskCreatedMs;
      if (afterStart && beforeEnd && beforeNext) {
        addOutput(art.id, art.name, art.mime_type, art.size, art.created_at);
      }
    }
  }

  return {
    inputs: [...inputsMap.values()],
    outputs: [...outputsMap.values()],
  };
}
