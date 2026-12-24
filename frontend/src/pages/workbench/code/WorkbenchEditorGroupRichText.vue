<script setup lang="ts">
import type { EditorToolbarItem } from "@nuxt/ui";
import { ref, useTemplateRef, watch } from "vue";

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

    const show = () => (markdown.value = opened.getValue().replaceAll("\r\n", "\n").trimEnd());
    const listener = opened.onDidChangeContent(show);

    show();
    onCleanup(() => listener.dispose());
  },
  { immediate: true },
);

// The editor writes the whole file as its own Markdown. A file it would write another way, as one
// with a table or a comment, is not shown: what it lacks would be missing with no word. This is
// judged before the editor takes the text,
// since taking it calls write. Text typed here is the editor's own Markdown already.
const editorBox = useTemplateRef("editorBox");
const isReadOnly = ref(false);

watch([() => editorBox.value?.editor, markdown], ([editor, text]) => {
  if (editor?.markdown === undefined) {
    return;
  }

  const { markdown: manager } = editor;

  isReadOnly.value =
    text !== editor.getMarkdown() && text !== manager.serialize(manager.parse(text)).trimEnd();
  editor.setEditable(!isReadOnly.value);
});

function write(text: string) {
  const opened = model.value;
  if (opened === undefined || isReadOnly.value) {
    return;
  }

  const written = opened.getValue().replaceAll("\r\n", "\n");
  const edited = text.trimEnd() + written.slice(written.trimEnd().length);
  if (edited !== written) {
    opened.pushEditOperations(
      [],
      [{ range: opened.getFullModelRange(), text: edited }],
      () => null,
    );
    // The editor is given back just what it wrote, or it would take the text again and lose an
    // empty last line.
    markdown.value = text;
    emit("edit");
  }
}
</script>

<template>
  <UEditor
    v-slot="{ editor }"
    ref="editorBox"
    class="flex h-full min-h-0 flex-col bg-default"
    content-type="markdown"
    :model-value="markdown"
    :ui="{
      content: isReadOnly ? 'hidden' : 'min-h-0 flex-1 overflow-y-auto',
      base: ARTICLE_CLASSES,
    }"
    @update:model-value="write"
  >
    <p v-if="isReadOnly" class="p-4 text-13 text-dimmed">
      Rich text would lose a part of this file, as a table or a comment. Edit it as Markdown.
    </p>
    <UEditorToolbar
      v-else
      class="shrink-0 border-b border-default px-2 py-1"
      :editor="editor"
      :items="TOOLBAR_ITEMS"
    />
  </UEditor>
</template>
