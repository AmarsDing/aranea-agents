import { i18n as workflowI18n } from '../../i18n';
import { computed, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import type { PlatformResourceInput } from '../platform/types';
import type {
  McpKeyValue,
  McpProbeMode,
  McpServerConfig,
  McpServerFormValue,
  McpServerMetadata,
  McpServerRow,
  McpServerValidateResult,
} from './types';
import { parseJSON, mcpTestNotify, diagnoseMcpErrorKey } from './utils';
import { parseMcpQuickInput, slugifyMcpKey } from './importers';
import { useMcpStore } from '../../stores/mcp';

const slugPattern = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

const transportOptions = [
  { label: 'stdio', value: 'stdio' },
  { label: 'SSE', value: 'sse' },
  { label: 'Streamable HTTP', value: 'streamable_http' },
];

const authTypeOptions = [
  { label: '无', value: '' },
  { label: 'API Key / Bearer', value: 'api_key' },
  { label: 'OAuth2 静态 Token', value: 'oauth2_static' },
  { label: 'OAuth2 Client Credentials', value: 'oauth2_client_credentials' },
  { label: 'OAuth2 Refresh Token', value: 'oauth2_refresh' },
];

const probeModeOptions = [
  { label: '连通性（默认）', value: 'connectivity' },
  { label: '带认证探活', value: 'auth_aware' },
  { label: '完整握手', value: 'full_handshake' },
];

function normalizeFormTransport(raw?: string): 'stdio' | 'sse' | 'streamable_http' {
  const v = (raw || '').trim().toLowerCase();
  if (v === 'stdio' || v === 'sse') return v;
  if (v === 'streamable' || v === 'streamable_http' || v === 'streamablehttp' || v === 'http') {
    return 'streamable_http';
  }
  return 'streamable_http';
}

function normalizeFormProbeMode(raw?: string): McpProbeMode {
  if (raw === 'auth_aware' || raw === 'full_handshake') return raw;
  return 'connectivity';
}

function emptyForm(): McpServerFormValue {
  return {
    name: '',
    display_name: '',
    description: '',
    transport: 'streamable_http',
    url: '',
    command: '',
    argsText: '',
    headers: [],
    env: [],
    tool_prefix: '',
    timeout_sec: 60,
    session_reconnect_max: 0,
    auth_type: '',
    auth_api_key: '',
    auth_header_name: '',
    auth_token_url: '',
    auth_client_id: '',
    auth_client_secret: '',
    auth_scope: '',
    auth_access_token: '',
    auth_refresh_token: '',
    enabled: true,
    require_user_credentials: false,
    allow_adhoc_http: false,
    probe_mode: 'connectivity',
  };
}

function isHttpUrl(value: string) {
  try {
    const parsed = new URL(value);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:';
  } catch {
    return false;
  }
}

function isSensitiveKey(key: string) {
  const lower = key.trim().toLowerCase();
  if (!lower || lower === 'token_url' || lower.endsWith('_url')) return false;
  return /authorization|token|secret|password|key|cookie|bearer/i.test(lower);
}

function recordToPairs(record: Record<string, string>): McpKeyValue[] {
  return Object.entries(record).map(([key, value]) => ({ key, value: String(value ?? '') }));
}

function pairsToRecord(pairs: McpKeyValue[]) {
  return Object.fromEntries(pairs.map((item) => [item.key.trim(), item.value]).filter(([key]) => key));
}

function slugRule(value: string) {
  return slugPattern.test(value) || workflowI18n.global.t('scheduling.validation.slug');
}

function urlRule(value: string) {
  return isHttpUrl(value) || '请输入有效的 HTTP(S) URL';
}

function commandRule(value: string) {
  return Boolean(value.trim()) || 'stdio 传输需要填写 command';
}

export function useMcpServerForm(
  props: { modelValue: boolean; row: McpServerRow | null },
  emit: {
    (e: 'update:modelValue', value: boolean): void;
    (e: 'saved', row: McpServerRow): void;
    (e: 'tested'): void;
  },
) {
  const $q = useQuasar();
  const mcpStore = useMcpStore();

  const saving = ref(false);
  const testing = ref(false);
  const validating = ref(false);
  const serverError = ref('');
  const validatePreview = ref<{
    ok: boolean;
    message: string;
    toolNames: string[];
    toolCount?: number;
    hint: string;
  } | null>(null);
  const keyManuallyEdited = ref(false);
  const form = reactive<McpServerFormValue>(emptyForm());

  const usesUrl = computed(() => form.transport === 'sse' || form.transport === 'streamable_http');
  const canSave = computed(
    () => slugPattern.test(form.name) && (usesUrl.value ? isHttpUrl(form.url) : Boolean(form.command.trim())),
  );
  const isOAuthAuth = computed(() => form.auth_type.startsWith('oauth2'));

  watch(
    () => props.modelValue,
    (open) => {
      if (open) resetForm();
    },
  );

  watch(
    () => form.display_name,
    (val) => {
      if (props.row || keyManuallyEdited.value) return;
      const slug = slugifyMcpKey(val);
      if (val.trim() && slug !== 'mcp-server') {
        form.name = slug;
      }
    },
  );

  function markKeyEdited() {
    keyManuallyEdited.value = true;
  }

  function applyQuickInput(raw: string): boolean {
    const parsed = parseMcpQuickInput(raw);
    if (!parsed) return false;
    form.transport = parsed.transport;
    if (parsed.transport === 'stdio') {
      form.command = parsed.command;
      form.argsText = parsed.args.join('\n');
      form.url = '';
    } else {
      form.url = parsed.url;
      form.command = '';
      form.argsText = '';
    }
    if (!form.name.trim()) {
      form.name = parsed.key;
    }
    if (!form.display_name.trim()) {
      form.display_name = parsed.displayName;
    }
    validatePreview.value = null;
    return true;
  }

  function resetForm() {
    serverError.value = '';
    validatePreview.value = null;
    keyManuallyEdited.value = Boolean(props.row);
    const row = props.row;
    const config = parseJSON<McpServerConfig>(row?.config_json, {});
    Object.assign(form, {
      name: row?.key || '',
      display_name: row?.name || '',
      description: row?.description || '',
      transport: normalizeFormTransport(config.transport),
      url: config.url || '',
      command: config.command || '',
      argsText: (config.args || []).join('\n'),
      headers: recordToPairs(config.headers || {}),
      env: recordToPairs(config.env || {}),
      tool_prefix: config.tool_prefix || '',
      timeout_sec: config.timeout_sec || 60,
      session_reconnect_max: config.session_reconnect_max || 0,
      auth_type: config.auth?.type || '',
      auth_api_key: config.auth?.api_key || '',
      auth_header_name: config.auth?.header_name || '',
      auth_token_url: config.auth?.token_url || '',
      auth_client_id: config.auth?.client_id || '',
      auth_client_secret: config.auth?.client_secret || '',
      auth_scope: config.auth?.scope || '',
      auth_access_token: config.auth?.access_token || '',
      auth_refresh_token: config.auth?.refresh_token || '',
      enabled: row?.enabled ?? true,
      require_user_credentials: Boolean(config.require_user_credentials),
      allow_adhoc_http: Boolean(config.allow_adhoc_http),
      probe_mode: normalizeFormProbeMode(config.probe_mode),
    });
  }

  async function save() {
    await persist({ close: true, notify: true });
  }

  function applyValidatePreview(result: McpServerValidateResult) {
    const details = result.details ?? {};
    const toolNames = Array.isArray(details.tool_names)
      ? details.tool_names.filter((x): x is string => typeof x === 'string')
      : [];
    const toolCount = typeof details.tool_count === 'number' ? details.tool_count : undefined;
    const msg = result.message || (result.ok ? 'OK' : result.status);
    const diagKey = result.ok ? '' : diagnoseMcpErrorKey(msg);
    validatePreview.value = {
      ok: result.ok,
      message: msg,
      toolNames,
      toolCount,
      hint: diagKey ? workflowI18n.global.t(diagKey) : '',
    };
  }

  async function runValidate() {
    validating.value = true;
    serverError.value = '';
    validatePreview.value = null;
    try {
      const payload = buildPayload();
      const result = await mcpStore.validate(payload.enabled ?? true, payload.config_json ?? '{}', props.row?.id);
      applyValidatePreview(result);
      $q.notify({
        type: result.ok ? 'positive' : 'warning',
        message: result.message || (result.ok ? 'OK' : result.status),
      });
    } catch (err) {
      serverError.value = err instanceof Error ? err.message : workflowI18n.global.t('domains.mcpForm.validate');
      const diagKey = diagnoseMcpErrorKey(serverError.value);
      validatePreview.value = {
        ok: false,
        message: serverError.value,
        toolNames: [],
        hint: diagKey ? workflowI18n.global.t(diagKey) : '',
      };
      $q.notify({ type: 'negative', message: serverError.value });
    } finally {
      validating.value = false;
    }
  }

  async function saveAndTest() {
    testing.value = true;
    try {
      // emitSaved:false —— 本路径只发 tested 一次：页面据此在「测试完成后」
      // 单次刷新列表（健康列才是新值）；若同时发 saved 会双次拉取列表。
      const saved = await persist({ close: false, notify: false, emitSaved: false });
      const result = await mcpStore.test(saved.id);
      emit('tested');
      emit('update:modelValue', false);
      $q.notify(mcpTestNotify(result));
    } catch (err) {
      serverError.value = err instanceof Error ? err.message : '测试连接失败';
      $q.notify({ type: 'negative', message: serverError.value });
    } finally {
      testing.value = false;
    }
  }

  async function persist(options: { close: boolean; notify: boolean; emitSaved?: boolean }) {
    serverError.value = '';
    saving.value = true;
    try {
      const payload = buildPayload();
      const saved = props.row ? await mcpStore.editServer(props.row.id, payload) : await mcpStore.addServer(payload);
      if (options.emitSaved !== false) emit('saved', saved);
      if (options.close) emit('update:modelValue', false);
      if (options.notify) $q.notify({ type: 'positive', message: 'MCP 服务器已保存' });
      return saved;
    } catch (err) {
      serverError.value = err instanceof Error ? err.message : '保存失败';
      $q.notify({ type: 'negative', message: serverError.value });
      throw err;
    } finally {
      saving.value = false;
    }
  }

  function buildPayload(): PlatformResourceInput {
    const existingMetadata = parseJSON<McpServerMetadata>(props.row?.metadata_json, {});
    const existingConfig = parseJSON<McpServerConfig>(props.row?.config_json, {});
    const config: McpServerConfig = {
      transport: form.transport,
      url: usesUrl.value ? form.url.trim() : '',
      command: usesUrl.value ? '' : form.command.trim(),
      args: usesUrl.value
        ? []
        : form.argsText
            .split(/\r?\n/)
            .map((item) => item.trim())
            .filter(Boolean),
      headers: usesUrl.value ? pairsToRecord(form.headers) : {},
      env: pairsToRecord(form.env),
      tool_prefix: form.tool_prefix.trim(),
      timeout_sec: Number(form.timeout_sec) || 60,
      session_reconnect_max: Number(form.session_reconnect_max) || 0,
      require_user_credentials: form.require_user_credentials,
      allow_adhoc_http: form.allow_adhoc_http,
      probe_mode: form.probe_mode || 'connectivity',
      ...(existingConfig.disabled_tools?.length ? { disabled_tools: existingConfig.disabled_tools } : {}),
    };
    if (form.auth_type) {
      const auth: McpServerConfig['auth'] = {
        type: form.auth_type,
        api_key: form.auth_api_key.trim(),
        header_name: form.auth_header_name.trim(),
        token_url: form.auth_token_url.trim(),
        client_id: form.auth_client_id.trim(),
        client_secret: form.auth_client_secret.trim(),
        scope: form.auth_scope.trim(),
        access_token: form.auth_access_token.trim(),
        refresh_token: form.auth_refresh_token.trim(),
      };
      if (isOAuthAuth.value ? auth.access_token || auth.client_id || auth.refresh_token : auth.api_key) {
        config.auth = auth;
      }
    }
    return {
      key: form.name.trim(),
      name: form.display_name.trim() || form.name.trim(),
      description: form.description.trim(),
      enabled: form.enabled,
      status: props.row?.status || 'active',
      sort_order: props.row?.sort_order || 0,
      config_json: JSON.stringify(config),
      metadata_json: JSON.stringify(existingMetadata),
    };
  }

  function addPair(field: 'headers' | 'env') {
    form[field].push({ key: '', value: '' });
  }

  function removePair(field: 'headers' | 'env', index: number) {
    form[field].splice(index, 1);
  }

  return {
    form,
    saving,
    testing,
    validating,
    serverError,
    validatePreview,
    usesUrl,
    canSave,
    isOAuthAuth,
    transportOptions,
    authTypeOptions,
    probeModeOptions,
    save,
    runValidate,
    saveAndTest,
    addPair,
    removePair,
    markKeyEdited,
    applyQuickInput,
    slugRule,
    urlRule,
    commandRule,
    isSensitiveKey,
  };
}
