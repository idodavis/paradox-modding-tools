<!-- The Code page: the sidebar, the editors, the bottom panel and the Wiki pane. A pop-out shows some of them. -->
<script setup lang="ts">
import { computed, nextTick, reactive, shallowRef, useTemplateRef, watch } from "vue";
import { useMutation, useQuery } from "@pinia/colada";
import {
  createReusableTemplate,
  useEventBus,
  useEventListener,
  useLocalStorage,
} from "@vueuse/core";
import { countBy } from "es-toolkit";
import { FILE_TREE_DENSITY_PRESETS, type FileTreeDensityKeyword } from "@pierre/trees";
import type { DropdownMenuItem, SplitterItem } from "@nuxt/ui";

import { step } from "@/app/commands";
import { PAGES, useShown } from "@/app/pages";
import { THIS_ROW, THIS_WINDOW } from "@/app/windows";
import AddModMenu from "@/components/AddModMenu.vue";
import CompareView from "@/components/CompareView.vue";
import DiagnosticRow from "@/components/DiagnosticRow.vue";
import OriginChip from "@/components/OriginChip.vue";
import SidePanel from "@/components/SidePanel.vue";
import { STATUS_ITEM } from "@/components/StatusFacts.vue";
import { joinSegments, matchQuery, plural } from "@/lib/format";
import { useKeptPixelSize, useSavedPixelSize } from "@/lib/splitter";
import { deleteStored, workspaceKey } from "@/lib/storage";
import { indentationQuery } from "@/queries/editor";
import { gitStatusQuery } from "@/queries/git";
import { checksQuery, reportQuery, severitiesQuery } from "@/queries/health";
import { fileQuery, placeQuery, rootsQuery } from "@/queries/workspace";
import { toFixPrompt, useAgentStore } from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { useGitStore } from "@/stores/git";
import { useSearchStore, type References } from "@/stores/search";
import { useSettingsStore } from "@/stores/settings";
import { useTerminalStore } from "@/stores/terminal";
import { useChip } from "@/stores/toolView";
import { COMMAND_BUS, useWindowsStore } from "@/stores/windows";
import { ORIGIN_AGENT_FOLDER, useWorkspaceStore, VANILLA } from "@/stores/workspace";
import { Encoding } from "@internal/files/models";
import type { Diagnostic } from "@internal/engine/jomini/models";
import type { SeverityRow } from "@services/health/models";
import type { Chip } from "@services/mcp/models";
import type { Place } from "@services/workspace/models";

import CoatDialog from "./visual/CoatDialog.vue";
import SaveDdsModal from "./SaveDdsModal.vue";
import EditorGroup from "./EditorGroup.vue";
import EntriesView from "./EntriesView.vue";
import ExplorerTree from "./ExplorerTree.vue";
import SearchView from "./SearchView.vue";
import SourceControlView from "./SourceControlView.vue";
import TerminalPanel from "./terminal/TerminalPanel.vue";
import WikiPane from "./WikiPane.vue";
import { describeLanguage } from "./editor/monaco";
import { findModel, save, type Model } from "./editor/models";

// The route names the workspace, which the page's links go to; the page reads the open one from the workspace store.
const { id } = defineProps<{ id: string }>();

/** A Listed is a diagnostic of the Problems panel: the editor's, or Health's, marked with `health`. */
interface Listed {
  diagnostic: Pick<Diagnostic, "code" | "label" | "severity" | "sentence" | "range">;
  health?: true;
}
/** A Row is one row of the Problems panel: a file with its count, or one of its diagnostics. */
type Row = { place: Place; count: number } | ({ place: Place } & Listed);

const PIXELS = "px" as const;
/** The sidebar's tabs. A tab with a `visual` label also shows in Visual, under that label. */
const SIDEBAR: { value: string; icon: string; label: string; visual?: string }[] = [
  { value: "explorer", icon: "i-lucide-files", label: "Explorer", visual: "Explorer" },
  { value: "search", icon: "i-lucide-search", label: "Search" },
  { value: "git", icon: "i-lucide-git-compare", label: "Source control" },
  { value: "entries", icon: "i-lucide-shapes", label: "Definitions", visual: "Structure" },
];
const PANEL = [
  { value: "problems", label: "Problems" },
  { value: "output", label: "Git output", git: true }, // shown only while a folder of the workspace is in a repository
  { value: "terminal", label: "Terminal" },
] as const;
const COMPARES = {
  changes: "Comparing the working tree with the staged copy",
  staged: "Comparing the staged copy with the last commit",
  conflict: "Comparing a conflict's two sides",
  commit: "Comparing a commit with its parent",
};
const ENCODINGS: Partial<Record<Encoding, string>> = {
  [Encoding.EncodingUTF8]: "UTF-8",
  [Encoding.EncodingUTF8BOM]: "UTF-8 BOM",
  [Encoding.EncodingWindows1252]: "Windows-1252",
};
/** MOUSE_BACK and MOUSE_FORWARD are the button numbers of the mouse's back and forward buttons. */
const MOUSE_BACK = 3;
const MOUSE_FORWARD = 4;
// Code is whole in the app window that has it. Any other shows one part of it.
const layout = THIS_ROW?.part ?? "full";

