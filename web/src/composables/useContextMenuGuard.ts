/**
 * Context menu helper: checks whether a right-click event should fall back
 * to the browser's native menu (text inputs, textareas, contenteditable, or
 * active text selection). Per AGENTS.md §6 #18.
 */
export function shouldAllowNativeContextMenu(event: MouseEvent): boolean {
  const target = event.target as HTMLElement | null;
  if (target?.closest('input, textarea, [contenteditable="true"]')) {
    return true;
  }
  const selection = window.getSelection?.()?.toString().trim();
  return Boolean(selection);
}
