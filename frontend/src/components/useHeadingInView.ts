import { useEventListener } from "@vueuse/core";
import { shallowRef, watch, type ShallowRef } from "vue";

/** Follows which heading of a page that scrolls is in view, by its position, or -1 for none yet. */
export function useHeadingInView(
  page: Readonly<ShallowRef<HTMLElement | null>>,
  listHeadings: () => HTMLElement[],
) {
  const inView = shallowRef(-1);
  useEventListener(page, "scroll", mark, { passive: true });
  watch([page, listHeadings], mark, { flush: "post" });

  function mark(): void {
    if (!page.value) return;
    const { scrollTop, scrollHeight, clientHeight } = page.value;
    // The last headings never reach the top. So over the last screen the line that marks a heading
    // goes down to the end of the page, no faster than the page scrolls.
    const lastScreen = Math.max(0, scrollTop + 2 * clientHeight - scrollHeight);
    const line = page.value.getBoundingClientRect().top + 48 + Math.min(scrollTop, lastScreen);
    inView.value = listHeadings().findLastIndex(
      (heading) => heading.getBoundingClientRect().top <= line,
    );
  }

  function goTo(index: number): void {
    listHeadings()[index]?.scrollIntoView();
    // The scroll may mark another heading first, where the page is too short to bring this one up.
    requestAnimationFrame(() => (inView.value = index));
  }

  return { inView, goTo };
}
