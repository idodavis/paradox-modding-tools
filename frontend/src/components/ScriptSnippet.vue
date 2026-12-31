<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef } from "vue";
import { useQuery } from "@pinia/colada";
import { escape } from "es-toolkit";
import { editor } from "monaco-editor/editor/editor.api";

import { nameOf } from "@/lib/file";
import { findLanguage } from "@/lib/language";
import { onGrammarLoaded, paintText } from "@/lib/syntax";
import { textColorsQuery, useLegend } from "@/queries/editor";
import { useSettingsStore } from "@/stores/settings";
import { Format } from "@internal/engine/game/models";

const {
  text,
  path = "",
  format = Format.FormatScript,
  line = 0,
  focus = undefined,
  inline = false,
} = defineProps<{
  text: string;
  /**
   * The file the text is from, which Go reads it as. Without it, the text is
   * read by its format alone.
   */
  path?: string;
  /** The format of a text from no file. One of localization is read as that. */
  format?: Format;
  /**
   * The file line the text begins at, from 1. Without it, no line numbers
   * show.
   */
  line?: number;
  /** The first and last file lines to highlight. */
  focus?: [number, number];
  /**
   * Whether it shows as a piece of a line, in the line's text size, with no
   * gutter, band or padding.
   */
  inline?: boolean;
}>();

const settings = useSettingsStore();
// Monaco rounds the height of a line to whole pixels.
const lineHeight = computed(() => {
  const { fontSize, lineHeight: factor } = settings.codeFont();

  return Math.round(fontSize * factor);
});
const style = computed(() => {
  const { fontFamily, fontSize, padding } = settings.codeFont();

  return {
    fontFamily,
    fontSize: `${fontSize}px`,
    lineHeight: `${lineHeight.value}px`,
    paddingTop: `${padding.top}px`,
  };
});
// Trailing line breaks are dropped, since they would draw as an empty line.
const source = computed(() => text.replace(/[\r\n]+$/, "").split(/\r\n|\r|\n/));
// The indent every line shares is not drawn, so nested code starts at the
// left. Go gets the lines with it, to match them with the file.
const indent = computed(() => {
  const indents = source.value
    .filter((row) => row.trim())
    .map((row) => /^[\t ]*/.exec(row)?.[0] ?? "");
  const shared = indents.reduce((common, own) => {
    let end = 0;
    while (end < common.length && common[end] === own[end]) end++;

    return common.slice(0, end);
  }, indents[0] ?? "");

  return shared.length;
});
const lineNumbers = computed(() => (line ? source.value.map((_text, index) => line + index) : []));
const gutter = computed(() => ({
  width: `${Math.max(settings.codeFont().lineNumbersMinChars, String(lineNumbers.value.at(-1)).length)}ch`,
  marginInlineEnd: `${editor.EditorOptions.lineDecorationsWidth.defaultValue}px`,
}));
const band = computed(() => {
  const numbers = lineNumbers.value;
  if (!focus || !numbers.length) return undefined;
  const first = Math.max(focus[0], numbers[0] ?? 0);
  const last = Math.min(focus[1], numbers.at(-1) ?? 0);
  if (first > last) return undefined;

  return {
    top: `calc(${style.value.paddingTop} + ${(first - line) * lineHeight.value}px)`,
    height: `${(last - first + 1) * lineHeight.value}px`,
  };
});

const { data: legend, status: legendStatus } = useLegend();
const { data: colors, status } = useQuery(() =>
  textColorsQuery({ path, format, text: source.value.join("\n"), line }),
);
// The text is drawn once, in its colors. Until Go answers it keeps its size
// and shows nothing, and a text drawn before is drawn again at once. With no
// workspace open Go gives no colors and the text is drawn plain.
const isPending = computed(() => status.value === "pending" || legendStatus.value === "pending");
const language = computed(() =>
  findLanguage(colors.value && { name: nameOf(path), language: colors.value.language }),
);
/** How many times the language's grammar was loaded since the snippet stands. */
const loads = shallowRef(0);
const grammarLoaded = onGrammarLoaded((languages) => {
  if (languages.includes(language.value)) loads.value++;
});
onBeforeUnmount(() => grammarLoaded.dispose());
const html = computed(() => {
  // Monaco's classes are the theme's, and a text is drawn again in a grammar that has just come.
  void [settings.theme(), loads.value];
  if (!legend.value || !colors.value)
    return escape(source.value.map((row) => row.slice(indent.value)).join("\n"));

  return paintText(source.value.join("\n"), indent.value, language.value, {
    legend: legend.value,
    tokens: colors.value.tokens,
  });
});
</script>

<!-- eslint-disable vue/no-v-html -- the text in it is escaped -->
<template>
  <span
    v-if="inline"
    class="whitespace-pre-wrap"
    :class="{ invisible: isPending }"
    :style="{ fontFamily: style.fontFamily }"
    v-html="html"
  />
  <div v-else class="relative flex bg-(--bg-0) text-(--fg-1)" :style="style">
    <div
      v-if="band"
      class="pointer-events-none absolute inset-x-0 bg-(--bg-3) shadow-[inset_2px_0_0_var(--accent)]"
      :style="band"
    />
    <div
      v-if="lineNumbers.length"
      class="relative box-content shrink-0 ps-3 text-right text-(--fg-3) tabular-nums select-none"
      :style="gutter"
    >
      <div v-for="number in lineNumbers" :key="number">{{ number }}</div>
    </div>
    <div
      class="relative min-w-0 flex-1 overflow-x-auto whitespace-pre"
      :class="{ invisible: isPending }"
      v-html="html"
    />
  </div>
</template>
