<script setup lang="ts">
import { useMutationObserver, useResizeObserver, useThrottleFn } from "@vueuse/core";
import { Browser, Clipboard, Stream } from "@wailsio/runtime";
import { FitAddon } from "@xterm/addon-fit";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { Terminal } from "@xterm/xterm";
import type { ITheme } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from "vue";

import { useSettings, makeCodeFontFamily } from "@/app/useSettings";
import FindBox from "@/components/FindBox.vue";
import { readQuery } from "@/lib/query";
import { SHELL_STREAM, shellLinksQuery } from "@/queries/terminal";
import type { Site } from "@internal/document";
import { SettingKey } from "@services/app";
import type { Shell } from "@services/terminal";

const { shell } = defineProps<{ shell: Shell }>();

const emit = defineEmits<{
  /** The user picks a file that the shell's output names. */
  open: [site: Site];
}>();

const { readSetting } = useSettings();
const host = useTemplateRef("host");
const terminal = new Terminal({
  // The widths of Unicode 11 are a proposed part of xterm.
  allowProposedApi: true,
  // The cursor stays a block after the prompt while the focus is elsewhere.
  cursorInactiveStyle: "block",
  minimumContrastRatio: 4.5,
  windowsPty:
    shell.consoleBuild > 0 ? { backend: "conpty", buildNumber: shell.consoleBuild } : undefined,
});
const fit = new FitAddon();

terminal.loadAddon(fit);
terminal.loadAddon(new Unicode11Addon());
terminal.unicode.activeVersion = "11";
terminal.loadAddon(new WebLinksAddon((_mouseEvent, address) => void Browser.OpenURL(address)));

// Its colors are the theme's and its font the code font at the panels' text size, which the frame
// puts on the frontend's root.
const THEME_VARIABLES: [Exclude<keyof ITheme, "extendedAnsi">, string][] = [
  ["background", "--bg-0"],
  ["foreground", "--ui-text"],
  ["cursor", "--ui-text"],
  ["selectionBackground", "--ui-primary"],
  ["selectionForeground", "--ui-bg"],
  ["black", "--ansi-black"],
  ["red", "--ansi-red"],
  ["green", "--ansi-green"],
  ["yellow", "--ansi-yellow"],
  ["blue", "--ansi-blue"],
  ["magenta", "--ansi-magenta"],
  ["cyan", "--ansi-cyan"],
  ["white", "--ansi-white"],
  ["brightBlack", "--ansi-bright-black"],
  ["brightRed", "--ansi-bright-red"],
  ["brightGreen", "--ansi-bright-green"],
  ["brightYellow", "--ansi-bright-yellow"],
  ["brightBlue", "--ansi-bright-blue"],
  ["brightMagenta", "--ansi-bright-magenta"],
  ["brightCyan", "--ansi-bright-cyan"],
  ["brightWhite", "--ansi-bright-white"],
];
const fontFamily = computed(() => makeCodeFontFamily(readSetting<string>(SettingKey.FontSetting)));

function applyThemeAndFont() {
  const style = getComputedStyle(document.documentElement);
  const theme: ITheme = {};
  for (const [color, variable] of THEME_VARIABLES) {
    theme[color] = style.getPropertyValue(variable).trim();
  }

  terminal.options.theme = theme;
  terminal.options.fontFamily = fontFamily.value;
  terminal.options.fontSize =
    parseFloat(style.getPropertyValue("--panel-text-size")) * parseFloat(style.fontSize);
  fit.fit();
}

applyThemeAndFont();
watch(fontFamily, applyThemeAndFont);
useMutationObserver(document.documentElement, applyThemeAndFont, {
  attributes: true,
  attributeFilter: ["data-theme", "data-contrast", "style"],
});
useResizeObserver(host, () => fit.fit());

// Go sends what the shell kept and then what it writes, and waits while too little of it is drawn.
const socket = Stream(SHELL_STREAM);
const drawnCount = ref(0);
const countDrawn = useThrottleFn(() => drawnCount.value++, 200, true);

/** What the terminal tells the shell: the keys typed, its new size, or how much it has drawn. */
interface ShellInput {
  typed?: string;
  columns?: number;
  rows?: number;
  drawn?: number;
}

function send(input: ShellInput) {
  if (socket.readyState === socket.OPEN) {
    socket.send(JSON.stringify(input));
  }
}

