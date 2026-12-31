<script setup lang="ts">
import type { Node } from "@tiptap/pm/model";
import { editor as monaco } from "monaco-editor/editor/editor.api";
import { computed, onBeforeUnmount, shallowRef, useTemplateRef, watch } from "vue";

import RichEditor from "@/components/RichEditor.vue";

import { applyEdits, type Model } from "./editor/models";
import { editBlocks, joinBlocks, readBlocks, type MarkdownFile } from "./markdownBlocks";

const { model } = defineProps<{ model: Model }>();

const toolbar = useTemplateRef<HTMLElement>("toolbar");
const rich = useTemplateRef("rich");
const editor = computed(() => rich.value?.editor);
const opened = shallowRef(readBlocks(readText()));
const openings = shallowRef(0);
// The file after each edit here, by the rich text's document, so that an undo gives back the file as it was.
let versions: { document: Node; file: MarkdownFile }[] = [];
watch(editor, (made) => {
  if (made) versions = [{ document: made.state.doc, file: opened.value.file }];
});

// What changes the file elsewhere opens it again, with nothing here to undo.
const listener = model.model.onDidChangeContent(() => {
  const file = versions.at(-1)?.file ?? opened.value.file;
  if (readText() === joinBlocks(file)) return;
  versions = [];
  opened.value = readBlocks(readText());
  openings.value++;
});
onBeforeUnmount(() => listener.dispose());

function readText(): string {
  return model.model.getValue(monaco.EndOfLinePreference.LF);
}

/** Puts what was typed in the file as one edit. */
function write(): void {
  const document = editor.value?.state.doc;
  const last = versions.at(-1);
  if (!document || !last) return;
  const file =
    versions.findLast((version) => version.document.eq(document))?.file ??
    editBlocks(last.file, last.document.children, document.children);
  versions.push({ document, file });
  const text = joinBlocks(file);
  if (text !== readText()) applyEdits(model, [{ range: model.model.getFullModelRange(), text }]);
}
</script>

<template>
  <div
    v-if="!model.place.readOnly"
    ref="toolbar"
    class="flex h-9 shrink-0 items-center border-b border-default bg-elevated px-2"
  />
  <RichEditor
    :key="openings"
    ref="rich"
    :model-value="opened.content"
    content-type="json"
    :editable="!model.place.readOnly"
    :toolbar="toolbar"
    class="flex min-h-0 flex-1 flex-col"
    :ui="{
      content:
        'min-h-0 grow overflow-auto bg-(--bg-0) px-6 py-4 [&_ul[data-type=taskList]]:list-none [&_ul[data-type=taskList]]:ps-0 [&_ul[data-type=taskList]>li]:flex [&_ul[data-type=taskList]>li]:gap-2',
    }"
    @update:model-value="write"
  />
</template>
