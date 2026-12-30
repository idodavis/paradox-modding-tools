<!--
  A Monaco editor over one Model, with the hover card, merge conflict links and
  a context menu. While an agent's edits to the file are under review it is the
  diff editor, with Keep and Undo over each change.
-->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from "vue";
import { useRouter } from "vue-router";
import { useMutation, useQuery } from "@pinia/colada";
import { useEventBus } from "@vueuse/core";
import { Clipboard } from "@wailsio/runtime";
import { editor, KeyCode, KeyMod, Range } from "monaco-editor/editor/editor.api";
import type { ContextMenuItem, PopoverProps } from "@nuxt/ui";

import {
  canCopyToMod,
  compareWithFile,
  compareWithGame,
  copyToMod,
  findCommand,
  findGameCopy,
  findKbds,
  findOverride,
  hideDisabled,
  overrideEntry,
} from "@/app/commands";
import { DIFF_OPTIONS } from "@/components/CompareView.vue";
import HoverCard from "@/components/HoverCard.vue";
import { loadQuery } from "@/lib/query";
import { detailQuery } from "@/queries/almanac";
import { reportQuery } from "@/queries/health";
import { wikiPagesQuery } from "@/queries/wiki";
import { baselineQuery, copiesQuery } from "@/queries/workspace";
import { useAgentStore } from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { useSearchStore } from "@/stores/search";
import { COMMAND_BUS, useWindowsStore, type WikiLookup } from "@/stores/windows";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import * as editorApi from "@services/editor/service";
import type { HoverCard as HoverCardData } from "@services/editor/models";
import type { Place, Site } from "@services/workspace/models";

import { markChanges } from "./editor/changes";
import { decorate } from "./editor/conflicts";
import { attachHover } from "./editor/hover";
import { ask, type Model } from "./editor/models";
import { editorOptions } from "./editor/monaco";
import { SHOW_DETAILS } from "./editor/providers";
import {
  attachReview,
  closeReview,
  followBaseline,
  keepChange,
  undoChange,
  type LineChange,
} from "./editor/review";

const { model, active } = defineProps<{ model: Model; active: boolean }>();

/** JUMP_LINES is how many lines the caret must move at once for the history to record the place it left. */
const JUMP_LINES = 10;
/** The keys the hover card's foot names, each with what it does. */
const HOVER_KEYS = [
  ["F12", "definition"],
  ["Alt F12", "peek"],
  ["Shift F12", "references"],
];
/** HOVER_CONTENT places the hover card flush against the word and keeps the focus in the editor. */
const HOVER_CONTENT: PopoverProps["content"] = {
  side: "top",
  sideOffset: 0,
  align: "start",
  onOpenAutoFocus: (event) => event.preventDefault(),
  onCloseAutoFocus: (event) => event.preventDefault(),
};

const router = useRouter();
const editorStore = useEditorStore();
const agent = useAgentStore();
const windows = useWindowsStore();
const workspace = useWorkspaceStore();
const commandBus = useEventBus(COMMAND_BUS);
const host = useTemplateRef("host");
const view = shallowRef<editor.IStandaloneCodeEditor>();
const diff = shallowRef<editor.IStandaloneDiffEditor>();
const hovering = shallowRef<ReturnType<typeof attachHover>>();
const anchor = {
  getBoundingClientRect: () => hovering.value?.hover.value?.anchor ?? new DOMRect(),
};
let stopChanges = () => {};
defineExpose({ view });

