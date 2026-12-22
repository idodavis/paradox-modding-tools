<script setup lang="ts">
import { defineShortcuts } from "@nuxt/ui/composables";
import { Browser } from "@wailsio/runtime";
import { onScopeDispose, ref, shallowRef, useTemplateRef, watch } from "vue";

import { findText } from "@/lib/find";

import FindBox from "./FindBox.vue";

const { hasFindButton = false } = defineProps<{
  /** Whether a button at the article's top right opens the find, as Ctrl F does without one. */
  hasFindButton?: boolean;
}>();

const emit = defineEmits<{
  /** The user followed a link whose data-opens names something of the app, which it carries. */
  open: [opened: string];
}>();

defineSlots<{
  /** What is read: an article's HTML, or elements written as an article's are. */
  default: () => unknown;
}>();

const article = useTemplateRef("article");

const isFinding = ref(false);
const sought = ref("");
const found = shallowRef<Range[]>([]);
const shownPosition = ref(0);

defineShortcuts({ ctrl_f: { usingInput: true, handler: () => (isFinding.value = true) } });

watch([sought, isFinding], () => {
  found.value = isFinding.value && article.value ? findText(article.value, sought.value) : [];
  shownPosition.value = 0;
});

// What is found is lit by the browser's own highlights, which article.css colors, so the article's
// elements stay as they are.
watch([found, shownPosition], () => {
  const shown = found.value.at(shownPosition.value);

  CSS.highlights.set("found", new Highlight(...found.value));
  CSS.highlights.set("found-shown", new Highlight(...(shown ? [shown] : [])));
  shown?.startContainer.parentElement?.scrollIntoView({ block: "center" });
});

onScopeDispose(() => {
  CSS.highlights.delete("found");
  CSS.highlights.delete("found-shown");
});

function step(by: number) {
  const count = found.value.length;
  if (count > 0) {
    shownPosition.value = (shownPosition.value + by + count) % count;
  }
}

// A link to something of the app is its user's to open, one to a heading scrolls to it, and any
// other opens in the system's browser.
function openLink(event: MouseEvent) {
  const link = event.target instanceof Element ? event.target.closest("a") : null;
  const address = link?.getAttribute("href");
  if (!link || !address) {
    return;
  }

  event.preventDefault();
  if (link.dataset.opens) {
    emit("open", link.dataset.opens);
  } else if (address.startsWith("#")) {
    document.getElementById(address.slice(1))?.scrollIntoView();
  } else {
    void Browser.OpenURL(address);
  }
}
</script>

<template>
  <div class="relative min-h-0">
    <FindBox
      v-if="isFinding"
      v-model="sought"
      class="absolute top-2 right-4 z-10"
      :count="found.length"
      :shown-position="shownPosition"
      @close="isFinding = false"
      @step="step"
    />
    <UButton
      v-else-if="hasFindButton"
      aria-label="Find"
      class="absolute top-2 right-4 z-10"
      icon="i-lucide-search"
      size="sm"
      square
      @click="isFinding = true"
    />
    <div ref="article" class="h-full overflow-y-auto px-5 py-4" @click="openLink">
      <div class="article">
        <slot />
      </div>
    </div>
  </div>
</template>
