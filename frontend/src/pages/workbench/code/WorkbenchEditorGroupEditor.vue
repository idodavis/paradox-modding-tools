<script setup lang="ts">
import type { ContextMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { Clipboard } from "@wailsio/runtime";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from "vue";

import { describeShortcut } from "@/app/commands";
import { useCommands } from "@/app/useCommands";
import { useMonaco } from "@/app/useMonaco";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { makeSendEdit } from "@/lib/file";
import { formatError } from "@/lib/format";
import { ORIGIN_AGENT_FOLDER } from "@/lib/origin";
import { joinPath } from "@/lib/path";
import { didSettle } from "@/lib/query";
import { makeCompareTab, makeFileTab } from "@/lib/tabs";
import { useToasts } from "@/lib/useToasts";
import { caretQuery, fixesQuery } from "@/queries/editor";
import type { TextPosition } from "@/queries/editor";
import { placeQuery, useApplyEdit, useResetText, useSaveTexts } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { Format, HidingRule } from "@internal/files";
import { EditWork } from "@internal/loadorder";
import type { FindingList } from "@services/editor";
import type { Mod } from "@services/workspace";

import { useCaret } from "./useCaret";
import { useChangedLines } from "./useChangedLines";
import { listFindingsAt } from "./useFindings";
import { SITE_ACTIONS, useHoveredWord } from "./useHoveredWord";
import { useOpenModel } from "./useOpenModel";
import WorkbenchEditorGroupEditorHoverCard from "./WorkbenchEditorGroupEditorHoverCard.vue";

const { path, editorGroupId, isActive, findingList } = defineProps<{
  /** The file its editor group shows, and "" while that shows a tab of another type. */
  path: string;
  editorGroupId: number;
  /** Whether its editor group is the one the user works in. */
  isActive: boolean;
  /** The findings of the open files, and undefined until Go has told them. */
  findingList: FindingList | undefined;
}>();

const emit = defineEmits<{
  /** The file's text changed while it showed. */
  edit: [];
  /** The editor took the keyboard. */
  focus: [];
}>();

/** Where the caret is in the file, and undefined while the editor shows none. */
const caretPosition = defineModel<Omit<TextPosition, "version">>("caretPosition");

const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { openWorkspace, ownMods, describeOrigin } = useOpenedWorkspace();
const { editorOptions } = useMonaco();
const { copyText } = useToasts();
const { listMenuItems } = useCommands();

const { model, textState, failure } = useOpenModel(() => path);

// One editor shows each file tab of its editor group in turn, and keeps where each was left.
const container = useTemplateRef("container");
const editor = shallowRef<monaco.editor.IStandaloneCodeEditor>();
const viewStates = new Map<string, monaco.editor.ICodeEditorViewState | null>();

function toRange(selection: monaco.IRange) {
  const { startLineNumber, startColumn, endLineNumber, endColumn } = selection;

  return { startLineNumber, startColumn, endLineNumber, endColumn };
}

function followCaret() {
  const position = editor.value?.getModel() ? editor.value.getPosition() : null;

  caretPosition.value = position
    ? { path, line: position.lineNumber, column: position.column }
    : undefined;
}

// Monaco has no act that lists every reference in Search, which PMT's own act is.
async function findAllReferences(shown: monaco.editor.ICodeEditor) {
  const shownModel = shown.getModel();
  const position = shown.getPosition();
  const caret =
    shownModel && position && (await modelsStore.askAt(shownModel, position, caretQuery));
  if (caret?.definition) {
    workbenchStore.findReferences({
      database: caret.definition.database,
      definitionKey: caret.definition.key,
      askedFrom: path,
    });
  }
}

onMounted(() => {
  if (container.value === null) {
    return;
  }

  const created = monaco.editor.create(container.value, { ...editorOptions.value, model: null });
  // A text changes without typing too, as by another app window, which is no edit made here.
  created.onDidChangeModelContent(() => {
    if (created.hasTextFocus()) {
      emit("edit");
    }
  });
  created.onDidFocusEditorText(() => emit("focus"));
  created.onDidChangeCursorSelection((selectionChange) => {
    if (isActive) {
      workbenchStore.visitSite({ path, range: toRange(selectionChange.selection) });
    }
  });
  created.onDidChangeCursorPosition(followCaret);
  created.addAction({
    id: "pmt.findAllReferences",
    label: "Find all references",
    keybindings: [monaco.KeyMod.Shift | monaco.KeyMod.Alt | monaco.KeyCode.F12],
    run: findAllReferences,
  });
  editor.value = created;
});
onBeforeUnmount(() => editor.value?.dispose());

// A model the editor leaves is kept as it was left, by the path its file had, and the one it
// takes is shown as that path's was left: a moved file's new model as its old one. The editor
// is read by a getter: a watch given a shallow ref itself runs whenever anything it reads
// changes, as the text's state does at every edit.
watch([() => editor.value, model, () => path], ([created, shown], [, , leftPath]) => {
  if (created === undefined || created.getModel() === (shown ?? null)) {
    return;
  }

  if (created.getModel() !== null) {
    viewStates.set(leftPath ?? path, created.saveViewState());
  }
  created.setModel(shown ?? null);
  created.restoreViewState(viewStates.get(path) ?? null);
  followCaret();
  // A press on a tab leaves the keyboard nowhere, where a row of the explorer keeps it.
  if (shown && isActive && document.activeElement === document.body) {
    created.focus();
  }
});

// Once the file shows, the editor takes the range Go said to show.
workbenchStore.takeRequests(
  "shownRange",
  ({ range }) => {
    editor.value?.setSelection(range);
    editor.value?.revealRangeInCenterIfOutsideViewport(range);
    editor.value?.focus();
  },
  (shown) =>
    shown.editorGroup === editorGroupId &&
    shown.path === path &&
    editor.value !== undefined &&
    model.value !== undefined,
);

// The site the user is at is this editor's while its editor group is the active one. A range
// to show is no source of this: it comes while the file the user leaves still shows.
watch(
  [() => editor.value, model, () => isActive],
  ([created, shown]) => {
    if (created && shown && isActive) {
      const selection = created.getSelection() ?? new monaco.Range(1, 1, 1, 1);

      workbenchStore.visitSite({ path, range: toRange(selection) });
    }
  },
  { flush: "post" },
);

useChangedLines(
  () => editor.value,
  () => path,
);

const { data: place } = useQuery(() => ({ ...placeQuery(path), enabled: path !== "" }));
const readOnlyReason = computed(() => formatError(place.value?.readOnlyReason ?? ""));

watch([() => editor.value, editorOptions, readOnlyReason], ([created, options, reason]) =>
  created?.updateOptions({
    ...options,
    readOnly: reason !== "",
    readOnlyMessage: { value: reason },
  }),
);

// A file changed or deleted on disk under unsaved text waits for the user's word.
const isStale = computed(() => textState.value?.isStale && textState.value.isUnsaved);
const isGone = computed(() => textState.value?.diskHash === "");
const { mutate: saveTexts } = useSaveTexts();
const { mutate: resetText } = useResetText();

function compareWithDisk() {
  void workbenchStore.openTab(makeCompareTab({ path, isOnDisk: true }, { path, isOnDisk: false }));
}

/**
 * What the game does with a file it does not read, by the rule that hides it, and whether the
 * sentence goes on with the root whose copy it reads instead.
 */
const HIDINGS: Record<string, { sentence: string; namesRoot: boolean }> = {
  [HidingRule.HidingShadowed]: { sentence: "Replaced by", namesRoot: true },
  [HidingRule.HidingReplacePath]: {
    sentence: "Not read by the game: its folder is replaced by",
    namesRoot: true,
  },
  [HidingRule.HidingUnmounted]: {
    sentence: "The game won't load this file here.",
    namesRoot: false,
  },
};

// A file the game does not load where it is is a mod's own outside every stage, or the agent
// folder's, which a mod's same path would load.
const hiding = computed(() => {
  const found = place.value?.hiding;
  const said = found && HIDINGS[found.hidingRule];
  if (!found || !said || openWorkspace.value == null) {
    return undefined;
  }

  const copy = place.value?.copies?.find((other) => other.origin === found.root.origin);
  const advice =
    place.value?.origin === ORIGIN_AGENT_FOLDER ? "Move it to the same path in a mod." : "";
  const after = said.namesRoot ? describeOrigin(found.root.origin).name : advice;

  return { sentence: `${said.sentence} ${after}`.trim(), copyPath: copy?.path ?? "" };
});

function compareWithCopy(copyPath: string) {
  void workbenchStore.openTab(
    makeCompareTab({ path, isOnDisk: false }, { path: copyPath, isOnDisk: false }),
  );
}

// The hover card of the word the pointer rests on, in place of Monaco's own.
const { hoveredWord, holdHoverCard, dismiss } = useHoveredWord(
  () => editor.value,
  (range) => listFindingsAt(findingList, path, range).length > 0,
);
const hoveredFindings = computed(() =>
  hoveredWord.value === undefined ? [] : listFindingsAt(findingList, path, hoveredWord.value.range),
);

function openSite(site: Site) {
  dismiss();
  void workbenchStore.openTab(makeFileTab(site.path, true), { range: site.range });
}

// The menu on a word, in place of Monaco's own: a right click sets the caret there first. An item
// that does not apply is left out, and the fixes are asked for as the menu opens.
const { caret } = useCaret(caretPosition);
const isMenuOpen = ref(false);
const caretFindings = computed(() => {
  const { line = 0, column = 0 } = caretPosition.value ?? {};

  return isMenuOpen.value
    ? listFindingsAt(findingList, path, new monaco.Range(line, column, line, column))
    : [];
});
const { data: fixes } = useQuery(() => ({
  ...fixesQuery(caretFindings.value),
  enabled: caretFindings.value.length > 0,
}));

function setMenuOpen(isOpen: boolean) {
  isMenuOpen.value = isOpen;
  if (isOpen) {
    dismiss();
  }
}

function runAction(id: string) {
  editor.value?.focus();
  editor.value?.trigger("menu", id, null);
}

function readSelected() {
  const shown = editor.value?.getModel();
  const selections = editor.value?.getSelections() ?? [];

  return selections
    .map((selection) => shown?.getValueInRange(selection) ?? "")
    .join(shown?.getEOL());
}

function replaceSelected(text: string) {
  const selections = editor.value?.getSelections() ?? [];

  editor.value?.pushUndoStop();
  editor.value?.executeEdits(
    "menu",
    selections.map((range) => ({ range, text, forceMoveMarkers: true })),
  );
  editor.value?.pushUndoStop();
}

// Copying the whole file into a mod of the user's own, from a file that cannot be changed.
const { mutateAsync: applyEdit } = useApplyEdit();

async function copyFileTo(mod: Mod) {
  const copied = place.value;
  if (
    copied != null &&
    (await didSettle(applyEdit(makeSendEdit(EditWork.WorkCopy, [copied], mod))))
  ) {
    void workbenchStore.openTab(makeFileTab(joinPath(mod.folder, copied.relativePath), false));
  }
}

/** A row of the menu on a word, which shows where it applies. */
interface WordMenuItem extends ContextMenuItem {
  shows?: boolean;
}

const menu = computed(() => {
  const definition = caret.value?.definition;
  const word = caret.value?.word ?? "";
  const copied = caret.value?.override;
  const hasDefinition = Boolean(definition?.copies?.length);
  const hasImage = Boolean(caret.value?.hoverCard?.image);
  const canType = readOnlyReason.value === "";
  const canCopy = ownMods.value.length > 0;
  // Go lays out what it reads as script, which the other formats of script are not.
  const canFormat = [Format.FormatScript, Format.FormatGUI].includes(
    place.value?.format ?? Format.$zero,
  );
  const groups: WordMenuItem[][] = [
    (fixes.value ?? []).flatMap((fix) =>
      fix === null
        ? []
        : [
            {
              label: fix.label,
              icon: "i-lucide-lightbulb",
              onSelect: () => void workbenchStore.applyFix(fix, path).catch(() => undefined),
            },
          ],
    ),
    [
      {
        label: `Override ${copied?.key} in a mod`,
        icon: "i-lucide-copy-plus",
        shows: canCopy && Boolean(copied),
        onSelect: () => copied && workbenchStore.overrideDefinition(copied),
      },
      {
        label: "Copy this file into a mod…",
        icon: "i-lucide-copy-plus",
        shows: canCopy && place.value != null && describeOrigin(place.value.origin).isReadOnly,
        onSelect: () =>
          void workbenchStore.pickMod("Select the mod to copy the file into", copyFileTo),
      },
    ],
    [
      ...SITE_ACTIONS.map((siteAction) => ({
        label: siteAction.label,
        kbds: [describeShortcut(siteAction.shortcut)],
        shows: hasDefinition || (siteAction.takesImage && hasImage),
        onSelect: () => runAction(siteAction.action),
      })),
      {
        label: "Rename",
        kbds: [describeShortcut("f2")],
        shows: caret.value?.canRename,
        onSelect: () => runAction("editor.action.rename"),
      },
    ],
    [
      {
        label: "Look up in the wiki",
        shows: word !== "",
        onSelect: () => void workbenchStore.showInWiki(word),
      },
    ],
    [
      ...listMenuItems(["text.format"]).map((item) => ({ ...item, shows: canType && canFormat })),
      { label: "Copy path", onSelect: () => void copyText("Path", path) },
      {
        label: "Cut",
        kbds: [describeShortcut("ctrl_x")],
        shows: canType,
        onSelect: () => void Clipboard.SetText(readSelected()).then(() => replaceSelected("")),
      },
      {
        label: "Copy",
        kbds: [describeShortcut("ctrl_c")],
        onSelect: () => void Clipboard.SetText(readSelected()),
      },
      {
        label: "Paste",
        kbds: [describeShortcut("ctrl_v")],
        shows: canType,
        onSelect: () => void Clipboard.Text().then(replaceSelected),
      },
    ],
    listMenuItems(["palette.open"]),
  ];

  return groups
    .map((items) => items.filter((item) => item.shows ?? true))
    .filter((items) => items.length > 0);
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div
      v-if="isStale"
      class="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-default bg-warning/10 px-3 py-1 text-12"
    >
      <UIcon class="size-3.5 shrink-0 text-warning" name="i-lucide-triangle-alert" />
      <span class="min-w-40 flex-1">
        {{
          isGone
            ? "This file is gone from disk."
            : "This file changed on disk while you have unsaved text here."
        }}
      </span>
      <UButton
        v-if="!isGone"
        icon="i-lucide-git-compare"
        label="Compare the two"
        size="xs"
        @click="compareWithDisk"
      />
      <UButton
        label="Keep mine"
        size="xs"
        variant="ghost"
        @click="saveTexts({ paths: [path], overwritten: [path] })"
      />
      <UButton
        :label="isGone ? 'Close without saving' : 'Take the disk\'s'"
        size="xs"
        variant="ghost"
        @click="resetText(path)"
      />
    </div>
    <div
      v-if="hiding"
      class="flex shrink-0 items-center gap-2 border-b border-default bg-muted px-3 py-1 text-12 text-toned"
    >
      <UIcon class="size-3.5 shrink-0" name="i-lucide-eye-off" />
      <span class="min-w-0 truncate">{{ hiding.sentence }}</span>
      <UButton
        v-if="hiding.copyPath"
        label="Compare"
        size="xs"
        @click="compareWithCopy(hiding.copyPath)"
      />
    </div>
    <UEmpty
      v-if="failure"
      class="flex-1"
      :description="failure"
      icon="i-lucide-file-x"
      title="PMT can't show this file."
      variant="naked"
    />
    <UContextMenu :items="menu" @update:open="setMenuOpen">
      <!-- The menu takes its child as its own, so the editor's element stands inside it. -->
      <div v-show="!failure" class="min-h-0 flex-1">
        <div ref="container" class="size-full" />
      </div>
    </UContextMenu>
    <WorkbenchEditorGroupEditorHoverCard
      :findings="hoveredFindings"
      :hovered-word="hoveredWord"
      :severities="findingList?.severities ?? undefined"
      @dismiss="dismiss"
      @hold="holdHoverCard"
      @open="openSite"
    />
  </div>
</template>

<style scoped>
/* The current line is marked at its left edge in the accent, as the board draws it. */
:deep(.margin-view-overlays .current-line-margin) {
  box-shadow: inset 2px 0 var(--accent);
}

/* The list of fixes, which Monaco makes too narrow for their names. */
:deep(.action-widget) {
  min-width: 20rem;
}
</style>