const { mutate: loadCaret, data: caretFacts } = useMutation({
  mutation: async () => {
    const caret = view.value?.getPosition() ?? { lineNumber: 1, column: 1 };
    const covering = model.diagnostics.filter(({ range }) => Range.containsPosition(range, caret));
    const [hoverCard, fixes, override, within] = await ask(model.model, () =>
      Promise.all([
        editorApi.Hover(model.place.path, caret.lineNumber, caret.column),
        covering.length ? editorApi.ListFixes(model.place.path, covering) : null,
        findOverride(model.place, caret.lineNumber, caret.column),
        editorApi.ListAncestors(model.place.path, caret.lineNumber, caret.column),
      ]),
    );

    return { hoverCard, fixes: fixes ?? [], override, within: within ?? [] };
  },
});
const hoverCard = computed(() => caretFacts.value?.hoverCard);
const { mutate: findAll } = useMutation({
  mutation: async () => {
    const caret = view.value?.getPosition() ?? { lineNumber: 1, column: 1 };
    const [hovered, sites] = await ask(model.model, () =>
      Promise.all([
        editorApi.Hover(model.place.path, caret.lineNumber, caret.column),
        editorApi.References(model.place.path, caret.lineNumber, caret.column),
      ]),
    );
    listReferences(`References to ${hovered?.title ?? "the name"}`, sites ?? []);
  },
});
const { mutate: findFirers } = useMutation({
  mutation: async (subject: HoverCardData) => {
    const detail = await loadQuery(detailQuery(subject.node ?? ""));
    const sites = (detail?.firedBy ?? []).map((wire) => wire.site);
    listReferences(`What fires ${subject.title}`, sites);
  },
});
const { data: pages } = useQuery(() => ({
  ...wikiPagesQuery(hoverCard.value?.sites?.[0]?.place.path ?? ""),
  enabled: workspace.isOpen() && !hoverCard.value?.lexicon && !!hoverCard.value?.sites?.length,
}));
/** lookup is the hover card's wiki lookup: its lexicon row, else its file's first wiki page, else undefined. */
const lookup = computed((): WikiLookup | undefined => {
  if (hoverCard.value?.lexicon)
    return { database: hoverCard.value.lexicon, key: hoverCard.value.title };
  const title = pages.value?.[0];

  return title ? { title } : undefined;
});
const { data: copies } = useQuery(() => ({
  ...copiesQuery(model.place.path),
  enabled: model.place.origin !== VANILLA,
}));
const gameCopy = computed(() => findGameCopy(model.place, copies.value));
// Health's report is built while the menu is open, because building it checks every mod.
const menuOpen = shallowRef(false);
const { data: report } = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: menuOpen.value && workspace.isOpen(),
}));
const isInReport = computed(() =>
  [report.value?.conflicts, report.value?.patch, ...(report.value?.mods ?? [])].some((group) =>
    group?.diagnostics?.some((diagnostic) => diagnostic.key === hoverCard.value?.title),
  ),
);

const isUnderReview = computed(() => !!agent.findReview(model.place.path));
const { data: baseline } = useQuery(() => ({
  ...baselineQuery(model.place.path),
  enabled: isUnderReview.value,
}));
// The baseline of the file while its review is on show, else undefined.
const reviewBaseline = computed(() => (isUnderReview.value ? baseline.value : undefined));
const reviewing = shallowRef<ReturnType<typeof attachReview>>();
// The focus goes back to the editor, so that no key presses the next
// change's button.
const { mutate: keep } = useMutation({
  mutation: (change: LineChange) => keepChange(model, change),
  onSettled: () => view.value?.focus(),
});
const { mutate: undo } = useMutation({
  mutation: (change: LineChange) => undoChange(model, change),
  onSettled: () => view.value?.focus(),
});
// The inline ask is a one-line box at the caret. Where its box stands in the
// window, null while it is closed.
const askRect = shallowRef<DOMRect | null>(null);
// The inline ask's text.
const askText = shallowRef("");
const askAnchor = { getBoundingClientRect: () => askRect.value ?? new DOMRect() };
// Why the inline ask cannot be sent for this file, "" if it can: an agent
// reads and changes the file on disk.
const askRefusal = computed(() => {
  if (!agent.current) return "No agent is installed";
  if (model.place.readOnly) return "This file is read-only";

  return model.unsaved ? "Save the file first: the agent changes it on disk" : "";
});
// Sends the box's text with the selected lines, or the caret's line, to a
// session of its own on the agent's Quick model. The agent's edits come back
// as the file's review.
const { mutate: sendAsk, isLoading: isAsking } = useMutation({
  mutation: async () => {
    const lines = model.lines ?? { start: model.caret.line, end: model.caret.line };
    const lineLabel =
      lines.start === lines.end ? `line ${lines.start}` : `lines ${lines.start} to ${lines.end}`;
    await agent.run(
      `In the file ${model.place.path}, at ${lineLabel}: ${askText.value}\n` +
        "Change only that file, with your file tools, and answer in one short sentence.",
      [model.place.path],
    );
  },
  onSettled: closeAsk,
});

