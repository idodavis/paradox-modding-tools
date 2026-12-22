<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { ref, shallowRef } from "vue";

const DELAY = 500;

const text = ref("");
const titled = shallowRef<Element>();

let timer = 0;
// An element pressed shows its tooltip again only once the pointer has left it.
let pressed: Element | undefined;

// The title is taken off its element while the pointer rests there, so that the system draws no
// tooltip of its own, and put back as the pointer leaves.
function rest(event: PointerEvent) {
  const element = event.target instanceof Element ? event.target.closest("[title]") : null;
  const title = element?.getAttribute("title");
  if (!element || !title || element === pressed) {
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

function press() {
  pressed = titled.value;
  leave();
}

function pass(event: PointerEvent) {
  const isStillIn = event.relatedTarget instanceof Node && pressed?.contains(event.relatedTarget);
  if (!isStillIn) {
    pressed = undefined;
  }
  leave();
}

useEventListener(document, "pointerover", rest);
useEventListener(document, "pointerout", pass);
useEventListener(document, "pointerdown", press);
useEventListener(document, "keydown", leave);
</script>

<template>
  <UTooltip :open="text !== ''" :reference="titled" :text="text" />
</template>
