export function scrollStreamingContentIntoView(container: HTMLElement, compacting: boolean): void {
  if (!compacting) {
    container.scrollTop = container.scrollHeight;
    return;
  }
  const preview = container.querySelector<HTMLElement>('[data-message-id="compact-stream"]');
  if (!preview) return;
  const viewport = container.getBoundingClientRect();
  const card = preview.getBoundingClientRect();
  const padding = 16;
  if (card.bottom > viewport.bottom) {
    container.scrollTop += card.bottom - viewport.bottom + padding;
  } else if (card.top < viewport.top && card.bottom - card.top + padding * 2 <= viewport.bottom - viewport.top) {
    // A tall preview cannot fit both edges. Keep its live end visible instead of alternating edges.
    container.scrollTop += card.top - viewport.top - padding;
  }
}
