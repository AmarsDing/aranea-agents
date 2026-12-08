// web/src/features/evaluation/useAddToEvalDataset.ts
//
// P1-1 对话 / Trace → 评测用例与 Badcase 一键转化：对话框状态 + 提交逻辑。
// 数据流：对话中心 / Trace 详情弹窗 → openWith(payload)
//   → 本 composable 预填 input / expected_output / rubric → 选数据集（或新建 Badcases）
//   → evaluationStore.importCases（复用 P0-001 UploadCases 通道）。
import { ref } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useEvaluationStore } from '../../stores/evaluation';

export type AddToEvalCasePayload = {
  /** 用户消息（case input） */
  input: string;
  /** Agent 最终回复（case expected_output，可为空；badcase=true 时强制留空） */
  expected_output: string;
  /** 溯源元数据（写入 case metadata_json.source_*） */
  source_task_id?: string;
  source_session_id?: string;
  source_trace_id?: string;
  /** Team sessions produce status text, not a replayable single-agent answer. */
  is_team?: boolean;
  /** 标为 Badcase：expectedOutput 默认留空，自动预填失败原因至 rubric，优先归入或新建 Badcases 集 */
  badcase?: boolean;
  /** 预填评分要求（如失败原因摘要） */
  default_rubric?: string;
  /** 无匹配数据集时预填的新建数据集名称 */
  default_dataset_name?: string;
  /** 当 input/expected_output 缺失且有 source_session_id 时，自动从会话消息回填 */
  hydrate_from_session?: boolean;
  /** 会话回填仍无输入时的兜底描述 */
  fallback_input?: string;
};

