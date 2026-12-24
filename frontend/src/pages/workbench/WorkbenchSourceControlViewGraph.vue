<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import OriginDot from "@/components/OriginDot.vue";
import { makeCompareTab } from "@/lib/tabs";
import { commitFilesQuery, commitsQuery } from "@/queries/git";
import { useWorkbenchStore } from "@/stores/workbench";
import { GitRefType } from "@services/git";
import type { ChangedFile, Commit, Lane } from "@services/git";

import WorkbenchSourceControlViewFile from "./WorkbenchSourceControlViewFile.vue";

const { choices } = defineProps<{
  /** The repositories to pick from: each one's folder as its value, its name and its color. */
  choices: { value: string; label: string; color: string }[];
}>();

const workbenchStore = useWorkbenchStore();
const { describePath } = useOpenedWorkspace();

const isFolded = ref(false);
const pickedFolder = ref("");
const picked = computed(
  () => choices.find((choice) => choice.value === pickedFolder.value) ?? choices.at(0),
);
const folder = computed(() => picked.value?.value ?? "");

// The newest commits are listed, and more of them each time the button at the list's end asks.
const COMMITS_STEP = 200;
const limit = ref(COMMITS_STEP);
const { data: commits } = useQuery(() => ({
  ...commitsQuery({ folder: folder.value, limit: limit.value }),
  enabled: folder.value !== "" && !isFolded.value,
  placeholderData: (shownBefore) => shownBefore,
}));

// One commit at a time is open on the files it changed.
const openHash = ref("");

function pickFolder(pickedValue: string) {
  pickedFolder.value = pickedValue;
  limit.value = COMMITS_STEP;
  openHash.value = "";
}

const { data: commitFiles } = useQuery(() => ({
  ...commitFilesQuery({ folder: folder.value, hash: openHash.value }),
  enabled: openHash.value !== "",
}));

function toggle(commit: Commit) {
  openHash.value = openHash.value === commit.hash ? "" : commit.hash;
}

function openFile(commit: Commit, { path, oldPath }: ChangedFile) {
  void workbenchStore.openTab(
    makeCompareTab(
      { path: oldPath || path, revision: `${commit.hash}^` },
      { path, revision: commit.hash },
    ),
  );
}

// A row is as high as its lanes are drawn, and a lane as wide as its column.
const ROW_HEIGHT = 24;
const LANE_WIDTH = 12;
const LANE_COLORS = [
  "var(--accent)",
  "var(--blue)",
  "var(--green)",
  "var(--purple)",
  "var(--orange)",
  "var(--red)",
  "var(--link)",
];
const GIT_REF_COLORS = {
  [GitRefType.$zero]: "neutral",
  [GitRefType.GitRefBranch]: "warning",
  [GitRefType.GitRefRemoteBranch]: "info",
  [GitRefType.GitRefTag]: "neutral",
} as const;

// The lanes that go on beside the rows of a commit's files: the commit's own, and those that
// pass it or leave it.
function listLanesBeside(commit: Commit) {
  const lanes = [commit.lane, ...(commit.passing ?? []), ...(commit.leaving ?? [])];

  return [...new Map(lanes.map((lane) => [lane.column, lane])).values()];
}

const lanesWidth = computed(() => {
  const columns = (commits.value ?? []).flatMap((commit) =>
    listLanesBeside(commit).map((lane) => lane.column),
  );

  return (Math.max(0, ...columns) + 1) * LANE_WIDTH;
});

function findLaneX(lane: Lane) {
  return lane.column * LANE_WIDTH + LANE_WIDTH / 2;
}

function drawStraightLane(lane: Lane) {
  return `M ${findLaneX(lane)} 0 V ${ROW_HEIGHT}`;
}

// A lane that changes column bends between a row's edge and its middle, where the dot stands.
function drawLane(from: Lane, to: Lane, top: number) {
  const [fromX, toX] = [findLaneX(from), findLaneX(to)];
  const middle = top + ROW_HEIGHT / 4;

  return `M ${fromX} ${top} C ${fromX} ${middle}, ${toX} ${middle}, ${toX} ${top + ROW_HEIGHT / 2}`;
}
</script>

