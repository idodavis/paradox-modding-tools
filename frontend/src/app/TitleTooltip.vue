<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { ref, shallowRef } from "vue";

const DELAY = 500;

const text = ref("");
const titled = shallowRef<Element>();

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
  titled.value = element;
  element.removeAttribute("title");
  element.setAttribute("data-title", title);
  timer = window.setTimeout(() => (text.value = title), DELAY);
}

function leave() {
  window.clearTimeout(timer);
  text.value = "";

  const title = titled.value?.getAttribute("data-title");
  if (titled.value && title && !titled.value.hasAttribute("title")) {
    titled.value.setAttribute("title", title);
  }
  titled.value?.removeAttribute("data-title");
  titled.value = undefined;
}

useEventListener(document, "pointerover", rest);
useEventListener(document, ["pointerout", "pointerdown", "keydown"], leave);
</script>

<template>
  <UTooltip :open="text !== ''" :reference="titled" :text="text" />
</template>