/** openAsk shows the inline ask's box under the caret. */
function openAsk(): void {
  const caret = view.value?.getPosition();
  const spot = caret && view.value?.getScrolledVisiblePosition(caret);
  const frame = view.value?.getDomNode()?.getBoundingClientRect();
  if (spot && frame)
    askRect.value = new DOMRect(frame.left + spot.left, frame.top + spot.top, 0, spot.height);
}

/**
 * closeAsk closes the inline ask's box, stops what it asked for if that
 * still runs, and gives the editor the focus back.
 */
function closeAsk(): void {
  if (isAsking.value) agent.cancelUnseen();
  askRect.value = null;
  askText.value = "";
  view.value?.focus();
}

// Whether the first change is still to be shown: the file was opened under
// review, at its start, with no range asked.
let isRevealing = false;

onMounted(() => {
  const isAsked = active && !!editorStore.findRequest(model.place.foldedPath);
  isRevealing =
    isUnderReview.value && !isAsked && model.caret.line === 1 && model.caret.column === 1;
  build();
});
onBeforeUnmount(teardown);

/**
 * build makes the editor of the file: the diff editor while its review is on
 * show, else the plain editor.
 */
function build(): void {
  if (!host.value) return;

  const options = {
    ...editorOptions(),
    readOnly: model.place.readOnly,
    readOnlyMessage: { value: describeReadOnly(model.place) },
  };
  const text = reviewBaseline.value;
  let codeEditor: editor.IStandaloneCodeEditor;
  if (text === undefined) {
    if (!isUnderReview.value) closeReview(model);
    codeEditor = editor.create(host.value, { ...options, model: model.model });
  } else {
    diff.value = editor.createDiffEditor(host.value, {
      ...options,
      ...DIFF_OPTIONS,
      renderSideBySide: false,
      renderMarginRevertIcon: false,
      hideUnchangedRegions: { enabled: false },
    });
    reviewing.value = attachReview(diff.value, model, text, isRevealing);
    isRevealing = false;
    codeEditor = diff.value.getModifiedEditor();
  }

  const caret = { lineNumber: model.caret.line, column: model.caret.column };
  codeEditor.setPosition(caret);
  codeEditor.revealPositionInCenterIfOutsideViewport(caret);
  codeEditor.onDidChangeCursorPosition(({ position, reason, source }) => {
    // The history records only a far move the user makes. The app records its own jumps.
    const far = Math.abs(position.lineNumber - model.caret.line) > JUMP_LINES;
    if (active && far && reason === editor.CursorChangeReason.Explicit && source !== "api")
      editorStore.record({ place: model.place, position });
    // eslint-disable-next-line vue/no-mutating-props -- the model is state shared by every group that shows the file
    model.caret = { line: position.lineNumber, column: position.column };
  });
  codeEditor.onDidChangeCursorSelection(({ selection }) => {
    // eslint-disable-next-line vue/no-mutating-props -- the model is state shared by every group that shows the file
    model.lines = selection.isEmpty()
      ? null
      : { start: selection.startLineNumber, end: selection.endLineNumber };
  });
  codeEditor.addAction({
    id: "pmt.findAllReferences",
    label: "Find all references",
    keybindings: [KeyMod.Shift | KeyMod.Alt | KeyCode.F12],
    run: () => findAll(),
  });
  codeEditor.addAction(SHOW_DETAILS);
  codeEditor.addAction({
    id: "pmt.inlineAsk",
    label: "Ask the agent to change this",
    keybindings: [KeyMod.CtrlCmd | KeyCode.KeyI],
    run: openAsk,
  });
  hovering.value = attachHover(codeEditor, model);
  view.value = codeEditor;
  decorate(model);
  stopChanges = markChanges(codeEditor, model);
}

