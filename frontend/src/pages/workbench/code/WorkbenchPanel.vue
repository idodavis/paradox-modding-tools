<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref, useTemplateRef } from "vue";
import { useRouter } from "vue-router";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { findPartWindow, makePartWindow } from "@/app/windows";
import AppWindowPlaceholder from "@/components/AppWindowPlaceholder.vue";
import FindingSentence from "@/components/FindingSentence.vue";
import SeverityIcon from "@/components/SeverityIcon.vue";
import { formatNumber, joinSentence } from "@/lib/format";
import { appWindowsQuery, useOpenAppWindow } from "@/queries/app";
import { gitOutputQuery, gitStatusQuery } from "@/queries/git";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import type { FileFinding, FindingList } from "@services/editor";

import WorkbenchPanelTerminal from "./WorkbenchPanelTerminal.vue";

const { findingList, aloneView = "" } = defineProps<{
  /** The findings of the open files, and undefined until Go has told them. */
  findingList: FindingList | undefined;
  /** The one view the panel has in an app window it has to itself, and "" for all of them. */
  aloneView?: string;
}>();

const emit = defineEmits<{
  open: [site: Site, isPreview: boolean];
  /** The user closes the panel, or brings the one alone back into the main window. */
  close: [];
}>();

const router = useRouter();
const { workspaceId, describePath } = useOpenedWorkspace();
const workbenchStore = useWorkbenchStore();

/** A view of the panel, which its tab shows. */
interface PanelView {
  name: string;
  label: string;
  /** Whether it is listed only while a folder of the workspace is in a git repository. */
  needsRepository?: boolean;
}

const PANEL_VIEWS: PanelView[] = [
  { name: "problems", label: "Problems" },
  { name: "gitOutput", label: "Git output", needsRepository: true },
  { name: "terminal", label: "Terminal" },
];

const { data: gitStatus } = useQuery(() => ({
  ...gitStatusQuery,
  enabled: workspaceId.value !== "",
}));
const tabs = computed(() => {
  const hasRepository = (gitStatus.value?.repositories.length ?? 0) > 0;

  return PANEL_VIEWS.filter((view) => hasRepository || !view.needsRepository).map((view) => ({
    label: view.label,
    value: view.name,
  }));
});
const shownView = computed(
  () =>
    aloneView ||
    (tabs.value.find((tab) => tab.value === workbenchStore.panelView)?.value ?? "problems"),
);
const { data: gitOutput } = useQuery(() => ({
  ...gitOutputQuery,
  enabled: shownView.value === "gitOutput",
}));

/** How a severity is drawn: the color of its chip on the tab, and of a file's dot. */
interface SeverityDisplay {
  color: "error" | "warning" | "info";
  dot: string;
}

// The tab of Problems has a chip for each severity the open files have findings of, and a file's
// row a dot of its worst.
const SEVERITY_DISPLAYS: Record<string, SeverityDisplay> = {
  critical: { color: "error", dot: "bg-error" },
  error: { color: "error", dot: "bg-error" },
  warning: { color: "warning", dot: "bg-warning" },
  info: { color: "info", dot: "bg-info" },
};
const severityCounts = computed(() =>
  (findingList?.severities ?? [])
    .map((severity) => ({
      key: severity.key ?? "",
      label: severity.label,
      count: findingList?.tally?.[severity.key ?? ""] ?? 0,
    }))
    .filter((counted) => counted.count > 0),
);

// The terminal shows in its own app window while that is open, which brings it back by closing.
const { data: appWindows } = useQuery(appWindowsQuery);
const { mutate: openAppWindow } = useOpenAppWindow();
const terminal = useTemplateRef("terminal");
const isTerminalElsewhere = computed(
  () => aloneView === "" && findPartWindow(appWindows.value ?? [], "terminal") !== undefined,
);

function openTerminalWindow() {
  const { fullPath } = router.resolve({
    name: "workbench",
    query: { explorer: "none", alone: "terminal" },
  });

  openAppWindow({ appWindow: makePartWindow("terminal", fullPath) });
}

/** A row of Problems: a file with its findings below it, or one of those. */
interface ListedItem extends TreeItem {
  id: string;
  children?: ListedItem[];
  /** How many findings a file's row holds, in words. */
  count?: string;
  /** The class of a file's dot, in the color of its worst severity. */
  dot?: string;
  finding?: FileFinding;
}

const filter = ref("");

// A file is named by its path below its root. The severities are listed the worst first.
function makeFileItem(path: string, findings: FileFinding[]): ListedItem {
  const worst = findingList?.severities?.find((severity) =>
    findings.some((finding) => finding.severity === severity.key),
  );

  return {
    id: path,
    label: describePath(path)?.relativePath ?? path,
    count: formatNumber(findings.length),
    dot: SEVERITY_DISPLAYS[worst?.key ?? ""]?.dot ?? "bg-info",
    children: findings.map((finding, position) => ({
      id: JSON.stringify([path, position]),
      finding,
      onSelect: (selectEvent) => {
        const site = finding.sites?.at(0);
        if (site !== undefined) {
          // The second click of a double click keeps the tab.
          emit("open", site, selectEvent.detail.originalEvent.detail < 2);
        }
      },
    })),
  };
}