export function useAddToEvalDataset() {
  const $q = useQuasar();
  const { t } = useI18n();
  const evaluationStore = useEvaluationStore();

  const open = ref(false);
  const submitting = ref(false);
  const datasetsLoading = ref(false);
  const datasetOptions = ref<{ label: string; value: string }[]>([]);
  /** existing = 选已有数据集；new = 内联新建 */
  const mode = ref<'existing' | 'new'>('existing');
  const datasetId = ref('');
  const newDatasetName = ref('');
  const input = ref('');
  const expectedOutput = ref('');
  /** P3-2：用例级 llm_as_judge 评分标准（写入 metadata_json.rubric）。 */
  const rubric = ref('');
  let sourceMeta: Record<string, unknown> = {};

  async function openWith(payload: AddToEvalCasePayload) {
    if (payload.is_team) {
      $q.notify({ type: 'warning', message: t('evaluationPage.addCaseTeamBlocked') });
      return;
    }
    const isBadcase = Boolean(payload.badcase);
    const preferredDatasetName = payload.default_dataset_name?.trim() || (isBadcase ? 'Badcases' : '');

    let resolvedInput = payload.input;
    let resolvedOutput = payload.expected_output;
    if (
      payload.hydrate_from_session &&
      payload.source_session_id &&
      (!resolvedInput || (!isBadcase && !resolvedOutput))
    ) {
      try {
        const { listSessionChatMessages } = await import('../session/api');
        const msgPage = await listSessionChatMessages(payload.source_session_id, 50);
        const lastUser = [...msgPage.items].reverse().find((m) => m.role === 'user' && m.content_markdown?.trim());
        const lastAssistant = [...msgPage.items]
          .reverse()
          .find((m) => m.role === 'assistant' && m.content_markdown?.trim());
        if (!resolvedInput && lastUser?.content_markdown?.trim()) {
          resolvedInput = lastUser.content_markdown.trim();
        }
        if (!resolvedOutput && lastAssistant?.content_markdown?.trim()) {
          resolvedOutput = lastAssistant.content_markdown.trim();
        }
      } catch {
        // 会话消息不可读时退回调用方传入或兜底字段
      }
    }
    if (!resolvedInput && payload.fallback_input?.trim()) {
      resolvedInput = payload.fallback_input.trim();
    }

    input.value = resolvedInput;
    expectedOutput.value = isBadcase ? '' : resolvedOutput;
    rubric.value = payload.default_rubric ?? '';

    sourceMeta = {};
    if (payload.source_trace_id || (isBadcase && !payload.source_task_id && !payload.source_session_id)) {
      sourceMeta.source = 'trace';
    } else if (payload.source_task_id || payload.source_session_id) {
      sourceMeta.source = 'chat';
    }
    if (payload.source_task_id) sourceMeta.task_id = payload.source_task_id;
    if (payload.source_session_id) sourceMeta.session_id = payload.source_session_id;
    if (payload.source_trace_id) sourceMeta.trace_id = payload.source_trace_id;
    if (isBadcase) sourceMeta.badcase = true;

    mode.value = 'existing';
    datasetId.value = '';
    newDatasetName.value = preferredDatasetName;
    open.value = true;
    datasetsLoading.value = true;
    try {
      const res = await evaluationStore.loadDatasets({ limit: 200 });
      datasetOptions.value = res.items.map((d) => ({
        label: t('evaluationPage.datasetOptionLabel', { name: d.name, count: d.case_count }),
        value: d.id,
      }));
      if (isBadcase) {
        const badcaseDs = res.items.find(
          (d) =>
            (preferredDatasetName && d.name.toLowerCase() === preferredDatasetName.toLowerCase()) ||
            /badcase/i.test(d.name),
        );
        if (badcaseDs) {
          mode.value = 'existing';
          datasetId.value = badcaseDs.id;
        } else {
          mode.value = 'new';
          newDatasetName.value = preferredDatasetName || 'Badcases';
          datasetId.value = res.items[0]?.id ?? '';
        }
      } else if (preferredDatasetName) {
        const matched = res.items.find((d) => d.name.toLowerCase() === preferredDatasetName.toLowerCase());
        if (matched) {
          mode.value = 'existing';
          datasetId.value = matched.id;
        } else if (!res.items.length) {
          mode.value = 'new';
          newDatasetName.value = preferredDatasetName;
        } else {
          datasetId.value = res.items[0]?.id ?? '';
        }
      } else {
        datasetId.value = res.items[0]?.id ?? '';
        if (!res.items.length) mode.value = 'new';
      }
    } catch (e) {
      // 数据集列表加载失败不阻断：降级为新建模式。
      console.warn('[evaluation] load datasets for add-case dialog failed:', e);
      datasetOptions.value = [];
      mode.value = 'new';
      newDatasetName.value = preferredDatasetName;
    } finally {
      datasetsLoading.value = false;
    }
  }

  async function submit(): Promise<boolean> {
    const trimmedInput = input.value.trim();
    if (!trimmedInput) {
      $q.notify({ type: 'warning', message: t('evaluationPage.addCaseInputRequired') });
      return false;
    }
    let targetId = datasetId.value;
    if (mode.value === 'new') {
      const name = newDatasetName.value.trim();
      if (!name) {
        $q.notify({ type: 'warning', message: t('evaluationPage.addCaseDatasetRequired') });
        return false;
      }
      targetId = '';
    } else if (!targetId) {
      $q.notify({ type: 'warning', message: t('evaluationPage.addCaseDatasetRequired') });
      return false;
    }
    submitting.value = true;
    try {
      if (mode.value === 'new') {
        const ds = await evaluationStore.addDataset({ name: newDatasetName.value.trim() });
        targetId = ds.id;
      }
      const caseObj: Record<string, string> = {
        input: trimmedInput,
        expected_output: expectedOutput.value.trim(),
      };
      const meta: Record<string, unknown> = { ...sourceMeta };
      const trimmedRubric = rubric.value.trim();
      if (trimmedRubric) {
        meta.rubric = trimmedRubric;
      }
      if (Object.keys(meta).length) {
        caseObj.metadata_json = JSON.stringify(meta);
      }
      const n = await evaluationStore.importCases(targetId, JSON.stringify([caseObj]));
      open.value = false;
      $q.notify({ type: 'positive', message: t('evaluationPage.addCaseOk', { n }) });
      return true;
    } catch (e) {
      $q.notify({
        type: 'negative',
        message: e instanceof Error ? e.message : t('evaluationPage.addCaseFailed'),
      });
      return false;
    } finally {
      submitting.value = false;
    }
  }

  return {
    open,
    submitting,
    datasetsLoading,
    datasetOptions,
    mode,
    datasetId,
    newDatasetName,
    input,
    expectedOutput,
    rubric,
    openWith,
    submit,
  };
}