/** teardown takes everything off the editor and disposes it. */
function teardown(): void {
  hovering.value?.detach();
  stopChanges();
  reviewing.value?.detach();
  reviewing.value = undefined;
  (diff.value ?? view.value)?.dispose();
  diff.value = undefined;
  view.value = undefined;
}

// The editor turns into the other kind as the review starts or ends. The caret
// is kept in the model.
watch(
  () => reviewBaseline.value !== undefined,
  () => {
    teardown();
    build();
  },
);
watch(reviewBaseline, (text) => text !== undefined && followBaseline(model, text));
watch(editorOptions, (options) => {
  if (diff.value) diff.value.updateOptions({ ...options, ...DIFF_OPTIONS });
  else view.value?.updateOptions(options);
});
// A range requested when the file was shown is selected once, in the active group's editor. The editor takes focus
// unless Follow the agent opened the file, so the focus stays where the user is typing.
watch(
  [view, () => (active ? editorStore.findRequest(model.place.foldedPath) : undefined)],
  ([codeEditor, range]) => {
    if (!codeEditor || !range) return;
    codeEditor.setSelection(range);
    codeEditor.revealRangeInCenterIfOutsideViewport(range);
    if (!editorStore.isFollowed()) codeEditor.focus();
    editorStore.clearRequest();
  },
  { immediate: true },
);

// The caret's facts are read as the context menu opens.
watch(menuOpen, (open) => open && loadCaret());

/** listReferences puts the sites in the references list under the given heading and shows it in the main window. */
function listReferences(heading: string, sites: Site[]): void {
  useSearchStore().showReferences(heading, sites);
  windows.sendCommand("editor.findInFiles", "main");
}

/** describeReadOnly returns what the editor says when typing is tried in a read only file. */
function describeReadOnly(place: Place): string {
  if (place.origin === VANILLA)
    return "Game files are read only. Right-click to override a definition in a mod, or to copy the file into one.";
  const isWorkshop = workspace.listMods().some((mod) => mod.id === place.origin && mod.workshop);
  const advice = isWorkshop
    ? ""
    : " If it is your own mod, switch off External mod on its card in Settings.";

  return `${workspace.originName(place.origin)} is an external mod, so PMT keeps it read only. Make a mod for your changes.${advice}`;
}

/** keepMovedFocus stops the menu from taking focus back after an item moved it to another text box. */
function keepMovedFocus(event: Event): void {
  const focused = document.activeElement;
  if (focused?.tagName === "TEXTAREA" && !host.value?.contains(focused)) event.preventDefault();
}

/** run triggers one of Monaco's actions in this editor, by its id. */
function run(action: string): void {
  view.value?.focus();
  view.value?.trigger("menu", action, null);
}

/** joinSelections joins the text of the selections with line breaks. */
function joinSelections(): string {
  return (view.value?.getSelections() ?? [])
    .map((range) => model.model.getValueInRange(range))
    .join("\n");
}

/** replaceSelections replaces the selections with the given text. An empty text deletes them. */
function replaceSelections(text: string): void {
  view.value?.executeEdits(
    "menu",
    (view.value.getSelections() ?? []).map((range) => ({ range, text })),
  );
}

