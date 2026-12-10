// 输入框「交给谁」的发送：交给编码工具 = 直接派一个编码任务，挂在这段对话下（不经精灵）；
// 交给同事 / 团队 = 作为这段对话的下一步开一段新会话（与会话中心「交给下一位」同一条路）。
// 每段对话记住选过的对象，直到改回精灵。
import { ref, watch, type Ref } from 'vue';
import { Notify } from 'quasar';
import { listArtifacts } from '../../artifact/api';
import type { ArtifactMeta } from '../../artifact/types';
import { dispatchCodingTask } from '../../coding/api';
import { isAbsPath } from '../../conversations/handoff';
import { dispatchTask } from '../../conversations/useTaskDispatch';
import type { ChatAttachment } from '../../../components/chat/types';
import { parseKratosApiError } from '../../../utils/kratosError';
import { randomUUID } from '../../../utils/uuid';
import { loadTarget, saveTarget, SPIRIT_TARGET, type ComposerTarget } from '../composerTarget';

/** 派出去以后让会话中心刷新执行列表（新任务出现在这段对话下） */
export const CC_REFRESH_EVENT = 'aranea:cc-refresh';

type Translate = (key: string, named?: Record<string, unknown>) => string;

export interface ComposerDispatchDeps {
  sessionId: Ref<string | undefined>;
  inputText: Ref<string>;
  attachments: Ref<ChatAttachment[]>;
  removeAttachment: (id: string) => void;
  /** 精灵的 agent id（没有会话时新建资料袋用） */
  spiritId: () => string;
  /** 空白页直派编码工具时按需补建锚点会话，使任务能落进会话中心并立刻跳转查看 */
  createAnchorSession?: (title: string) => Promise<string>;
  /** 派发成功后的路由/焦点回调（新建会话或切换到被交接同事的流式对话） */
  onDispatched?: (info: { anchorId?: string; sessionId?: string; codingTaskId?: string }) => void;
  t: Translate;
}

const firstLine = (text: string) => {
  const line = text.split('\n').find((l) => l.trim()) ?? '';
  return line.length > 40 ? `${line.slice(0, 40)}…` : line.trim();
};