const agent = useAgentStore();
const editor = useEditorStore();
const git = useGitStore();
const settings = useSettingsStore();
const windows = useWindowsStore();
const workspace = useWorkspaceStore();
const coatDialog = useOverlay().create(CoatDialog);
const saveDds = useOverlay().create(SaveDdsModal);
const sidebar = useLocalStorage("pmt.code.sidebar", "explorer");
const isVisual = computed(() => editor.mode === "visual");
// A saved tab that Visual hides falls back to Entries.
const modeTabs = computed(() =>
  isVisual.value
    ? SIDEBAR.flatMap(({ visual, ...tab }) => (visual ? [{ ...tab, label: visual }] : []))
    : SIDEBAR,
);
const shownSidebar = computed(() =>
  modeTabs.value.some((tab) => tab.value === sidebar.value) ? sidebar.value : "entries",
);
// The simple interface leaves out the tabs it hides, unless one is the open one.
const tabs = computed(() =>
  modeTabs.value.filter((tab) => tab.value === shownSidebar.value || !settings.isHidden(tab.value)),
);
const visualGroup = computed(() => (isVisual.value ? editor.activeGroup() : null));
const gameOpen = useLocalStorage("pmt.code.gameOpen", true);
const externalOpen = useLocalStorage("pmt.code.externalOpen", true);
/** filtering says which trees show their filter box. */
const filtering = reactive({ mods: false, own: false });
const [DefineFilterButton, FilterButton] = createReusableTemplate<{
  tree: keyof typeof filtering;
}>();
const visible = useShown();
// The active file and its selected lines go with an agent's prompt as a chip. While the active tab is one Follow the
// agent opened, the chip keeps the file the user had before.
const fileChip = computed<Chip | null>((previous) => {
  if (editor.isFollowed()) return previous ?? null;
  const place = editor.activeFile();
  const lines = place && findModel(place.foldedPath)?.lines;

  return place
    ? {
        label: place.name,
        path: place.path,
        startLine: lines?.start ?? 0,
        endLine: lines?.end ?? 0,
        text: "",
      }
    : null;
});
useChip(() => fileChip.value);
const splitter = useTemplateRef("splitter");
const modTree = useTemplateRef("modTree");
const externalTree = useTemplateRef("externalTree");
const gameTree = useTemplateRef("gameTree");
const commandBus = useEventBus(COMMAND_BUS);
const comparing = shallowRef<{ left: Place; right: Place }>();
commandBus.on((command, payload: unknown) => {
  if (command === "editor.findInFiles") {
    if (payload) useSearchStore().showReferences(payload as References);
    showSidebar("search");
  }

  if (command === "compare.show") comparing.value = payload as { left: Place; right: Place };
  if (command === "git.commit") {
    if (typeof payload === "string") {
      git.folded.delete(payload);
      git.commitTarget = payload;
    }

    showSidebar("git");
  }

  if (command === "editor.toggleWiki") toggleWiki();
  if (command === "editor.togglePanel") togglePanel();
  if (command === "editor.toggleProblems") toggleProblems();
  if (command === "visual.newCoat") void coatDialog.open();
  if (command === "image.saveDds") {
    const active = editor.activeFile();
    if (active) void saveDds.open({ place: active });
  }

  if (command === "explorer.reveal") {
    showSidebar("explorer");
    if (editor.activeFile()?.origin === VANILLA) gameOpen.value = true;
    void nextTick().then(() =>
      Promise.all([
        modTree.value?.reveal(),
        externalTree.value?.reveal(),
        gameTree.value?.reveal(),
      ]),
    );
  }

  if (command === "terminal.sendFile") {
    if (layout === "full") editor.showPanel("terminal");
    useTerminalStore().sendFile();
  }

  if (command === "terminal.show" && layout === "full") editor.showPanel("terminal");
});
defineShortcuts(
  computed(() =>
    visible.value
      ? { meta_shift_e: { handler: () => showSidebar("explorer"), usingInput: true } }
      : {},
  ),
);
// Following the active file unfolds Game files when the file is one of the game's.
watch(
  () => editor.activeFile()?.foldedPath,
  () => {
    if (editor.activeFile()?.origin === VANILLA && settings.isOn("code.followFile"))
      gameOpen.value = true;
  },
);
// The mouse's back and forward buttons go where Go back and Go forward do.
useEventListener(document, "mouseup", (event) => {
  if (!visible.value || (event.button !== MOUSE_BACK && event.button !== MOUSE_FORWARD)) return;
  event.preventDefault();
  step(event.button === MOUSE_BACK ? -1 : 1);
});

const isFolder = THIS_WINDOW.startsWith("files:");
const { data: roots } = useQuery(() => ({ ...rootsQuery, enabled: workspace.isOpen() }));
const { data: folderPlace } = useQuery(() => ({
  ...placeQuery(THIS_WINDOW.slice("files:".length)),
  enabled: isFolder && workspace.isOpen(),
}));
const workspaceRoots = computed(() =>
  (roots.value ?? []).filter(
    (root) => root.origin !== VANILLA && !workspace.isExternal(root.origin),
  ),
);
// The agent folder is listed with the mods and is none of them.
const modCount = computed(
  () => workspaceRoots.value.filter((root) => root.origin !== ORIGIN_AGENT_FOLDER).length,
);
const externals = computed(() =>
  (roots.value ?? []).filter((root) => workspace.isExternal(root.origin)),
);
const game = computed(() => (roots.value ?? []).filter((root) => root.origin === VANILLA));
// Only the setting decides, because a pane that appears as the roots load, while the explorer is hidden, gets no room.
const gameShown = computed(() => settings.isOn("code.gameFiles"));
const own = computed(() => {
  if (THIS_WINDOW === "game") return game.value;
  if (THIS_WINDOW === "external") return externals.value;

  return folderPlace.value ? [folderPlace.value] : [];
});

