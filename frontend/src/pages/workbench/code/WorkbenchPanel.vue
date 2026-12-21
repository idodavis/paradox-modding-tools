<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import { useSettings } from "@/app/useSettings";
import FindingSentence from "@/components/FindingSentence.vue";
import FindingTally from "@/components/FindingTally.vue";
import SeverityIcon from "@/components/SeverityIcon.vue";
import SiteRow from "@/components/SiteRow.vue";
import { formatNumber, joinSentence } from "@/lib/format";
import { describePath } from "@/lib/origin";
import { rootsQuery } from "@/queries/workspace";
import type { Site } from "@internal/document";
import type { FileFinding, FindingList } from "@services/editor";

const { findingList } = defineProps<{
  /** The findings of the open files, and undefined until Go has told them. */
  findingList: FindingList | undefined;
}>();

const emit = defineEmits<{
  open: [site: Site, isPreview: boolean];
  close: [];
}>();

const { openWorkspace } = useSettings();
const { data: roots } = useQuery(rootsQuery);

/** A row of Problems: a file with its findings below it, or one of those. */
interface ListedItem extends TreeItem {
  id: string;
  children?: ListedItem[];
  /** How many findings a file's row holds. */
  words?: string;
  /** The origin color of a file's row. */
  color?: string;
  finding?: FileFinding;
}

const filter = ref("");

// A file is named by its path below its root, with its origin's color.
function makeFileItem(path: string, findings: FileFinding[]): ListedItem {
  const described =
    openWorkspace.value == null
      ? undefined
      : describePath(openWorkspace.value, roots.value ?? [], path);

  return {
    id: path,
    label: described?.relativePath ?? path,
    words: formatNumber(findings.length),
    color: described?.color,
    class: "font-medium",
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
  filter.value.trim() === ""
    ? "No problems in the open files."
    : "No problem of the open files has these words.",
);

// Every file's findings show until its row is folded.
const foldedPaths = ref<string[]>([]);
const expanded = computed(() =>
  items.value.map((item) => item.id).filter((path) => !foldedPaths.value.includes(path)),
);

function setExpanded(paths: string[]) {
  foldedPaths.value = items.value.map((item) => item.id).filter((path) => !paths.includes(path));
}

function findId(item: ListedItem) {
  return item.id;
}
</script>

<template>
  <section class="flex h-full min-h-0 w-full min-w-0 flex-col border-t border-default bg-default">
    <header
      class="flex h-9 shrink-0 items-center gap-2 border-b border-default ps-3 pe-1.5 text-12 text-muted"
    >
      <h2
        class="flex h-full items-center gap-2 border-b-2 border-primary px-2 font-medium text-highlighted"
      >
        Problems
        <FindingTally
          v-if="findingList"
          shape="chips"
          :severities="findingList.severities ?? []"
          :tally="findingList.tally ?? {}"
        />
      </h2>
      <UInput
        v-model="filter"
        class="ms-auto w-56"
        icon="i-lucide-list-filter"
        placeholder="Filter problems"
        size="xs"
      />
      <UButton
        aria-label="Close the panel"
        color="neutral"
        icon="i-lucide-x"
        size="xs"
        title="Close the panel"
        variant="ghost"
        @click="emit('close')"
      />
    </header>
    <p v-if="items.length === 0" class="p-3 text-12 text-dimmed">{{ emptyWords }}</p>
    <UTree
      v-else
      class="min-h-0 flex-1"
      color="neutral"
      :expanded="expanded"
      :get-key="findId"
      :items="items"
      size="xs"
      :ui="{
        link: 'text-(length:--panel-text-size) text-toned',
        linkLabel: 'flex min-w-0 flex-1',
        linkTrailing: 'ps-2 text-dimmed',
      }"
      virtualize
      @update:expanded="setExpanded"
    >
      <template #item-leading="{ item, expanded: isExpanded }">
        <SeverityIcon v-if="item.finding" class="ms-3.5" :severity="item.finding.severity" />
        <UIcon
          v-else
          class="size-3.5 shrink-0 text-dimmed"
          :name="isExpanded ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
        />
        <span
          v-if="item.color"
          class="h-3.5 w-0.75 shrink-0 rounded-full"
          :style="{ background: item.color }"
        />
      </template>
      <template #item-label="{ item }">
        <SiteRow
          v-if="item.finding?.sites?.[0]"
          :line="item.finding.lines?.[0] ?? ''"
          :site="item.finding.sites[0]"
        >
          <FindingSentence class="shrink-0" :sentence="item.finding.sentence ?? []" />
          <template #trailing>
            <span class="shrink-0 text-dimmed">{{ item.finding.title }}</span>
          </template>
        </SiteRow>
        <template v-else>{{ item.label }}</template>
      </template>
      <template #item-trailing="{ item }">{{ item.words }}</template>
    </UTree>
  </section>
</template>
