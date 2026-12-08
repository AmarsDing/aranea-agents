import { Notify } from 'quasar';
import { i18n } from '../../i18n';

/**
 * C10（2026-12-08）：后端优雅关闭（WS `server_shutdown`）时的统一非阻断提示。
 *
 * 心跳通道与聊天流都会收到 server_shutdown；两边共用这一条提示（单例），
 * 不再清草稿、不置空用户、不跳登录页——重启并不会让登录失效，交给既有的
 * WS 重连 + 重连后 REST 对齐恢复。只有鉴权真的失败（401 / 会话校验无用户）
 * 才由 axios 401 拦截器或心跳的会话校验跳登录页。
 */
let dismissNotice: (() => void) | null = null;

export function showServerRestartingNotice(): void {
  if (dismissNotice) return;
  const dismiss = Notify.create({
    type: 'info',
    message: i18n.global.t('heartbeat.serverRestartingReconnect'),
    timeout: 0,
    group: false,
    // 非阻断：用户可随手关掉；重连成功时也会自动收起。
    actions: [
      {
        icon: 'close',
        color: 'white',
        round: true,
        'aria-label': i18n.global.t('common.close'),
        handler: () => {
          dismissNotice = null;
        },
      },
    ],
  }) as unknown;
  dismissNotice = typeof dismiss === 'function' ? (dismiss as () => void) : () => {};
}

export function dismissServerRestartingNotice(): void {
  const dismiss = dismissNotice;
  dismissNotice = null;
  dismiss?.();
}

export function isServerRestartingNoticeShown(): boolean {
  return dismissNotice !== null;
}