const hasSidebar = layout === "full" || layout === "files";
const sidebarWidth = useSavedPixelSize(splitter, 0, "pmt.code.sidebarWidth", 396);
const panes = computed<SplitterItem[]>(() => [
  ...(hasSidebar
    ? [
        {
          id: "sidebar",
          slot: "sidebar",
          order: 1,
          sizeUnit: PIXELS,
          defaultSize: sidebarWidth.size(),
          minSize: 170,
          collapsible: layout === "full",
          collapsedSize: 36,
        },
      ]
    : []),
  ...(layout === "wiki" ? [] : [{ id: "editors", slot: "editors", order: 2, minSize: 33 }]),
  // The Wiki pane leaves Code while it has a window of its own, and while Visual takes the screen.
  ...((layout === "full" && editor.wiki && !isVisual.value && !windows.isPoppedOut("wiki")) ||
  layout === "wiki"
    ? [{ id: "wiki", slot: "wiki", order: 3, defaultSize: 25, minSize: 16 }]
    : []),
]);
const editorPanes = computed<SplitterItem[]>(() => [
  ...(layout === "terminal" ? [] : [{ id: "code", slot: "code", order: 1, minSize: 50 }]),
  // The terminal's own window shows the panel on the Terminal tab alone, and Visual hides the panel.
  ...(layout === "terminal" || (editor.panel && !isVisual.value)
    ? [
        {
          id: "panel",
          slot: "panel",
          order: 2,
          defaultSize: 20,
          minSize: 12,
          collapsible: layout === "full",
          collapsedSize: 0,
        },
      ]
    : []),
]);
const editorSplitter = useTemplateRef("editorSplitter");
const keepModsHeight = useKeptPixelSize(useTemplateRef("explorerSplitter"), 0);
watch(
  () => editor.panel,
  (tab) => tab && void nextTick(() => editorSplitter.value?.panelsRef.at(-1)?.expand()),
);
// The Workspace section opens as high as its header and a row for each mod, so External mods sits right under it.
const modsHeight = computed(() => {
  const row =
    FILE_TREE_DENSITY_PRESETS[settings.value("code.density") as FileTreeDensityKeyword].itemHeight;

  return Math.min(320, settings.toPixels(2.25) + workspaceRoots.value.length * row);
});
const explorerPanes = computed<SplitterItem[]>(() => [
  {
    id: "mods",
    slot: "mods",
    order: 1,
    ...(gameShown.value && gameOpen.value
      ? {
          sizeUnit: PIXELS,
          defaultSize: modsHeight.value,
          minSize: Math.min(120, modsHeight.value),
        }
      : {}),
  },
  ...(!externals.value.length
    ? []
    : externalOpen.value
      ? [{ id: "external", slot: "external", order: 2, defaultSize: 20, minSize: 10 }]
      : [foldPane("external-folded", "external", 2)]),
  ...(!gameShown.value
    ? []
    : gameOpen.value
      ? [{ id: "game", slot: "game", order: 3, minSize: 12 }]
      : [foldPane("folded", "game", 3)]),
]);
// The terminal's own window shows the Terminal tab alone. The simple interface leaves out the tabs it hides, unless
// one is the open one.
const panelTabs = computed(() =>
  PANEL.filter((tab) =>
    layout === "terminal"
      ? tab.value === "terminal"
      : tab.value === editor.panel ||
        (!settings.isHidden(tab.value) && (!("git" in tab) || git.repositories.length > 0)),
  ),
);
const panelTab = computed(() =>
  layout === "terminal"
    ? "terminal"
    : (PANEL.find((tab) => tab.value === editor.panel)?.value ?? "problems"),
);

const problemFilter = shallowRef("");
const output = useTemplateRef("output");
const { data: allSeverities } = useQuery(severitiesQuery);
const severities = computed(() =>
  (allSeverities.value ?? []).filter((severity) => severity.counts),
);
const { data: checks } = useQuery(checksQuery);
const advice = computed(
  () => new Map((checks.value ?? []).map((check) => [check.code, check.advice])),
);
// Health's report is built only while the panel shows Problems, because building it checks every mod.
const { data: report } = useQuery(() => ({
  ...reportQuery(workspace.listModIds()),
  enabled: panelTab.value === "problems" && !!editor.panel && workspace.isOpen(),
}));
const openDiagnostics = computed(listOpenDiagnostics);
const counts = computed(() =>
  countBy(
    openDiagnostics.value.flatMap(({ listed }) => listed),
    ({ diagnostic }) => diagnostic.severity,
  ),
);
// The counts are of the open files. The worst severity also shows Health's last check when that has more.
const healthWorst = computed(() => {
  const worst = severities.value[0];
  const count = (worst && report.value?.counts?.[worst.key]) ?? 0;
  if (!worst || count <= (counts.value[worst.key] ?? 0)) return null;

  return {
    label: `Health: ${count} ${worst.label.toLowerCase()}`,
    text: `${plural(count, worst.noun, worst.nouns)} in Health's last check. Open Health to see them.`,
  };
});
const rows = computed<Row[]>(() =>
  openDiagnostics.value.flatMap(({ place, listed }) => {
    const shown = listed
      .map((entry) => ({ place, ...entry }))
      .filter(({ diagnostic: { sentence, label, code } }) =>
        matchQuery(problemFilter.value, sentence, label, code, place.relativePath),
      );

    return shown.length ? [{ place, count: shown.length }, ...shown] : [];
  }),
);
watch(
  () => git.output().length,
  () => output.value?.scrollTo({ top: output.value.scrollHeight }),
  { flush: "post" },
);

