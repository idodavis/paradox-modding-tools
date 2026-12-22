<script setup lang="ts">
import type { EditorToolbarItem } from "@nuxt/ui";
import { ref, watch } from "vue";

import { useOpenModel } from "./useOpenModel";

const { path } = defineProps<{
  /** The Markdown file it shows. Another file is another component. */
  path: string;
}>();

const emit = defineEmits<{
  /** The user changed the text. */
  edit: [];
}>();

const TOOLBAR_ITEMS: EditorToolbarItem[][] = [
  [
    { kind: "heading", level: 1, icon: "i-lucide-heading-1", tooltip: { text: "Heading 1" } },
    { kind: "heading", level: 2, icon: "i-lucide-heading-2", tooltip: { text: "Heading 2" } },
    { kind: "heading", level: 3, icon: "i-lucide-heading-3", tooltip: { text: "Heading 3" } },
  ],
  [
    { kind: "mark", mark: "bold", icon: "i-lucide-bold", tooltip: { text: "Bold" } },
    { kind: "mark", mark: "italic", icon: "i-lucide-italic", tooltip: { text: "Italic" } },
    {
      kind: "mark",
      mark: "strike",
      icon: "i-lucide-strikethrough",
      tooltip: { text: "Struck through" },
    },
    { kind: "mark", mark: "code", icon: "i-lucide-code", tooltip: { text: "Code" } },
    { kind: "link", icon: "i-lucide-link", tooltip: { text: "Link" } },
  ],
  [
    { kind: "bulletList", icon: "i-lucide-list", tooltip: { text: "List" } },
    { kind: "orderedList", icon: "i-lucide-list-ordered", tooltip: { text: "Numbered list" } },
    { kind: "blockquote", icon: "i-lucide-text-quote", tooltip: { text: "Quote" } },
    { kind: "codeBlock", icon: "i-lucide-square-code", tooltip: { text: "Block of code" } },
    { kind: "horizontalRule", icon: "i-lucide-minus", tooltip: { text: "Line across" } },
  ],
];

// The editor's own look of links and lists outweighs the article's, so it is given again here.
const ARTICLE_CLASSES = [
  "article px-5 py-4 sm:px-5",
  "[&_a]:font-normal [&_a]:text-secondary [&_a]:hover:border-secondary",
  "[&_:is(ul,ol)]:ps-5 [&_li]:ps-0.5 [&_ul]:marker:text-muted",
];

// The text is the file's model's, the one its editor types in, so that the two views, an unsaved
// text and a change on disk are one text.
const { model } = useOpenModel(path);
const markdown = ref("");

watch(
  model,
  (opened, _, onCleanup) => {
    if (opened === undefined) {
      return;
    }

    markdown.value = opened.getValue();

    const listener = opened.onDidChangeContent(() => (markdown.value = opened.getValue()));

    onCleanup(() => listener.dispose());
  },
  { immediate: true },
);

function write(text: string) {
  const opened = model.value;
  if (opened !== undefined && text !== opened.getValue()) {
    opened.pushEditOperations([], [{ range: opened.getFullModelRange(), text }], () => null);
    emit("edit");
  }
}
</script>

<template>
  <UEditor
    v-slot="{ editor }"
    class="flex h-full min-h-0 flex-col bg-default"
    content-type="markdown"
    :model-value="markdown"
    :ui="{ content: 'min-h-0 flex-1 overflow-y-auto', base: ARTICLE_CLASSES }"
    @update:model-value="write"
  >
    <UEditorToolbar
      class="shrink-0 border-b border-default px-2 py-1"
      :editor="editor"
      :items="TOOLBAR_ITEMS"
    />
  </UEditor>
</template>
