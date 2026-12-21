<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { Clipboard } from "@wailsio/runtime";
import * as monaco from "monaco-editor/editor/editor.api";
import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  useTemplateRef,
  watch,
  watchEffect,
} from "vue";

import { useCommands } from "@/app/useCommands";
import { useSettings } from "@/app/useSettings";
import { makeSendEdit } from "@/lib/file";
import { formatError } from "@/lib/format";
import { describeOrigin, ORIGIN_AGENT_FOLDER, ORIGIN_VANILLA } from "@/lib/origin";
import { joinPath } from "@/lib/path";
import { useMonaco } from "@/lib/useMonaco";
import { useToasts } from "@/lib/useToasts";
import { fixesQuery } from "@/queries/editor";
import { placeQuery, useApplyEdit, useResetText, useSaveTexts } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import type { ModelSync } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { Format, HidingRule } from "@internal/files";
import { EditWork } from "@internal/loadorder";
import type { FindingList } from "@services/editor";
import type { Mod } from "@services/workspace";

import { makeCompareTab, makeFileTab } from "./tabs";
import { useCaret } from "./useCaret";
import type { FilePosition } from "./useCaret";
import { useHoveredWord } from "./useHoveredWord";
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
const caretPosition = defineModel<FilePosition>("caretPosition");

const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { openWorkspace } = useSettings();
const { editorOptions } = useMonaco();
const { copyText } = useToasts();
const { commands, runCommand } = useCommands();

// The file's model is open while its tab shows, by a sync that stays the file's own where the
// file moves.
const sync = shallowRef<ModelSync>();

watch(
  () => path,
  (newPath) => {
    const left = sync.value;

    sync.value = newPath === "" ? undefined : modelsStore.openModel(newPath);
    if (left !== undefined) {
      void modelsStore.closeModel(left);
    }
  },
  { immediate: true },
);

const open = computed(() => sync.value && modelsStore.openModels.get(sync.value.path));
const model = computed(() => open.value?.model);
const failure = computed(() => (sync.value && modelsStore.openFailures.get(sync.value.path)) ?? "");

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
  editor.value = created;
});
onBeforeUnmount(() => {
  editor.value?.dispose();
  if (sync.value !== undefined) {
    void modelsStore.closeModel(sync.value);
  }
});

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
});