const { data: status } = useQuery(() => ({
  ...gitStatusQuery(git.findRoot(editor.activeFile())),
  enabled: !!git.findRoot(editor.activeFile()),
}));
const activeModel = computed(() => findModel(editor.activeFile()?.foldedPath ?? ""));
const languageName = computed(() =>
  describeLanguage(activeModel.value?.place.language ?? "plaintext"),
);
const { mutate: saveIn } = useMutation({
  mutation: ({ model, encoding }: { model: Model; encoding: Encoding }) => save(model, encoding),
});
// The active file's encoding menu saves the file in the encoding picked.
const encodingItems = computed<DropdownMenuItem[][]>(() => {
  const model = activeModel.value;
  if (!model) return [];
  const choices = (Object.entries(ENCODINGS) as [Encoding, string][]).map(([encoding, label]) => ({
    label,
    type: "checkbox" as const,
    checked: model.encoding === encoding,
    onUpdateChecked: () => saveIn({ model, encoding }),
  }));

  return [[{ type: "label", label: "Save with encoding" }, ...choices]];
});
const groupRows = computed(() =>
  editor.layout().rows.map((row, order) => ({
    id: row.columns[0]?.id ?? String(order),
    slot: "row",
    order,
    minSize: 10,
    columns: row.columns.map((group, index) => ({
      id: group.id,
      slot: "column",
      order: index,
      minSize: 10,
      group,
    })),
  })),
);
const layoutKey = computed(() => workspaceKey(workspace.activeId(), "code.layout"));
// A row's splitter keeps its sizes under its first group's id, which never comes back once the row loses that group.
// The sizes of rows gone are removed once the saved layout has loaded.
watch(
  [() => groupRows.value.map((row) => row.id), () => editor.loaded?.part === "code"],
  ([ids, loaded]) => loaded && deleteStored(`${layoutKey.value}.`, ["rows", ...ids]),
  { immediate: true },
);
const leftFile = useQuery(() => ({
  ...fileQuery(comparing.value?.left.path ?? ""),
  enabled: !!comparing.value,
}));
const rightFile = useQuery(() => ({
  ...fileQuery(comparing.value?.right.path ?? ""),
  enabled: !!comparing.value,
}));
const side = computed(() => editor.activeTab()?.side);
const { data: indentation } = useQuery(() => ({
  ...indentationQuery(activeModel.value?.place.path ?? ""),
  enabled: !side.value && !!activeModel.value,
}));

/** foldPane returns an explorer pane folded to its header, which is 2rem tall at the app's scale. */
function foldPane(id: string, slot: string, order: number): SplitterItem {
  const size = settings.toPixels(2);

  return { id, slot, order, sizeUnit: PIXELS, defaultSize: size, minSize: size, maxSize: size };
}

/** show opens a place from the explorer, in a preview tab or a pinned one. */
function show(place: Place, preview: boolean): void {
  editor.show(place, undefined, preview ? "explorer" : "navigate");
}

/** choosePanelTab shows a tab of the panel. The Terminal tab brings the terminal's own window to the front if open. */
function choosePanelTab(value: string): void {
  if (layout !== "full") return;
  if (value === "terminal" && windows.isPoppedOut("terminal")) windows.showWindow("terminal");
  else editor.panel = value;
}

/** popOutTerminal puts the terminal in a window of its own, and shows Problems here. */
function popOutTerminal(): void {
  windows.popOut("terminal");
  editor.panel = "problems";
}

/** showSidebar shows a sidebar tab, unfolding the sidebar. A tab Visual hides brings Code back. */
function showSidebar(value: string): void {
  if (!modeTabs.value.some((tab) => tab.value === value)) editor.mode = "code";
  sidebar.value = value;
  splitter.value?.panelsRef[0]?.expand();
}

/** choose shows a sidebar tab, or folds the sidebar when its open tab is chosen again. */
function choose(value: string, collapsed: boolean, collapse: () => void): void {
  if (!collapsed && shownSidebar.value === value) collapse();
  else showSidebar(value);
}

/** toggleProblems shows the panel on Problems, or closes it if it shows Problems already. */
function toggleProblems(): void {
  if (editor.panel === "problems" && !isVisual.value) editor.panel = "";
  else editor.showPanel("problems");
}

/** togglePanel shows the panel, or closes it if it shows. */
function togglePanel(): void {
  if (editor.panel && !isVisual.value) editor.panel = "";
  else editor.showPanel(editor.panel || "problems");
}