<template>
  <section class="flex min-h-0 flex-col border-t border-default">
    <header class="flex h-8 shrink-0 items-center gap-1 px-1.5 text-12">
      <UButton
        :aria-expanded="!isFolded"
        class="font-medium"
        :icon="isFolded ? 'i-lucide-chevron-right' : 'i-lucide-chevron-down'"
        label="Graph"
        size="xs"
        variant="ghost"
        @click="isFolded = !isFolded"
      />
      <USelect
        aria-label="Repository"
        class="ms-auto max-w-44"
        :items="choices"
        :model-value="folder"
        size="xs"
        variant="ghost"
        @update:model-value="pickFolder"
      >
        <template #leading>
          <OriginDot v-if="picked" :color="picked.color" />
        </template>
      </USelect>
    </header>
    <ul v-if="!isFolded" class="min-h-0 flex-1 overflow-y-auto pb-1 text-12">
      <li v-if="commits?.length === 0" class="px-3 py-1 text-dimmed">No commit yet.</li>
      <li v-for="commit in commits" :key="commit.hash">
        <button
          :aria-expanded="openHash === commit.hash"
          class="flex w-full items-center gap-2 pe-2 text-start outline-none hover:bg-accented focus-visible:bg-accented aria-expanded:bg-elevated"
          type="button"
          @click="toggle(commit)"
        >
          <svg
            class="shrink-0"
            fill="none"
            :height="ROW_HEIGHT"
            stroke-width="1.5"
            :width="lanesWidth"
          >
            <path
              v-for="lane in commit.passing"
              :key="`passing-${lane.column}`"
              :d="drawStraightLane(lane)"
              :stroke="LANE_COLORS[lane.color]"
            />
            <path
              v-for="lane in commit.joining"
              :key="`joining-${lane.column}`"
              :d="drawLane(lane, commit.lane, 0)"
              :stroke="LANE_COLORS[lane.color]"
            />
            <path
              v-for="lane in commit.leaving"
              :key="`leaving-${lane.column}`"
              :d="drawLane(commit.lane, lane, ROW_HEIGHT / 2)"
              :stroke="LANE_COLORS[lane.color]"
            />
            <circle
              :cx="findLaneX(commit.lane)"
              :cy="ROW_HEIGHT / 2"
              :fill="LANE_COLORS[commit.lane.color]"
              r="3.5"
            />
          </svg>
          <span class="min-w-1/3 flex-1 truncate text-toned">{{ commit.subject }}</span>
          <UBadge
            v-for="gitRef in commit.gitRefs"
            :key="gitRef.name"
            class="max-w-28 min-w-0"
            :color="GIT_REF_COLORS[gitRef.gitRefType]"
            :label="gitRef.name"
            size="sm"
            variant="subtle"
          />
          <code class="shrink-0 font-mono text-dimmed">{{ commit.shortHash }}</code>
        </button>
        <ul v-if="openHash === commit.hash">
          <li v-for="file in commitFiles" :key="file.path">
            <button
              class="flex w-full items-center gap-2 pe-2 outline-none hover:bg-accented focus-visible:bg-accented"
              type="button"
              @click="openFile(commit, file)"
            >
              <svg
                class="shrink-0"
                fill="none"
                :height="ROW_HEIGHT"
                stroke-width="1.5"
                :width="lanesWidth"
              >
                <path
                  v-for="lane in listLanesBeside(commit)"
                  :key="lane.column"
                  :d="drawStraightLane(lane)"
                  :stroke="LANE_COLORS[lane.color]"
                />
              </svg>
              <OriginDot class="ms-3" :color="describePath(file.path)?.color ?? ''" />
              <WorkbenchSourceControlViewFile
                :folder="folder"
                :old-path="file.oldPath"
                :path="file.path"
                :status="file.indexStatus"
              />
            </button>
          </li>
        </ul>
      </li>
      <li v-if="(commits?.length ?? 0) >= limit" class="px-1.5 pt-1">
        <UButton
          :label="`Show ${COMMITS_STEP} older commits`"
          size="xs"
          variant="ghost"
          @click="limit += COMMITS_STEP"
        />
      </li>
    </ul>
  </section>
</template>
