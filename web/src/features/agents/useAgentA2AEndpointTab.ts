import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import type { A2AAgentCard } from '../a2a/types';
import { useA2AStore } from '../../stores/a2a';

export function useAgentA2AEndpointTab(agentId: () => string) {
  const $q = useQuasar();
  const { t } = useI18n();
  const a2aStore = useA2AStore();
  const loading = ref(false);
  const saving = ref(false);
  const card = ref<A2AAgentCard | null>(null);

  const capabilityLines = computed({
    get: () =>
      (card.value?.capabilities ?? [])
        .map((c) => (c.description && c.description !== c.name ? `${c.name}: ${c.description}` : c.name))
        .join('\n'),
    set: (text: string) => {
      if (!card.value) return;
      card.value.capabilities = text
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean)
        .map((line) => {
          const idx = line.indexOf(':');
          const name = (idx === -1 ? line : line.slice(0, idx)).trim();
          const description = (idx === -1 ? '' : line.slice(idx + 1)).trim();
          return {
            name,
            description: description || name,
            input_schema_json: '{}',
            output_schema_json: '{}',
          };
        })
        .filter((c) => c.name);
    },
  });

  let loadSeq = 0;

  async function loadCard() {
    const id = agentId().trim();
    if (!id) return;
    const seq = ++loadSeq;
    loading.value = true;
    try {
      const fetched = await a2aStore.refreshCard(id);
      if (seq !== loadSeq) return;
      card.value = fetched;
    } catch {
      if (seq !== loadSeq) return;
      card.value = {
        agent_id: id,
        display_name: '',
        workspace: '',
        enabled: false,
        capabilities: [],
        updated_at: '',
      };
    } finally {
      if (seq === loadSeq) {
        loading.value = false;
      }
    }
  }

  async function saveEndpoint() {
    if (!card.value) return;
    if (card.value.enabled && card.value.capabilities.length === 0) {
      card.value.capabilities = [
        {
          name: 'chat',
          description: 'Default chat capability',
          input_schema_json: '{}',
          output_schema_json: '{}',
        },
      ];
    }
    saving.value = true;
    try {
      card.value = await a2aStore.updateCard(agentId(), {
        enabled: card.value.enabled,
        capabilities: card.value.capabilities,
      });
      $q.notify({ type: 'positive', message: 'A2A AgentCard 已更新' });
    } catch (error) {
      $q.notify({ type: 'negative', message: error instanceof Error ? error.message : '保存失败' });
    } finally {
      saving.value = false;
    }
  }

  function setCardEnabled(val: boolean) {
    if (card.value) card.value.enabled = val;
  }

  async function copyEndpointUrl() {
    const url = card.value?.endpoint_url?.trim();
    if (!url) return;
    try {
      await navigator.clipboard.writeText(url);
      $q.notify({ type: 'positive', message: t('agentSettings.a2aUrlCopied') });
    } catch {
      $q.notify({ type: 'negative', message: t('agentSettings.a2aCopyFailed') });
    }
  }

  watch(
    () => agentId().trim(),
    (next, prev) => {
      if (next && next !== prev) void loadCard();
    },
  );
  onMounted(loadCard);

  return {
    loading,
    saving,
    card,
    capabilityLines,
    loadCard,
    setCardEnabled,
    saveEndpoint,
    copyEndpointUrl,
  };
}
