<!-- The Code page: the sidebar, the editors, the bottom panel and the Wiki pane. A pop-out shows some of them. -->
<script setup lang="ts">
import { computed, nextTick, shallowRef, useTemplateRef, watch } from "vue";
import { useMutation, useQuery } from "@pinia/colada";
import { useEventBus, useEventListener, useLocalStorage } from "@vueuse/core";
import { countBy } from "es-toolkit";
import type { DropdownMenuItem, SplitterItem } from "@nuxt/ui";

import { step } from "@/app/commands";
import { PAGES, useShown } from "@/app/pages";
import { THIS_ROW } from "@/app/windows";
import CompareView from "@/components/CompareView.vue";
import DiagnosticRow from "@/components/DiagnosticRow.vue";
import OriginChip from "@/components/OriginChip.vue";
import SidePanel from "@/components/SidePanel.vue";
import { STATUS_ITEM } from "@/components/StatusFacts.vue";
import { joinSegments, matchQuery, plural } from "@/lib/format";
import { describeLanguage, findLanguage } from "@/lib/language";
import { useSavedPixelSize } from "@/lib/splitter";
import { deleteStored, workspaceKey } from "@/lib/storage";
import { indentationQuery } from "@/queries/editor";
import { gitStatusQuery } from "@/queries/git";
import { checksQuery, reportQuery, severitiesQuery } from "@/queries/health";
import { fileQuery } from "@/queries/workspace";
import { toFixPrompt, useAgentStore } from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { nameBranch, useGitStore } from "@/stores/git";
import { useSearchStore, type References } from "@/stores/search";
import { useSettingsStore } from "@/stores/settings";
import { useTerminalStore, type ShellStart } from "@/stores/terminal";
import { useChip } from "@/stores/toolView";
import { COMMAND_BUS, useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";
import { Encoding } from "@internal/files/models";
import type { Diagnostic } from "@internal/engine/jomini/models";
import type { SeverityRow } from "@services/health/models";
import type { Chip } from "@services/mcp/models";
import type { Place } from "@services/workspace/models";

import CoatDialog from "./visual/CoatDialog.vue";
import SaveDdsModal from "./SaveDdsModal.vue";
import EditorGroup from "./EditorGroup.vue";
import ExplorerView from "./ExplorerView.vue";
import SearchView from "./SearchView.vue";
import SourceControlView from "./SourceControlView.vue";
import TabSwitcher from "./TabSwitcher.vue";
import TerminalPanel from "./terminal/TerminalPanel.vue";
import WikiPane from "./WikiPane.vue";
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
const SIDEBAR = [
  { value: "explorer", icon: "i-lucide-files", label: "Explorer" },
  { value: "search", icon: "i-lucide-search", label: "Search" },
  { value: "git", icon: "i-lucide-git-compare", label: "Source Control" },
];
const PANEL = [
  { value: "problems", label: "Problems" },
  { value: "output", label: "Git Output", git: true }, // shown only while a folder of the workspace is in a repository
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
const explorer = useTemplateRef("explorer");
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

  if (command === "editor.toggleWiki") editor.wiki = !editor.wiki;
  if (command === "editor.togglePanel") editor.panel = editor.panel ? "" : "problems";
  if (command === "editor.toggleProblems") togglePanel("problems");
  if (command === "terminal.toggle" && layout === "full") {
    togglePanel("terminal");
    if (editor.panel) useTerminalStore().focusNext();
    else editor.focus();
  }

  if (command === "explorer.show") showSidebar("explorer");
  if (command === "visual.newCoat") void coatDialog.open();
  if (command === "image.saveDds") {
    const active = editor.activeFile();
    if (active) void saveDds.open({ place: active });
  }

  if (command === "explorer.reveal") {
    showSidebar("explorer");
    void nextTick(() => explorer.value?.reveal());
  }

  if (command === "explorer.collapseAll" || command === "explorer.expandAll") {
    showSidebar("explorer");
    void nextTick(() => explorer.value?.turnAll(command === "explorer.expandAll"));
  }

  if (command === "terminal.sendFile") {
    if (layout === "full") editor.panel = "terminal";
    useTerminalStore().sendFile();
  }

  if (command === "terminal.open") void openTerminal(payload as ShellStart);
});
// The mouse's back and forward buttons go where Go back and Go forward do.
useEventListener(document, "mouseup", (event) => {
  if (!visible.value || (event.button !== MOUSE_BACK && event.button !== MOUSE_FORWARD)) return;
  event.preventDefault();
  step(event.button === MOUSE_BACK ? -1 : 1);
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
  // The Wiki pane leaves Code while it has a window of its own.
  ...((layout === "full" && editor.wiki && !windows.isPoppedOut("wiki")) || layout === "wiki"
    ? [{ id: "wiki", slot: "wiki", order: 3, defaultSize: 25, minSize: 16 }]
    : []),
]);
const editorPanes = computed<SplitterItem[]>(() => [
  ...(layout === "terminal" ? [] : [{ id: "code", slot: "code", order: 1, minSize: 50 }]),
  // The terminal's own window shows the panel on the Terminal tab alone.
  ...(layout === "terminal" || editor.panel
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
watch(
  () => editor.panel,
  (tab) => tab && void nextTick(() => editorSplitter.value?.panelsRef.at(-1)?.expand()),
);
// The terminal's own window shows the Terminal tab alone.
const panelTabs = computed(() =>
  PANEL.filter((tab) =>
    layout === "terminal"
      ? tab.value === "terminal"
      : tab.value === editor.panel || !("git" in tab) || git.repositories.length > 0,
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
  [output, () => git.output()],
  () => output.value?.scrollTo({ top: output.value.scrollHeight }),
  { flush: "post" },
);

const { data: status } = useQuery(() => ({
  ...gitStatusQuery(git.findRoot(editor.activeFile())),
  enabled: !!git.findRoot(editor.activeFile()),
}));
const activeModel = computed(() => findModel(editor.activeFile()?.foldedPath ?? ""));
const languageName = computed(() => describeLanguage(findLanguage(activeModel.value?.place)));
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

async function openTerminal(start: ShellStart): Promise<void> {
  // The panel, once shown, starts a shell of its own where none runs yet.
  await useTerminalStore().startAsync(start);
  if (layout === "full") editor.panel = "terminal";
}

/** showSidebar shows a sidebar tab, unfolding the sidebar. */
function showSidebar(value: string): void {
  sidebar.value = value;
  splitter.value?.panelsRef[0]?.expand();
}

/** choose shows a sidebar tab, or folds the sidebar when its open tab is chosen again. */
function choose(value: string, collapsed: boolean, collapse: () => void): void {
  if (!collapsed && sidebar.value === value) collapse();
  else showSidebar(value);
}

/** togglePanel shows the panel on a tab, or closes it if it shows that tab already. */
function togglePanel(value: string): void {
  editor.panel = editor.panel === value ? "" : value;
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
</script>

<template>
  <div class="flex h-full min-h-0">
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
          :tabs="SIDEBAR"
          :shown="sidebar"
          :collapsed="collapsed"
          class="text-(length:--code-ui-font)"
          @choose="choose($event, collapsed, collapse)"
        >
          <template #actions>
            <span v-show="sidebar === 'explorer'" id="explorer-actions" class="contents" />
          </template>
          <!-- The explorer's splitter needs its height behind another view too. -->
          <div class="relative flex min-h-0 flex-1 flex-col">
            <ExplorerView
              ref="explorer"
              :shown="visible && sidebar === 'explorer'"
              class="absolute inset-0"
              :class="sidebar !== 'explorer' && 'invisible'"
            />
            <SearchView v-show="sidebar === 'search'" />
            <SourceControlView v-if="sidebar === 'git'" />
          </div>
        </SidePanel>
        <aside v-else class="flex min-h-0 min-w-0 flex-1 flex-col border-e border-default bg-muted">
          <ExplorerView :shown="visible" />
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
            <div class="flex min-h-0 min-w-0 flex-1">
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
                    class="pb-0.5 whitespace-pre-wrap"
                    :class="line.startsWith('> git') ? 'text-highlighted' : 'text-toned'"
                    v-text="line"
                  />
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
          @click="togglePanel('problems')"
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
        <UIcon name="i-lucide-git-branch" class="size-3" />{{ nameBranch(status) }}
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
    <TabSwitcher />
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
            :language="findLanguage(comparing.right)"
            :left-label="describePlace(comparing.left)"
            :right-label="describePlace(comparing.right)"
          />
        </div>
      </template>
    </UModal>
  </div>
</template>