socket.binaryType = "arraybuffer";
socket.onopen = () =>
  socket.send(JSON.stringify({ shellId: shell.id, columns: terminal.cols, rows: terminal.rows }));
socket.onmessage = (messageEvent: MessageEvent<ArrayBuffer>) => {
  const output = new Uint8Array(messageEvent.data);

  terminal.write(output, () => {
    send({ drawn: output.byteLength });
    void countDrawn();
  });
};
terminal.onData((typed) => send({ typed }));
terminal.onResize(({ cols, rows }) => send({ columns: cols, rows }));

onMounted(() => {
  if (host.value !== null) {
    terminal.open(host.value);
    fit.fit();
    terminal.focus();
  }
});
onBeforeUnmount(() => {
  socket.close();
  terminal.dispose();
});

/** Where the sought text stands in the shell's lines, both counted from 0. */
interface Match {
  line: number;
  column: number;
}

// The find box finds text in the shell's lines, which are read again as output arrives.
const isFinding = ref(false);
const sought = ref("");
const foundPosition = ref(0);
const found = computed(() => {
  const wanted = sought.value.toLowerCase();
  if (!isFinding.value || wanted === "" || drawnCount.value < 0) {
    return [];
  }

  const buffer = terminal.buffer.active;
  const matches: Match[] = [];
  for (let line = 0; line < buffer.length; line++) {
    const text = buffer.getLine(line)?.translateToString(true).toLowerCase() ?? "";
    for (
      let column = text.indexOf(wanted);
      column >= 0;
      column = text.indexOf(wanted, column + wanted.length)
    ) {
      matches.push({ line, column });
    }
  }

  return matches;
});

function showFound() {
  const match = found.value[foundPosition.value];
  if (match === undefined) {
    terminal.clearSelection();

    return;
  }

  terminal.select(match.column, match.line, sought.value.length);
  terminal.scrollToLine(match.line);
}

function stepFound(by: number) {
  const count = found.value.length;

  foundPosition.value = count === 0 ? 0 : (foundPosition.value + by + count) % count;
  showFound();
}

function closeFind() {
  isFinding.value = false;
  terminal.focus();
}

watch(sought, () => {
  foundPosition.value = 0;
  showFound();
});

// Shift Enter is a new line to an agent, and the keys of copy, paste and find are PMT's. Every
// other key goes to the shell.
terminal.attachCustomKeyEventHandler((keyEvent) => {
  const key = keyEvent.key.toLowerCase();
  const isDown = keyEvent.type === "keydown";

  if (keyEvent.shiftKey && key === "enter") {
    keyEvent.preventDefault();
    if (isDown) {
      send({ typed: "\u001b\r" });
    }

    return false;
  }
  if (keyEvent.ctrlKey && key === "c" && (keyEvent.shiftKey || terminal.hasSelection())) {
    keyEvent.preventDefault();
    if (isDown) {
      void Clipboard.SetText(terminal.getSelection());
    }

    return false;
  }
  if (keyEvent.ctrlKey && key === "f") {
    keyEvent.preventDefault();
    isFinding.value = true;

    return false;
  }

  // The frontend's own paste then reaches the terminal, which a key sent to the shell would not.
  return !(keyEvent.ctrlKey && key === "v");
});

// A file's name with a line number in the output is a link, which Go finds in a line's text.
terminal.registerLinkProvider({
  provideLinks(lineNumber, callback) {
    const line = terminal.buffer.active.getLine(lineNumber - 1)?.translateToString(true) ?? "";

    void readQuery(shellLinksQuery({ shellId: shell.id, line })).then((links = []) =>
      callback(
        links.map((link) => ({
          range: {
            start: { x: link.start + 1, y: lineNumber },
            end: { x: link.end, y: lineNumber },
          },
          text: line.slice(link.start, link.end),
          activate: () =>
            emit("open", {
              path: link.path,
              range: {
                startLineNumber: link.line,
                startColumn: link.column,
                endLineNumber: link.line,
                endColumn: link.column,
              },
            }),
        })),
      ),
    );
  },
});
</script>

<template>
  <div class="relative size-full min-h-0 min-w-0 bg-(--bg-0) ps-4 pt-4 pb-2">
    <div ref="host" class="size-full" />
    <FindBox
      v-if="isFinding"
      v-model="sought"
      class="absolute end-3 top-2 z-10"
      :count="found.length"
      :shown-position="foundPosition"
      @close="closeFind"
      @step="stepFound"
    />
  </div>
</template>
