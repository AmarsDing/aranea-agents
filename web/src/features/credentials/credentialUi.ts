import type { CapTone } from '../../components/capability/capTypes';
import type { CredentialFormModel, CredentialRow, CredentialSecretKind } from './types';

export type CredentialDiffField = 'name' | 'url' | 'username' | 'sensitivity' | 'note';

export type CredentialDiffSummary = {
  changedFields: CredentialDiffField[];
  willRotate: boolean;
  dirty: boolean;
};

export type BitwardenPreview =
  | { state: 'empty' }
  | { state: 'invalid' }
  | {
      state: 'ready';
      totalItems: number;
      loginCount: number;
      sampleSites: string[];
      extraSiteCount: number;
    };

/** 按密钥类型返回语义图标，区分密码 / API 令牌 / Cookie */
export function secretKindIcon(kind: CredentialSecretKind): string {
  switch (kind) {
    case 'token':
      return 'vpn_key';
    case 'cookie':
      return 'cookie';
    default:
      return 'password';
  }
}

/** 执行审计裁决语义色 */
export function credentialVerdictTone(verdict: string): CapTone {
  if (verdict === 'allowed') return 'ok';
  if (verdict === 'failed') return 'watch';
  return 'alert';
}

/** 规范化站点输入：从完整 URL 或带路径文本中提取规范化主机名 */
export function normalizeSiteInput(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return '';
  try {
    const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(trimmed) ? trimmed : `https://${trimmed}`;
    const parsed = new URL(withScheme);
    return parsed.hostname.toLowerCase();
  } catch {
    return trimmed
      .replace(/^[a-z][a-z0-9+.-]*:\/\//i, '')
      .split(/[/?#]/)[0]
      .trim()
      .toLowerCase();
  }
}

/** 仅放行 http / https 外链，避免 javascript: 等危险协议 */
export function isSafeHttpUrl(raw: string | null | undefined): boolean {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return false;
  try {
    const parsed = new URL(trimmed);
    return parsed.protocol === 'https:' || parsed.protocol === 'http:';
  } catch {
    return false;
  }
}

/** 完整本地时间（tooltip 用）：YYYY-MM-DD HH:mm:ss */
export function formatFullCredentialTime(value: string | null | undefined): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** 计算编辑态相对原始凭据的字段变更，用于变更摘要与未保存离开拦截 */
export function computeCredentialDiff(
  original: CredentialRow | null,
  form: CredentialFormModel,
): CredentialDiffSummary {
  if (!original) {
    const dirty = Boolean(
      form.name.trim() ||
      form.site.trim() ||
      form.url.trim() ||
      form.username.trim() ||
      form.note.trim() ||
      form.secret.trim() ||
      form.sensitivity !== '' ||
      form.secret_kind !== 'password',
    );
    return {
      changedFields: [],
      willRotate: Boolean(form.secret.trim()),
      dirty,
    };
  }

  const changedFields: CredentialDiffField[] = [];
  if (form.name.trim() !== original.name) changedFields.push('name');
  if (form.url.trim() !== original.url) changedFields.push('url');
  if (form.username.trim() !== original.username) changedFields.push('username');
  if ((form.sensitivity || original.sensitivity) !== original.sensitivity) changedFields.push('sensitivity');
  if (form.note.trim() !== original.note) changedFields.push('note');
  const willRotate = Boolean(form.secret.trim());
  return {
    changedFields,
    willRotate,
    dirty: changedFields.length > 0 || willRotate,
  };
}

/** 纯前端安全预解析 Bitwarden JSON：仅统计 login 数量与站点样本，绝不接触/记录任何密文 */
export function parseBitwardenPreview(rawJson: string): BitwardenPreview {
  const trimmed = rawJson.trim();
  if (!trimmed) return { state: 'empty' };
  try {
    const parsed = JSON.parse(trimmed) as { items?: unknown };
    if (!parsed || typeof parsed !== 'object' || !Array.isArray(parsed.items)) {
      return { state: 'invalid' };
    }
    const items = parsed.items;
    let loginCount = 0;
    const siteSet = new Set<string>();
    for (const item of items) {
      if (!item || typeof item !== 'object') continue;
      const rec = item as {
        type?: unknown;
        login?: { uris?: Array<{ uri?: unknown }> };
      };
      if (rec.type !== 1) continue;
      loginCount += 1;
      const uris = rec.login?.uris;
      if (Array.isArray(uris)) {
        for (const u of uris) {
          if (typeof u?.uri === 'string' && u.uri.trim()) {
            const host = normalizeSiteInput(u.uri);
            if (host) {
              siteSet.add(host);
              break;
            }
          }
        }
      }
    }
    const allSites = Array.from(siteSet);
    const sampleSites = allSites.slice(0, 4);
    return {
      state: 'ready',
      totalItems: items.length,
      loginCount,
      sampleSites,
      extraSiteCount: Math.max(0, allSites.length - sampleSites.length),
    };
  } catch {
    return { state: 'invalid' };
  }
}
