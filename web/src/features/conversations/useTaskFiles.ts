// 任务的资料：「交给 AI 的文档」= 资料袋 + 用户在会话中上传/发送的附件；
// 「AI 产出文档」= 各次执行中工具产出或执行窗口内生成的制品（排除用户上传资料）。
// 同一份文件（sha256 相同）只算在第一次出现的地方——交给智能体时复制过去的资料不会被当成它交出来的。
import { ref, watch, type Ref } from 'vue';
import { listArtifacts } from '../artifact/api';
import type { ArtifactMeta } from '../artifact/types';
import { useChatActivityStore } from '../../stores/chat/activityV2Store';
import { extractArtifactRef } from '../../components/chat/tools/toolDetailShared';
import { getRecordedInputIdsForSession } from '../chat/taskFileRefs';
import { flat, sumOf, type ConvTask, type Execution } from './model';

export interface ExecOutputs {
  exec: Execution;
  files: ArtifactMeta[];
}

const PER_SESSION = 100;

function parseMs(iso?: string | null): number {
  if (!iso) return Number.NaN;
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : Number.NaN;
}

export function useTaskFiles(task: Ref<ConvTask | undefined>) {
  const inputs = ref<ArtifactMeta[]>([]);
  const outputs = ref<ExecOutputs[]>([]);
  const loading = ref(false);
  const failed = ref(false);
  let seq = 0;

  function classifySessionItems(
    sessionId: string,
    items: ArtifactMeta[],
  ): { userInputs: ArtifactMeta[]; aiOutputs: ArtifactMeta[] } {
    const userInputs: ArtifactMeta[] = [];
    const aiOutputs: ArtifactMeta[] = [];
    if (!items.length) return { userInputs, aiOutputs };

    const recordedIds = getRecordedInputIdsForSession(sessionId);
    const toolOutputIds = new Set<string>();
    const taskWindows: Array<{ start: number; end: number }> = [];

    try {
      const activityStore = useChatActivityStore();
      const tasks = [...activityStore.getSessionTasks(sessionId)].sort(
        (a, b) => a.Seq - b.Seq || parseMs(a.CreatedAt) - parseMs(b.CreatedAt),
      );
      for (const tk of tasks) {
        const start = parseMs(tk.CreatedAt);
        const end = parseMs(tk.CompletedAt);
        if (Number.isFinite(start)) {
          taskWindows.push({ start, end });
        }
        const turns = activityStore.getTaskTurns(tk.ID);
        for (const turn of turns) {
          for (const st of activityStore.getTurnSteps(turn.ID)) {
            if (st.Kind !== 'action') continue;
            const refObj = extractArtifactRef(st.ToolResult);
            if (refObj?.id) toolOutputIds.add(refObj.id);
          }
        }
      }
    } catch {
      /* Pinia 未挂载或 store 不可用时走时间/本地记录兜底 */
    }

    for (const art of items) {
      // C5：后端记录了来源就直接用，不再靠时间窗口 / 本机记录去猜
      if (art.origin === 'user_upload') {
        userInputs.push(art);
        continue;
      }
      if (art.origin === 'tool_output') {
        aiOutputs.push(art);
        continue;
      }
      // 以下为没有来源字段的旧数据的兜底判断
      if (toolOutputIds.has(art.id)) {
        aiOutputs.push(art);
        continue;
      }
      if (recordedIds.has(art.id)) {
        userInputs.push(art);
        continue;
      }
      const artMs = parseMs(art.created_at);
      if (Number.isFinite(artMs) && taskWindows.length > 0) {
        // 落在任一任务「开始后 1.5s ~ 完成后 3s」执行窗口内的非用户记录制品视为 AI 产出；
        // 其余（任务开始前上传、两轮间隔中上传、或最新任务结束后刚上传的图/文档）均归入「交给 AI 的文档」
        const insideExecWindow = taskWindows.some((w) => {
          const afterStart = artMs > w.start + 1500;
          const validEnd = Number.isFinite(w.end) && w.end >= w.start;
          const beforeEnd = !validEnd || artMs <= w.end + 3000;
          return afterStart && beforeEnd;
        });
        if (insideExecWindow) {
          aiOutputs.push(art);
        } else {
          userInputs.push(art);
        }
        continue;
      }
      // 无 v2 任务时间窗口时，常见图片上传（如粘贴截图）优先视为用户交给 AI 的资料
      if ((art.mime_type || '').toLowerCase().startsWith('image/')) {
        userInputs.push(art);
      } else {
        aiOutputs.push(art);
      }
    }
    return { userInputs, aiOutputs };
  }

  async function load() {
    const t = task.value;
    const mine = ++seq;
    if (!t) {
      inputs.value = [];
      outputs.value = [];
      return;
    }
    loading.value = true;
    const sessions = flat(t).filter((e) => e.kind === 'session');
    const ids = [t.recordId ?? '', ...sessions.map((e) => e.refId)];
    const lists = await Promise.allSettled(
      ids.map((id) => (id ? listArtifacts({ session_id: id, limit: PER_SESSION }) : Promise.resolve({ items: [] }))),
    );
    if (mine !== seq) return;
    failed.value = lists.some((r) => r.status === 'rejected');
    const got = lists.map((r) => (r.status === 'fulfilled' ? r.value.items : []));
    const seen = new Set<string>();
    const fresh = (xs: ArtifactMeta[]) =>
      [...xs]
        .sort((a, b) => a.created_at.localeCompare(b.created_at))
        .filter((a) => {
          // 仅对「同名 + 同内容」去重（避免资料袋复制到会话重复计数），
          // 不同文件名的副本（如 3d_snake_v2.html 与 3d_snake_v3.html）即使内容相同也各自保留。
          const normName = (a.name || '').trim().toLowerCase();
          const k = a.sha256 ? `${normName}|${a.sha256}` : a.id;
          if (seen.has(k)) return false;
          seen.add(k);
          return true;
        });

    const bagInputs = fresh(got[0] ?? []);
    const allInputs: ArtifactMeta[] = [...bagInputs];
    const execOutputs: ExecOutputs[] = [];

    sessions.forEach((exec, i) => {
      const sessionItems = fresh(got[i + 1] ?? []);
      const { userInputs, aiOutputs } = classifySessionItems(exec.refId, sessionItems);
      allInputs.push(...userInputs);
      execOutputs.push({ exec, files: aiOutputs });
    });

    inputs.value = allInputs;
    outputs.value = execOutputs;
    loading.value = false;
  }

  // 换任务、执行数变了或轮次增加时自动重读，确保最新 AI 产出文件即时出现
  watch(
    () => (task.value ? `${task.value.id}|${flat(task.value).length}|${sumOf(task.value, 'turns')}` : ''),
    () => void load(),
    { immediate: true },
  );

  return { inputs, outputs, loading, failed, reload: load };
}