/** toggleWiki shows the Wiki pane, or closes it if it shows. */
function toggleWiki(): void {
  if (editor.wiki && !isVisual.value) editor.wiki = false;
  else editor.showWiki();
}

/** listOpenDiagnostics lists the editor's and Health's diagnostics of each file open in a tab, the active file first. */
function listOpenDiagnostics(): { place: Place; listed: Listed[] }[] {
  const active = editor.activeFile()?.foldedPath;
  const places = editor.listTabs().flatMap((tab) => editor.placeOf(tab.key) ?? []);
  const files = [...new Map(places.map((place) => [place.foldedPath, place])).values()];
  files.sort(
    (first, second) => Number(second.foldedPath === active) - Number(first.foldedPath === active),
  );

  return files.flatMap((place) => {
    const own = (findModel(place.foldedPath)?.diagnostics ?? []).map((diagnostic) => ({
      diagnostic,
    }));
    const listed = [...own, ...listHealthDiagnostics(place)];

    return listed.length ? [{ place, listed }] : [];
  });
}

/** listHealthDiagnostics returns Health's diagnostics of a file that the editor does not make itself. */
function listHealthDiagnostics(place: Place): Listed[] {
  const disabled = settings.value("code.checks").split(",");
  const groups = report.value
    ? [report.value.conflicts, report.value.patch, ...(report.value.mods ?? [])]
    : [];

  return groups
    .flatMap((group) => group.diagnostics ?? [])
    .filter(({ judged, code }) => !judged && !disabled.includes(code))
    .flatMap(({ code, label, severity, sentence, sites, repeats }) =>
      [...(sites ?? []), ...(repeats ?? [])]
        .filter((site) => site.place.foldedPath === place.foldedPath)
        .map(({ line, range }) => {
          // a definition's site carries its line but no range, since Go reads no file to make it
          const shown = range.startLineNumber
            ? range
            : { startLineNumber: line, startColumn: 1, endLineNumber: line, endColumn: 1 };
          const diagnostic = {
            code,
            label,
            severity,
            sentence: joinSegments(sentence),
            range: shown,
          };

          return { diagnostic, health: true as const };
        }),
    );
}

/** showDiagnostic puts the caret where a diagnostic starts. */
function showDiagnostic(place: Place, { startLineNumber, startColumn }: Diagnostic["range"]): void {
  editor.show(place, { lineNumber: startLineNumber, column: startColumn }, "navigate");
}

/** describeSeverity says how many diagnostics of a severity the open files have, as "2 errors in the open files". */
function describeSeverity({ key, noun, nouns }: SeverityRow): string {
  return `${plural(counts.value[key] ?? 0, noun, nouns)} in the open files`;
}

/** describePlace returns the label of a file in the compare. */
function describePlace(place: Place): string {
  return `${workspace.originName(place.origin)} · ${place.relativePath}`;
}

/** collapseAll folds every folder of both explorers. */
function collapseAll(): void {
  modTree.value?.collapseAll();
  externalTree.value?.collapseAll();
  gameTree.value?.collapseAll();
}
</script>