// Each finding stands under the file of its first site: its other sites are the copies it names.
const items = computed(() => {
  const typed = filter.value.trim().toLowerCase();
  const shown = (findingList?.findings ?? []).filter(
    (finding) =>
      finding.sites?.length &&
      `${joinSentence(finding.sentence)} ${finding.title} ${finding.sites[0]?.path}`
        .toLowerCase()
        .includes(typed),
  );

  return [...Map.groupBy(shown, (finding) => finding.sites?.at(0)?.path ?? "")].map(
    ([path, findings]) => makeFileItem(path, findings),
  );
});
const emptyWords = computed(() =>
  filter.value.trim() === "" ? "No problems in the open files." : "Nothing fits.",
);

// Every file's findings show until its row is folded.
const foldedPaths = ref<string[]>([]);
const expanded = computed(() =>
  items.value.map((item) => item.id).filter((path) => !foldedPaths.value.includes(path)),
);

function setExpanded(paths: string[]) {
  foldedPaths.value = items.value.map((item) => item.id).filter((path) => !paths.includes(path));
}
</script>

<template>
  <section class="flex h-full min-h-0 w-full min-w-0 flex-col border-t border-default bg-default">
    <header class="flex h-9 shrink-0 items-center gap-1.5 border-b border-default px-1.5">
      <UTabs
        v-if="aloneView === ''"
        :content="false"
        :items="tabs"
        :model-value="shownView"
        variant="link"
        @update:model-value="workbenchStore.showPanelView(String($event))"
      >
        <template #trailing="{ item }">
          <template v-if="item.value === 'problems'">
            <UBadge
              v-for="counted in severityCounts"
              :key="counted.key"
              class="tabular-nums"
              :color="SEVERITY_DISPLAYS[counted.key]?.color ?? 'info'"
              :label="formatNumber(counted.count)"
              size="sm"
              :title="`${counted.label}: ${formatNumber(counted.count)}`"
            />
          </template>
        </template>
      </UTabs>
      <span class="flex-1" />
      <UButton
        v-if="shownView === 'terminal' && !isTerminalElsewhere"
        :disabled="!terminal?.canSendFile"
        icon="i-lucide-at-sign"
        label="Send the file to the shell"
        size="xs"
        variant="ghost"
        @click="terminal?.sendActiveFile()"
      />
      <UInput
        v-if="shownView === 'problems'"
        v-model="filter"
        class="w-56"
        icon="i-lucide-list-filter"
        placeholder="Filter problems"
        size="xs"
      />
      <UButton
        v-if="aloneView !== ''"
        icon="i-lucide-app-window"
        label="Back into the main window"
        size="xs"
        variant="ghost"
        @click="emit('close')"
      />
      <template v-else>
        <UButton
          v-if="shownView === 'terminal' && !isTerminalElsewhere"
          aria-label="Open the terminal in its own window"
          icon="i-lucide-app-window"
          size="xs"
          square
          title="Open the terminal in its own window"
          variant="ghost"
          @click="openTerminalWindow"
        />
        <UButton
          aria-label="Close the panel"
          icon="i-lucide-x"
          size="xs"
          square
          title="Close the panel"
          variant="ghost"
          @click="emit('close')"
        />
      </template>
    </header>
    <template v-if="shownView === 'terminal'">
      <AppWindowPlaceholder v-if="isTerminalElsewhere" name="terminal" />
      <WorkbenchPanelTerminal
        v-else
        ref="terminal"
        :is-alone="aloneView !== ''"
        @open="emit('open', $event, false)"
      />
    </template>
    <template v-else-if="shownView === 'gitOutput'">
      <p v-if="!gitOutput?.length" class="px-3 py-2 text-12 text-dimmed">
        What git writes while it works shows here.
      </p>
      <pre v-else class="min-h-0 flex-1 overflow-auto p-3 font-mono text-12 text-toned">{{
        gitOutput.join("\n")
      }}</pre>
    </template>
    <p v-else-if="items.length === 0" class="px-3 py-2 text-12 text-dimmed">{{ emptyWords }}</p>
    <UTree
      v-else
      class="min-h-0 flex-1 py-1"
      :expanded="expanded"
      :get-key="(item) => item.id"
      :items="items"
      :ui="{ linkLabel: 'flex min-w-0 flex-1 items-center gap-2' }"
      virtualize
      @update:expanded="setExpanded"
    >
      <template #item-leading="{ item }">
        <SeverityIcon v-if="item.finding" class="ms-4" :severity="item.finding.severity" />
        <span v-else class="size-2 shrink-0 rounded-full" :class="item.dot" />
      </template>
      <template #item-label="{ item }">
        <template v-if="item.finding">
          <FindingSentence class="shrink-0" :sentence="item.finding.sentence ?? []" />
          <code class="min-w-0 truncate font-mono text-dimmed">{{ item.finding.lines?.[0] }}</code>
        </template>
        <template v-else>
          <span class="truncate font-medium text-highlighted">{{ item.label }}</span>
          <span class="text-dimmed tabular-nums">{{ item.count }}</span>
        </template>
      </template>
      <template #item-trailing="{ item }">
        <template v-if="item.finding?.sites?.[0]">
          <span class="truncate">{{ item.finding.title }}</span>
          <span class="shrink-0 font-mono tabular-nums">
            {{ item.finding.sites[0].range.startLineNumber }}:{{
              item.finding.sites[0].range.startColumn
            }}
          </span>
        </template>
      </template>
    </UTree>
  </section>
</template>