export function useComposerDispatch(deps: ComposerDispatchDeps) {
  const target = ref<ComposerTarget>(loadTarget(deps.sessionId.value));
  const busy = ref(false);
  // 同一次发送重试用同一个请求号（服务端去重）；发成功或改了内容就换
  let requestId = randomUUID();

  watch(deps.sessionId, (sid) => {
    target.value = loadTarget(sid);
  });
  watch([deps.inputText, target], () => {
    if (!busy.value) requestId = randomUUID();
  });

  function setTarget(v: ComposerTarget) {
    target.value = v;
    saveTarget(deps.sessionId.value, v);
  }

  /** 附件是这段会话里已上传的资料：取它们的元数据（本机路径 / 复制给别的会话用） */
  async function attachmentMetas(sid: string | undefined): Promise<ArtifactMeta[]> {
    const ids = deps.attachments.value.map((a) => a.id);
    if (!ids.length || !sid) return [];
    const { items } = await listArtifacts({ session_id: sid, limit: 200 });
    return ids.map((id) => items.find((m) => m.id === id)).filter((m): m is ArtifactMeta => Boolean(m));
  }

  function done(who: string) {
    deps.inputText.value = '';
    for (const a of [...deps.attachments.value]) deps.removeAttachment(a.id);
    requestId = randomUUID();
    Notify.create({ type: 'positive', message: deps.t('chat.to.sent', { who }) });
    window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));
  }

  async function dispatch() {
    const tg = target.value;
    const text = deps.inputText.value.trim();
    if (tg.kind === 'spirit' || !text || busy.value) return;
    if (deps.attachments.value.some((a) => a.progress < 1)) {
      Notify.create({ type: 'warning', message: deps.t('taskWorkspace.uploadPending') });
      return;
    }
    const sid = deps.sessionId.value;
    busy.value = true;
    try {
      const metas = await attachmentMetas(sid);
      if (tg.kind === 'tool') {
        // 编码工具读本机文件：资料给本机绝对路径
        if (metas.some((m) => !isAbsPath(m.storage_uri))) {
          Notify.create({ type: 'warning', message: deps.t('chat.to.noLocalPath') });
          return;
        }
        let effectiveSid = sid;
        if (!effectiveSid && deps.createAnchorSession) {
          effectiveSid = (await deps.createAnchorSession(firstLine(text)).catch(() => '')) || undefined;
        }
        const prompt = metas.length
          ? `${text}\n\n${deps.t('chat.to.materials')}\n${metas.map((m) => `- ${m.name}: ${m.storage_uri}`).join('\n')}`
          : text;
        const res = await dispatchCodingTask({
          sessionId: effectiveSid,
          agentKey: tg.agentKey,
          projectQuery: tg.project,
          prompt,
          origin: 'composer',
          requestId,
          workspaceMode: tg.workspaceMode,
          permission: tg.permission,
          model: tg.model,
          effort: tg.effort,
        });
        if (!res.task?.id) {
          Notify.create({ type: 'warning', message: deps.t('chat.to.projectAmbiguous', { name: tg.project }) });
          return;
        }
        if (res.task.status === 'failed' || res.task.status === 'cancelled') {
          Notify.create({
            type: 'negative',
            message: deps.t('chat.to.failed', { msg: res.task.error || res.task.id }),
          });
          return;
        }
        done(tg.name);
        deps.onDispatched?.({ anchorId: effectiveSid, sessionId: effectiveSid, codingTaskId: res.task.id });
        return;
      }
      if (tg.kind === 'flow') {
        const filledState: Record<string, string> = { ...tg.state };
        for (const reqKey of tg.requiredFields) {
          if (!filledState[reqKey]?.trim()) filledState[reqKey] = firstLine(text);
        }
        const flowOut = await dispatchTask({
          mode: sid ? 'handoff' : 'new',
          anchorId: sid || undefined,
          title: firstLine(text),
          body: text,
          target: {
            kind: 'flow',
            graphId: tg.graphId,
            name: tg.name,
            inputKeys: tg.inputKeys.length ? tg.inputKeys : ['user_input', 'input'],
            state: filledState,
          },
          materials: metas.map((meta) => ({ meta })),
          deliver: [],
          buildHand: () => text,
          spiritId: deps.spiritId(),
          recordTitle: firstLine(text),
        });
        if (!flowOut.ok) {
          Notify.create({
            type: 'negative',
            message: deps.t('chat.to.failed', { msg: flowOut.message || flowOut.code }),
          });
          return;
        }
        done(tg.name);
        deps.onDispatched?.({ anchorId: flowOut.anchorId, sessionId: flowOut.anchorId });
        return;
      }

      const out = await dispatchTask({
        mode: sid ? 'handoff' : 'new',
        anchorId: sid || undefined,
        title: firstLine(text),
        body: text,
        target: { kind: tg.kind, id: tg.id, key: tg.key, name: tg.name },
        materials: metas.map((meta) => ({ meta })),
        deliver: [],
        buildHand: () => text,
        spiritId: deps.spiritId(),
        recordTitle: firstLine(text),
      });
      if (!out.ok) {
        Notify.create({ type: 'negative', message: deps.t('chat.to.failed', { msg: out.message || out.code }) });
        return;
      }
      done(tg.name);
      deps.onDispatched?.({ anchorId: out.anchorId, sessionId: out.sessionId });
    } catch (err) {
      Notify.create({ type: 'negative', message: deps.t('chat.to.failed', { msg: parseKratosApiError(err).message }) });
    } finally {
      busy.value = false;
    }
  }

  return { target, setTarget, busy, dispatch, reset: () => setTarget(SPIRIT_TARGET) };
}