// Once the file shows, the editor takes the range Go said to show.
watch(
  [() => editor.value, model, () => workbenchStore.shownRange],
  ([created, shown]) => {
    const range = shown && workbenchStore.takeShownRange(editorGroupId, path);
    if (range) {
      created?.setSelection(range);
      created?.revealRangeInCenterIfOutsideViewport(range);
      created?.focus();
    }
  },
  { flush: "post" },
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

const { data: place } = useQuery(() => ({ ...placeQuery(path), enabled: path !== "" }));
const readOnlyReason = computed(() => formatError(place.value?.readOnlyReason ?? ""));

watchEffect(() =>
  editor.value?.updateOptions({
    ...editorOptions.value,
    readOnly: readOnlyReason.value !== "",
    readOnlyMessage: { value: readOnlyReason.value },
  }),
);

// A file changed or deleted on disk under unsaved text waits for the user's word.
const isStale = computed(() => open.value?.textState.isStale && open.value.textState.isUnsaved);
const isGone = computed(() => open.value?.textState.diskHash === "");
const { mutate: saveTexts } = useSaveTexts();
const { mutate: resetText } = useResetText();

function compareWithDisk() {
  void workbenchStore.openTab(makeCompareTab({ path, isOnDisk: true }, { path, isOnDisk: false }));
}

// What the game does with a file it does not read, by the rule that hides it. A file it does
// not load where it is names no root: it is a mod's own outside every stage, or the agent
// folder's.
const HIDING_SENTENCES: Record<string, string> = {
  [HidingRule.HidingShadowed]: "Replaced by",
  [HidingRule.HidingReplacePath]: "Not read by the game: its folder is replaced by",
  [HidingRule.HidingUnmounted]: "The game won't load this file here.",
};
const hiding = computed(() => {
  const found = place.value?.hiding;
  if (!found || openWorkspace.value == null) {
    return undefined;
  }

  const copy = place.value?.copies?.find((other) => other.origin === found.root.origin);
  const advice =
    place.value?.origin === ORIGIN_AGENT_FOLDER ? "Move it to the same path in a mod." : "";
  const after =
    found.hidingRule === HidingRule.HidingUnmounted
      ? advice
      : describeOrigin(openWorkspace.value, found.root.origin).name;

  return {
    sentence: `${HIDING_SENTENCES[found.hidingRule] ?? ""} ${after}`,
    copyPath: copy?.path ?? "",
  };
});

function compareWithCopy(copyPath: string) {
  void workbenchStore.openTab(
    makeCompareTab({ path, isOnDisk: false }, { path: copyPath, isOnDisk: false }),
  );
}

// The findings of the file that stand at a range of it, each by its first site.
function listFindingsAt(range: monaco.IRange) {
  return (findingList?.findings ?? []).filter((finding) => {
    const site = finding.sites?.at(0);

    return site?.path === path && monaco.Range.areIntersectingOrTouching(site.range, range);
  });
}

// The hover card of the word the pointer rests on, in place of Monaco's own.
const { hoveredWord, holdCard, dismiss } = useHoveredWord(
  () => editor.value,
  (range) => listFindingsAt(range).length > 0,
);
const hoveredFindings = computed(() =>
  hoveredWord.value === undefined ? [] : listFindingsAt(hoveredWord.value.range),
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

  return isMenuOpen.value ? listFindingsAt(new monaco.Range(line, column, line, column)) : [];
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
  const model = editor.value?.getModel();
  const selections = editor.value?.getSelections() ?? [];

  return selections
    .map((selection) => model?.getValueInRange(selection) ?? "")
    .join(model?.getEOL());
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

// Copying the whole file into a mod of the user's own, from a file that cannot be changed. A
// refusal is said by the mutation.
const { mutateAsync: applyEdit } = useApplyEdit();

async function copyFileTo(mod: Mod) {
  const copied = place.value;
  if (copied == null) {
    return;
  }

  const isCopied = await applyEdit(makeSendEdit(EditWork.WorkCopy, [copied], mod)).then(
    () => true,
    () => false,
  );
  if (isCopied) {
    void workbenchStore.openTab(makeFileTab(joinPath(mod.folder, copied.relativePath), false));
  }
}

const menu = computed(() => {
  const definition = caret.value?.definition;
  const copied = caret.value?.override;
  const ownMods = (openWorkspace.value?.mods ?? []).filter((mod) => !mod.isExternal);
  const isOthers =
    openWorkspace.value != null &&
    place.value != null &&
    describeOrigin(openWorkspace.value, place.value.origin).isReadOnly;
  const hasDefinition = Boolean(definition?.copies?.length);
  const gameCopy =
    place.value?.origin === ORIGIN_VANILLA
      ? undefined
      : place.value?.copies?.find((other) => other.origin === ORIGIN_VANILLA);
  const canType = readOnlyReason.value === "";
  const palette = commands.value.find((listed) => listed.command.id === "palette.open");
  const formatCommand = commands.value.find((listed) => listed.command.id === "text.format");

  return [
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
    ownMods.length === 0
      ? []
      : [
          ...(copied
            ? [
                {
                  label: `Override ${copied.key} in a mod`,
                  icon: "i-lucide-copy-plus",
                  onSelect: () => workbenchStore.overrideDefinition(copied),
                },
              ]
            : []),
          ...(isOthers
            ? [
                {
                  label: "Copy this file into a mod…",
                  icon: "i-lucide-copy-plus",
                  onSelect: () =>
                    workbenchStore.pickMod("Choose the mod to copy the file into", copyFileTo),
                },
              ]
            : []),
        ],
    [
      ...(hasDefinition || caret.value?.hoverCard?.image
        ? [
            {
              label: "Go to definition",
              kbds: ["F12"],
              onSelect: () => runAction("editor.action.revealDefinition"),
            },
            {
              label: "Peek definition",
              kbds: ["alt", "F12"],
              onSelect: () => runAction("editor.action.peekDefinition"),
            },
          ]
        : []),
      ...(hasDefinition
        ? [
            {
              label: "Peek references",
              kbds: ["shift", "F12"],
              // Monaco's "go to references" jumps to a lone reference and shows no peek.
              onSelect: () => runAction("editor.action.referenceSearch.trigger"),
            },
            {
              label: "Find all references",
              onSelect: () =>
                workbenchStore.findReferences({
                  database: definition?.database ?? "",
                  definitionKey: definition?.key ?? "",
                  askedFrom: path,
                }),
            },
          ]
        : []),
      ...(caret.value?.canRename
        ? [{ label: "Rename", kbds: ["F2"], onSelect: () => runAction("editor.action.rename") }]
        : []),
    ],
    gameCopy === undefined
      ? []
      : [
          {
            label: "Compare with the game's copy",
            onSelect: () => compareWithCopy(gameCopy.path),
          },
        ],
    [
      // Go lays out what it reads as script, which the other formats of script are not.
      ...([Format.FormatScript, Format.FormatGUI].includes(place.value?.format ?? Format.$zero)
        ? [
            {
              label: "Format document",
              kbds: formatCommand?.shortcuts.at(0)?.split("_"),
              isTyping: true,
              onSelect: () => void runCommand("text.format"),
            },
          ]
        : []),
      { label: "Copy path", onSelect: () => void copyText("Path", path) },
      {
        label: "Cut",
        kbds: ["ctrl", "X"],
        isTyping: true,
        onSelect: () => void Clipboard.SetText(readSelected()).then(() => replaceSelected("")),
      },
      {
        label: "Copy",
        kbds: ["ctrl", "C"],
        onSelect: () => void Clipboard.SetText(readSelected()),
      },
      {
        label: "Paste",
        kbds: ["ctrl", "V"],
        isTyping: true,
        onSelect: () => void Clipboard.Text().then(replaceSelected),
      },
    ].filter((item) => canType || !item.isTyping),
    [
      {
        label: "Command palette",
        kbds: palette?.shortcuts.at(0)?.split("_"),
        onSelect: () => void runCommand("palette.open"),
      },
    ],
  ].filter((items) => items.length > 0);
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div
      v-if="isStale"
      class="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b border-default bg-elevated px-3 py-1 text-12"
    >
      <UIcon class="size-3.5 shrink-0 text-warning" name="i-lucide-triangle-alert" />
      <span class="min-w-40 flex-1">
        {{ isGone ? "This file is gone from disk." : "This file changed on disk." }}
      </span>
      <UButton v-if="!isGone" label="Compare the two" size="xs" @click="compareWithDisk" />
      <UButton label="Keep mine" size="xs" @click="saveTexts({ paths: [path] })" />
      <UButton
        :label="isGone ? 'Close without saving' : 'Take the disk\'s'"
        size="xs"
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
    <div v-if="failure" class="flex flex-col gap-1 p-4 text-13">
      <p class="text-highlighted">PMT can't show this file.</p>
      <p class="text-dimmed">{{ failure }}</p>
    </div>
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
      @hold="holdCard"
      @open="openSite"
    />
  </div>
</template>