<template>
  <div class="flex h-full min-h-0">
    <DefineFilterButton v-slot="{ tree }">
      <UTooltip text="Filter files">
        <UButton
          icon="i-lucide-list-filter"
          variant="ghost"
          size="xs"
          square
          :color="filtering[tree] ? 'primary' : 'neutral'"
          aria-label="Filter files"
          :aria-pressed="filtering[tree]"
          @click="filtering[tree] = !filtering[tree]"
        />
      </UTooltip>
    </DefineFilterButton>
    <USplitter
      ref="splitter"
      :items="panes"
      class="min-w-0 flex-1"
      @layout="hasSidebar && sidebarWidth.keep($event)"
      @dragging="sidebarWidth.save"
    >
      <template #sidebar="{ collapsed, collapse }">
        <SidePanel
          v-if="layout === 'full'"
          :tabs="tabs"
          :shown="shownSidebar"
          :collapsed="collapsed"
          class="text-(length:--code-ui-font)"
          @choose="choose($event, collapsed, collapse)"
        >
          <template #actions>
            <span id="sidebar-actions" class="contents" />
            <UTooltip v-if="shownSidebar === 'explorer'" text="Collapse all">
              <UButton
                icon="i-lucide-chevrons-down-up"
                variant="ghost"
                square
                :ui="{ leadingIcon: 'size-4.5' }"
                aria-label="Collapse all"
                @click="collapseAll"
              />
            </UTooltip>
          </template>
          <!-- The explorer turns invisible, not hidden, behind another view, so its splitter keeps its height. -->
          <div class="relative flex min-h-0 flex-1 flex-col">
            <USplitter
              v-if="roots"
              ref="explorerSplitter"
              :items="explorerPanes"
              orientation="vertical"
              :disabled="!gameOpen && !(externals.length && externalOpen)"
              auto-save-id="pmt.code.explorer"
              class="absolute inset-0 py-1"
              :class="shownSidebar !== 'explorer' && 'invisible'"
              @layout="keepModsHeight"
            >
              <template #mods>
                <div class="flex min-h-0 min-w-0 flex-1 flex-col">
                  <div
                    class="flex h-7 shrink-0 items-center gap-1 ps-2.5 pe-1 text-11 font-semibold whitespace-nowrap text-toned"
                  >
                    Workspace<span class="ms-1 font-normal text-dimmed">{{
                      plural(modCount, "mod")
                    }}</span>
                    <span class="grow" />
                    <FilterButton tree="mods" />
                    <AddModMenu>
                      <UTooltip text="Add a mod">
                        <UButton
                          icon="i-lucide-plus"
                          variant="ghost"
                          size="xs"
                          square
                          aria-label="Add a mod"
                        />
                      </UTooltip>
                    </AddModMenu>
                  </div>
                  <p v-if="!modCount" class="px-2.5 py-1 text-12 text-dimmed">
                    No mods yet. Add one with +.
                  </p>
                  <ExplorerTree
                    ref="modTree"
                    v-model:filtering="filtering.mods"
                    :roots="workspaceRoots"
                    @open="show"
                  />
                </div>
              </template>
              <template #external>
                <div class="flex min-h-0 min-w-0 flex-1 flex-col">
                  <div class="flex h-8 shrink-0 items-center border-t border-default pe-1">
                    <button
                      type="button"
                      class="flex h-8 min-w-0 flex-1 cursor-pointer items-center gap-1 ps-1.5 text-11 font-semibold whitespace-nowrap text-toned hover:text-highlighted"
                      :aria-expanded="externalOpen"
                      @click="externalOpen = !externalOpen"
                    >
                      <UIcon
                        :name="externalOpen ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
                        class="size-3.5 shrink-0"
                      />External mods<span class="ms-1 truncate font-normal text-dimmed"
                        >read only</span
                      >
                    </button>
                    <UTooltip text="Open in its own window">
                      <UButton
                        icon="i-lucide-app-window"
                        variant="ghost"
                        size="xs"
                        square
                        aria-label="Open in its own window"
                        @click="windows.popOut('external')"
                      />
                    </UTooltip>
                  </div>
                  <div
                    v-if="windows.isPoppedOut('external')"
                    v-show="externalOpen"
                    class="flex flex-col gap-2 px-3 py-1.5 text-12 text-dimmed"
                  >
                    In its own window.
                    <div class="flex gap-1.5">
                      <UButton
                        label="Bring back"
                        size="xs"
                        variant="soft"
                        @click="windows.closeOther('external')"
                      />
                      <UButton
                        label="Show window"
                        size="xs"
                        variant="ghost"
                        @click="windows.showWindow('external')"
                      />
                    </div>
                  </div>
                  <ExplorerTree
                    v-else
                    v-show="externalOpen"
                    ref="externalTree"
                    :roots="externals"
                    @open="show"
                  />
                </div>
              </template>
              <template #game>
                <div class="flex min-h-0 min-w-0 flex-1 flex-col">
                  <div class="flex h-8 shrink-0 items-center border-t border-default pe-1">
                    <button
                      type="button"
                      class="flex h-8 flex-1 cursor-pointer items-center gap-1 ps-1.5 text-11 font-semibold text-toned hover:text-highlighted"
                      :aria-expanded="gameOpen"
                      @click="gameOpen = !gameOpen"
                    >
                      <UIcon
                        :name="gameOpen ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
                        class="size-3.5"
                      />
                      Game files<span class="ms-1 truncate font-normal text-dimmed">read only</span>
                    </button>
                    <UTooltip text="Open in its own window">
                      <UButton
                        icon="i-lucide-app-window"
                        variant="ghost"
                        size="xs"
                        square
                        aria-label="Open in its own window"
                        @click="windows.popOut('game')"
                      />
                    </UTooltip>
                  </div>
                  <div
                    v-if="windows.isPoppedOut('game')"
                    v-show="gameOpen"
                    class="flex flex-col gap-2 px-3 py-1.5 text-12 text-dimmed"
                  >
                    In its own window.
                    <div class="flex gap-1.5">
                      <UButton
                        label="Bring back"
                        size="xs"
                        variant="soft"
                        @click="windows.closeOther('game')"
                      />
                      <UButton
                        label="Show window"
                        size="xs"
                        variant="ghost"
                        @click="windows.showWindow('game')"
                      />
                    </div>
                  </div>
                  <ExplorerTree
                    v-else
                    v-show="gameOpen"
                    ref="gameTree"
                    :roots="game"
                    @open="show"
                  />
                </div>
              </template>
            </USplitter>
            <SearchView v-show="shownSidebar === 'search'" />
            <SourceControlView v-if="shownSidebar === 'git'" />
            <EntriesView v-if="shownSidebar === 'entries'" />
          </div>
        </SidePanel>
        <aside
          v-else
          class="flex min-h-0 min-w-0 flex-1 flex-col border-e border-default bg-muted pb-1"
        >
          <div
            class="flex h-7 shrink-0 items-center gap-1 ps-2.5 pe-1 text-11 font-semibold whitespace-nowrap text-toned"
          >
            {{ windows.describeWindow(THIS_WINDOW) }}
            <span class="grow" />
            <FilterButton v-if="isFolder" tree="own" />
          </div>
          <ExplorerTree v-model:filtering="filtering.own" :roots="own" @open="show" />
        </aside>
      </template>
      <template #editors>
        <USplitter
          ref="editorSplitter"
          :items="editorPanes"
          orientation="vertical"
          auto-save-id="pmt.code.editors"
          class="min-w-0 flex-1"
          @collapse="(index) => editorPanes[index]?.id === 'panel' && (editor.panel = '')"
        >
          <template #code>
            <EditorGroup v-if="visualGroup" :group="visualGroup" active />
            <div v-else class="flex min-h-0 min-w-0 flex-1">
              <USplitter
                :items="groupRows"
                orientation="vertical"
                :auto-save-id="`${layoutKey}.rows`"
                class="min-h-0 min-w-0 flex-1"
              >
                <template #row="{ item: row }">
                  <USplitter
                    :key="row.id"
                    :items="row.columns"
                    :auto-save-id="`${layoutKey}.${row.id}`"
                    class="min-h-0 min-w-0 flex-1"
                  >
                    <template #column="{ item: column }">
                      <EditorGroup
                        :group="column.group"
                        :active="column.group.id === editor.activeGroup()?.id"
                      />
                    </template>
                  </USplitter>
                </template>
              </USplitter>
            </div>
          </template>
          <template #panel>
            <div class="flex min-h-0 min-w-0 flex-1 flex-col border-t border-default bg-muted">
              <div
                class="flex h-8 shrink-0 items-center gap-0.5 border-b border-default ps-2 pe-1.5"
              >
                <UTabs
                  :model-value="panelTab"
                  :items="panelTabs"
                  :content="false"
                  variant="link"
                  size="sm"
                  @update:model-value="choosePanelTab(String($event))"
                >
                  <template #trailing="{ item }">
                    <template v-if="item.value === 'problems'">
                      <template v-for="severity in severities" :key="severity.key">
                        <UTooltip v-if="counts[severity.key]" :text="describeSeverity(severity)">
                          <UBadge
                            :label="String(counts[severity.key])"
                            :color="severity.color"
                            size="sm"
                            :aria-label="describeSeverity(severity)"
                          />
                        </UTooltip>
                      </template>
                    </template>
                  </template>
                </UTabs>
                <span class="grow" />
                <span id="panel-actions" class="contents" />
                <template v-if="layout === 'full'">
                  <UTooltip
                    v-if="panelTab === 'terminal'"
                    text="Open the terminal in its own window"
                  >
                    <UButton
                      icon="i-lucide-app-window"
                      variant="ghost"
                      size="sm"
                      square
                      aria-label="Open the terminal in its own window"
                      @click="popOutTerminal"
                    />
                  </UTooltip>
                  <UButton
                    icon="i-lucide-x"
                    variant="ghost"
                    size="sm"
                    square
                    aria-label="Close the panel"
                    @click="editor.panel = ''"
                  />
                </template>
              </div>
              <div class="flex min-h-0 flex-1 flex-col bg-muted text-(length:--code-ui-font)">
                <template v-if="panelTab === 'problems'">
                  <Teleport defer to="#panel-actions">
                    <UInput
                      v-model="problemFilter"
                      placeholder="Filter problems"
                      size="xs"
                      class="w-50"
                      icon="i-lucide-filter"
                    />
                    <UButton
                      label="Open in Health"
                      variant="ghost"
                      size="xs"
                      :to="{ name: 'health', params: { id } }"
                    />
                  </Teleport>
                  <UScrollArea
                    v-if="rows.length"
                    v-slot="{ item }"
                    :items="rows"
                    :virtualize="{ estimateSize: settings.toPixels(1.5) }"
                    class="min-h-0 flex-1 py-1"
                  >
                    <!-- The row's tooltip holds its whole sentence, so the sentence takes no title. -->
                    <UTooltip
                      v-if="'diagnostic' in item"
                      :content="{ side: 'top', align: 'start' }"
                      :ui="{ content: 'h-auto bg-elevated shadow-lg ring-accented' }"
                    >
                      <DiagnosticRow
                        dense
                        class="ps-7.5"
                        :severity="item.diagnostic.severity"
                        :sentence="item.diagnostic.sentence"
                        @open="showDiagnostic(item.place, item.diagnostic.range)"
                      >
                        <template #sentence>{{ item.diagnostic.sentence }}</template>
                        <template #trailing>
                          <span class="shrink-0 text-11 text-dimmed">{{
                            item.diagnostic.label
                          }}</span>
                          <span class="shrink-0 font-mono text-11 text-dimmed">
                            {{ item.diagnostic.range.startLineNumber }}:{{
                              item.diagnostic.range.startColumn
                            }}
                          </span>
                          <UBadge
                            v-if="item.health"
                            label="Health"
                            color="neutral"
                            variant="subtle"
                            size="sm"
                            class="shrink-0"
                          />
                          <UTooltip v-if="agent.current" :text="`Fix with ${agent.current.name}`">
                            <UButton
                              icon="i-lucide-sparkles"
                              variant="ghost"
                              size="xs"
                              square
                              class="shrink-0"
                              :aria-label="`Fix with ${agent.current.name}`"
                              @click.stop="agent.ask(toFixPrompt(item.place, [item.diagnostic]))"
                            />
                          </UTooltip>
                        </template>
                      </DiagnosticRow>
                      <template #content>
                        <div class="flex max-w-120 flex-col gap-1 py-0.5 text-12 whitespace-normal">
                          <span>{{ item.diagnostic.sentence }}</span>
                          <span v-if="advice.get(item.diagnostic.code)"
                            ><span class="text-dimmed">What to do:</span>
                            {{ advice.get(item.diagnostic.code) }}</span
                          >
                        </div>
                      </template>
                    </UTooltip>
                    <div
                      v-else
                      class="flex h-6 items-center gap-1.5 px-3 text-12 font-medium whitespace-nowrap text-highlighted"
                    >
                      <OriginChip :origin="item.place.origin" dot />
                      <span class="truncate">{{ item.place.relativePath }}</span>
                      <span class="text-11 font-normal text-dimmed">{{ item.count }}</span>
                    </div>
                  </UScrollArea>
                  <p v-else class="px-3 py-2 text-12 text-dimmed">
                    {{
                      problemFilter
                        ? "No problem matches the filter."
                        : "No problems in the open files."
                    }}
                  </p>
                </template>
                <TerminalPanel v-else-if="panelTab === 'terminal'" />
                <div
                  v-else
                  ref="output"
                  class="min-h-0 flex-1 overflow-y-auto px-3 py-1.5 font-mono text-11"
                >
                  <pre
                    v-for="(line, index) in git.output()"
                    :key="index"
                    class="pb-0.5 whitespace-pre-wrap text-toned"
                    >{{ line }}
    </pre>
                  <p v-if="!git.output().length" class="font-sans text-12 text-dimmed">
                    The output of git shows here.
                  </p>
                </div>
              </div>
            </div>
          </template>
        </USplitter>
      </template>
      <template #wiki>
        <!-- In a window of its own, the Wiki pane follows Code's active file. -->
        <WikiPane
          :place="(layout === 'wiki' ? windows.codeFile : editor.activeFile()) ?? null"
          class="min-w-0 flex-1"
        />
      </template>
    </USplitter>
    <Teleport v-if="!['terminal', 'wiki'].includes(layout) && visible" defer to="#status-start">
      <UTooltip
        v-for="severity in severities"
        :key="severity.key"
        :text="describeSeverity(severity)"
      >
        <button
          :class="STATUS_ITEM"
          :aria-label="describeSeverity(severity)"
          @click="toggleProblems"
        >
          <!-- Inside the button, so that its hover does not take the color. -->
          <span class="contents" :class="`text-${severity.color}`">
            <UIcon :name="severity.icon" class="size-3" />{{ counts[severity.key] ?? 0 }}
          </span>
        </button>
      </UTooltip>
      <UTooltip v-if="healthWorst" :text="healthWorst.text">
        <RouterLink
          :to="{ name: 'health', params: { id } }"
          :class="STATUS_ITEM"
          :aria-label="healthWorst.text"
        >
          <UIcon :name="PAGES.health.icon" class="size-3" />{{ healthWorst.label }}
        </RouterLink>
      </UTooltip>
      <button v-if="status" :class="STATUS_ITEM" @click="showSidebar('git')">
        <UIcon name="i-lucide-git-branch" class="size-3" />{{ status.branch || "detached HEAD" }}
        <template v-if="status.upstream">
          <UIcon name="i-lucide-arrow-down-up" class="size-3" />{{ status.ahead }} up,
          {{ status.behind }} down
        </template>
      </button>
    </Teleport>
    <Teleport v-if="!['terminal', 'wiki'].includes(layout) && visible" defer to="#status-end">
      <span v-if="side">{{ COMPARES[side] }}</span>
      <template v-else-if="activeModel">
        <span>Ln {{ activeModel.caret.line }}, Col {{ activeModel.caret.column }}</span>
        <span v-if="indentation">{{ indentation }}</span>
        <span>{{ languageName }}</span>
        <span v-if="activeModel.place.readOnly">{{
          ENCODINGS[activeModel.encoding] ?? activeModel.encoding
        }}</span>
        <UDropdownMenu v-else :items="encodingItems" :content="{ side: 'top', align: 'end' }">
          <button type="button" :class="STATUS_ITEM">
            {{ ENCODINGS[activeModel.encoding] ?? activeModel.encoding }}
          </button>
        </UDropdownMenu>
      </template>
    </Teleport>
    <UModal :open="!!comparing" title="Compare" fullscreen @update:open="comparing = undefined">
      <template #body>
        <div
          v-if="comparing"
          class="flex h-full min-h-0 flex-col overflow-hidden rounded-lg border border-default"
        >
          <p
            v-if="leftFile.isPending.value || rightFile.isPending.value"
            class="p-4 text-12 text-dimmed"
          >
            Reading the two files…
          </p>
          <p
            v-else-if="leftFile.error.value || rightFile.error.value"
            class="p-4 text-12 text-dimmed"
          >
            {{ describePlace(leftFile.error.value ? comparing.left : comparing.right) }} could not
            be read.
          </p>
          <CompareView
            v-else-if="leftFile.data.value && rightFile.data.value"
            :key="`${comparing.left.foldedPath} ${comparing.right.foldedPath}`"
            :left="leftFile.data.value.text.text"
            :right="rightFile.data.value.text.text"
            :left-path="comparing.left.path"
            :right-path="comparing.right.path"
            :language="comparing.right.language"
            :left-label="describePlace(comparing.left)"
            :right-label="describePlace(comparing.right)"
          />
        </div>
      </template>
    </UModal>
  </div>
</template>
