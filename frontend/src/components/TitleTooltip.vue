<!--
  The tooltip of every element that carries a title, drawn in the app's own
  look in place of the one the system draws.
-->
<script setup lang="ts">
import { refDebounced, useEventListener } from "@vueuse/core";
import { computed, shallowRef } from "vue";

/** REST_MS is how long the pointer rests on an element before its tooltip opens. */
const REST_MS = 500;

const anchor = shallowRef<HTMLElement>();
const restedAnchor = refDebounced(anchor, REST_MS);
const isOpen = computed(() => !!anchor.value && restedAnchor.value === anchor.value);

/**
 * point makes the element under the pointer the tooltip's anchor. The system
 * draws any title it finds, so the text moves to the element's data, and stays
 * its label for a screen reader where it has no other.
 */
function point(event: PointerEvent) {
  const element =
    event.target instanceof Element
      ? event.target.closest<HTMLElement>("[title], [data-title]")
      : null;
  const title = element?.getAttribute("title");
  if (element && title != null) {
    element.dataset.title = title;
    element.removeAttribute("title");
    if (!element.ariaLabel && !element.textContent?.trim()) element.ariaLabel = title;
  }

  anchor.value = element ?? undefined;
}

function close() {
  anchor.value = undefined;
}

useEventListener(document, "pointerover", point);
useEventListener(document, ["pointerdown", "keydown", "wheel"], close);
</script>

<template>
  <UTooltip
    :open="isOpen"
    :reference="anchor"
    :text="anchor?.dataset.title"
    :ui="{ content: 'h-auto max-w-96', text: 'break-words whitespace-pre-line' }"
  />
</template>