// The name of the entry the caret is in, or "" if it is in none.
const entry = computed(() => caretFacts.value?.within[0] ?? "");

const groups = computed<ContextMenuItem[][]>(() => [
  [
    ...(caretFacts.value?.override
      ? [
          {
            label: `Override ${entry.value || "this definition"} in a mod`,
            icon: "i-lucide-copy-plus",
            onSelect: () => {
              const caret = view.value?.getPosition() ?? { lineNumber: 1, column: 1 };
              void overrideEntry(model.place, caret.lineNumber, caret.column, entry.value);
            },
          },
        ]
      : []),
    {
      label: "Copy this file into a mod…",
      icon: "i-lucide-copy-plus",
      disabled: !model.place.readOnly || !canCopyToMod([model.place]),
      onSelect: () => copyToMod([model.place]),
    },
    ...(caretFacts.value?.fixes ?? []).map((fix) => ({
      label: fix.title,
      icon: "i-lucide-lightbulb",
      onSelect: () => void editorStore.applyFix(fix),
    })),
  ],
  [
    {
      label: "Go to definition",
      kbds: ["F12"],
      onSelect: () => run("editor.action.revealDefinition"),
    },
    {
      label: "Peek definition",
      kbds: ["Alt F12"],
      onSelect: () => run("editor.action.peekDefinition"),
    },
    {
      label: "Peek references",
      kbds: ["Shift F12"],
      onSelect: () => run("editor.action.goToReferences"),
    },
    { label: "Find all references", kbds: ["Shift Alt F12"], onSelect: () => findAll() },
    ...(hoverCard.value?.node
      ? [
          {
            label: "Find what fires this",
            onSelect: () => hoverCard.value && findFirers(hoverCard.value),
          },
        ]
      : []),
    {
      label: "Rename",
      kbds: ["F2"],
      disabled: model.place.readOnly,
      onSelect: () => run("editor.action.rename"),
    },
  ],
  [
    {
      label: "Open in Almanac",
      kbds: findKbds("editor.openAlmanac"),
      disabled: !hoverCard.value?.node,
      onSelect: (event) => void findCommand("editor.openAlmanac")?.onSelect?.(event),
    },
    {
      label: "Show in Health",
      disabled: !isInReport.value,
      onSelect: () =>
        void router.push({
          name: "health",
          params: { id: workspace.activeId() },
          query: { name: hoverCard.value?.title },
        }),
    },
    {
      label: "Look up in the wiki",
      disabled: !lookup.value,
      onSelect: () => lookup.value && windows.lookUp(lookup.value),
    },
    {
      label: `Ask ${agent.current?.name ?? "an agent"} about this`,
      icon: "i-lucide-sparkles",
      onSelect: () => agent.ask(),
    },
    {
      label: "Ask the agent to change this",
      icon: "i-lucide-sparkles",
      kbds: ["Ctrl I"],
      disabled: model.place.readOnly || !agent.current,
      onSelect: openAsk,
    },
  ],
  [
    ...(gameCopy.value
      ? [{ label: "Compare with the game's copy", onSelect: () => compareWithGame(model.place) }]
      : []),
    { label: "Compare with another file…", onSelect: () => compareWithFile(model.place) },
  ],
  [
    {
      label: "Format document",
      kbds: findKbds("editor.format"),
      disabled: model.place.readOnly,
      onSelect: () => run("editor.action.formatDocument"),
    },
    { label: "Copy path", onSelect: () => void Clipboard.SetText(model.place.path) },
    {
      label: "Cut",
      kbds: ["Ctrl X"],
      disabled: model.place.readOnly,
      onSelect: () => {
        void Clipboard.SetText(joinSelections());
        replaceSelections("");
      },
    },
    { label: "Copy", kbds: ["Ctrl C"], onSelect: () => void Clipboard.SetText(joinSelections()) },
    {
      label: "Paste",
      kbds: ["Ctrl V"],
      disabled: model.place.readOnly,
      onSelect: () => void Clipboard.Text().then(replaceSelections),
    },
  ],
  [
    {
      label: "Command palette",
      kbds: findKbds("palette.open"),
      onSelect: () => commandBus.emit("palette.open"),
    },
  ],
]);
const menu = computed(() => hideDisabled(groups.value));
</script>

