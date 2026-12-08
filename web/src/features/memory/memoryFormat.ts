// 记忆页的时间与数字格式（浏览器本地时区，与全站其他页面一致）。纯函数。

function toDate(value: string | number | undefined | null): Date | null {
  if (value === undefined || value === null || value === '') return null;
  const d = typeof value === 'number' ? new Date(value) : new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

const pad = (n: number) => String(n).padStart(2, '0');

function sameDay(a: Date, b: Date): boolean {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

/** 今天的显示「HH:mm」，其他天「MM-DD HH:mm」。 */
export function formatWhen(value: string | number | undefined | null, now = new Date()): string {
  const d = toDate(value);
  if (!d) return '—';
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return sameDay(d, now) ? hm : `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}`;
}

/** 「MM-DD」，跨年时「YYYY-MM-DD」。 */
export function formatDay(value: string | number | undefined | null, now = new Date()): string {
  const d = toDate(value);
  if (!d) return '—';
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  return d.getFullYear() === now.getFullYear() ? md : `${d.getFullYear()}-${md}`;
}

/** 完整日期「YYYY-MM-DD」。 */
export function formatFullDay(value: string | number | undefined | null): string {
  const d = toDate(value);
  return d ? `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}` : '—';
}

export function isToday(value: string | number | undefined | null, now = new Date()): boolean {
  const d = toDate(value);
  return !!d && sameDay(d, now);
}

/** 置信度、分数：两位小数。 */
export function formatScore(value: number | undefined | null): string {
  return (Number(value) || 0).toFixed(2);
}

/** 千分位整数。 */
export function formatCount(value: number | undefined | null): string {
  return (Number(value) || 0).toLocaleString('en-US');
}
