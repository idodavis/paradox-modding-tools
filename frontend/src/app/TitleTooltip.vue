<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { ref } from "vue";

const DELAY = 500;

const text = ref("");
const left = ref(0);
const top = ref(0);

let titled: Element | null = null;
let timer = 0;

// The title is taken off its element while the pointer rests there, so that the system draws no
// tooltip of its own, and put back as the pointer leaves.
function rest(event: PointerEvent) {
  const element = event.target instanceof Element ? event.target.closest("[title]") : null;
  const title = element?.getAttribute("title");
  if (!element || !title) {
    return;
  }

  leave();
  titled = element;
  element.removeAttribute("title");
  element.setAttribute("data-title", title);
  timer = window.setTimeout(() => {
    const box = element.getBoundingClientRect();

    text.value = title;
    left.value = box.left + box.width / 2;
    top.value = box.bottom + 6;
  }, DELAY);
}

function leave() {
  window.clearTimeout(timer);
  text.value = "";

  const title = titled?.getAttribute("data-title");
  if (titled && title && !titled.hasAttribute("title")) {
    titled.setAttribute("title", title);
  }
  titled?.removeAttribute("data-title");
  titled = null;
}

useEventListener(document, "pointerover", rest);
useEventListener(document, ["pointerout", "pointerdown", "keydown"], leave);
</script>

<template>
  <div
    v-if="text !== ''"
    class="pointer-events-none fixed z-100 max-w-80 -translate-x-1/2 rounded-sm bg-elevated px-2 py-1 text-12 text-highlighted shadow-(--shadow)"
    :style="{ left: `${left}px`, top: `${top}px` }"
  >
    {{ text }}
  </div>
</template>