<template>
  <!-- The menu's trigger takes its child's ref, so the editor's element sits inside the wrapper div. -->
  <UContextMenu
    v-model:open="menuOpen"
    :items="menu"
    :ui="{ content: 'min-w-79 max-w-130' }"
    :content="{ onCloseAutoFocus: keepMovedFocus }"
  >
    <div class="flex min-h-0 flex-1">
      <div ref="host" class="min-w-0 flex-1 border-s-12 border-(--bg-0)" />
      <!--
        Each change's toolbar is a widget of the editor. These buttons fill it.
      -->
      <Teleport v-for="bar in reviewing?.toolbars.value" :key="bar.id" :to="bar.node">
        <div class="flex overflow-hidden rounded-md border border-default bg-elevated shadow-sm">
          <UButton
            label="Keep"
            icon="i-lucide-check"
            size="xs"
            color="neutral"
            variant="ghost"
            @click="keep(bar.change)"
          />
          <UButton
            label="Undo"
            icon="i-lucide-undo-2"
            size="xs"
            color="error"
            variant="ghost"
            @click="undo(bar.change)"
          />
        </div>
      </Teleport>
      <UPopover
        :open="!!hovering?.hover.value"
        :reference="anchor"
        :content="HOVER_CONTENT"
        @update:open="(open) => open || hovering?.close()"
      >
        <template #content>
          <!-- A long card scrolls inside itself instead of outgrowing the room beside the word. -->
          <div
            v-if="hovering?.hover.value"
            class="max-h-(--reka-popover-content-available-height) overflow-y-auto"
            @mouseenter="hovering.hold(true)"
            @mouseleave="hovering.hold(false)"
          >
            <HoverCard
              :hover-card="hovering.hover.value.hoverCard"
              :diagnostics="hovering.hover.value.diagnostics"
              class="w-max max-w-198"
            >
              <template #footer>
                <span
                  v-for="[key, action] in HOVER_KEYS"
                  :key="key"
                  class="flex items-center gap-1"
                >
                  <UKbd :value="key" />{{ action }}
                </span>
                <span v-if="hovering.hover.value.hoverCard?.node" class="flex items-center gap-1">
                  <UKbd value="Ctrl Shift G" />Almanac
                </span>
                <span class="ms-auto">Right-click for more</span>
              </template>
            </HoverCard>
          </div>
        </template>
      </UPopover>
      <UPopover
        :open="!!askRect"
        :reference="askAnchor"
        :content="{ side: 'bottom', align: 'start', sideOffset: 4 }"
        @update:open="(open) => open || closeAsk()"
      >
        <template #content>
          <form
            class="flex w-112 items-center gap-1.5 p-1.5"
            @submit.prevent="askRefusal || !askText.trim() || sendAsk()"
          >
            <UInput
              v-model="askText"
              :placeholder="askRefusal || `Tell ${agent.current?.name} what to change here`"
              :disabled="!!askRefusal || isAsking"
              :loading="isAsking"
              icon="i-lucide-sparkles"
              size="sm"
              autofocus
              aria-label="What the agent should change here"
              class="grow"
            />
            <UButton
              v-if="isAsking"
              label="Stop"
              icon="i-lucide-square"
              color="error"
              variant="soft"
              size="sm"
              @click="closeAsk()"
            />
            <UButton
              v-else
              type="submit"
              label="Send"
              size="sm"
              :disabled="!!askRefusal || !askText.trim()"
            />
          </form>
        </template>
      </UPopover>
    </div>
  </UContextMenu>
</template>
