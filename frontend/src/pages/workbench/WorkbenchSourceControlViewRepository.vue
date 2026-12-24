<script setup lang="ts">
import type { DropdownMenuItem, TreeItem } from "@nuxt/ui";
import { computed, ref } from "vue";

import OriginDot from "@/components/OriginDot.vue";
import { formatCount, formatNumber } from "@/lib/format";
import { makeCompareTab, makeFileTab } from "@/lib/tabs";
import { describeDistance, nameGitHead, SYNC_ACTS } from "@/queries/git";
import { useWorkbenchStore } from "@/stores/workbench";
import { Act } from "@services/git";
import type { ChangedFile, Repository } from "@services/git";

import { useGitActs } from "./useGitActs";
import WorkbenchSourceControlViewBranchMenu from "./WorkbenchSourceControlViewBranchMenu.vue";
import WorkbenchSourceControlViewFile from "./WorkbenchSourceControlViewFile.vue";

const { repository, name, color } = defineProps<{
  repository: Repository;
  /** The name the repository goes by, its mods', and the origin color of the first of them. */
  name: string;
  color: string;
}>();

const emit = defineEmits<{
  /** The user asked for what git says to be read again. */
  refresh: [];
  /** The user asked for the repository's remotes. */
  showRemotes: [];
}>();

const workbenchStore = useWorkbenchStore();
const { runAct, isRunning } = useGitActs();

const isFolded = ref(false);
const gitHead = computed(() => nameGitHead(repository));

function run(act: Act) {
  void runAct(act, repository.folder);
}

// A branch that follows a remote's is synced with it. One that follows none is published to the
// repository's first remote, which is asked for where there is none.
const hasUpstream = computed(() => repository.upstream !== "");
const syncing = computed(() =>
  hasUpstream.value
    ? {
        act: Act.ActSync,
        label: `${formatNumber(repository.ahead)}↑ ${formatNumber(repository.behind)}↓`,
        title: `Pull from ${repository.upstream}, then push to it: ${describeDistance(repository)}`,
        iconName: undefined,
      }
    : {
        act: Act.ActPublish,
        label: "Publish",
        title: "Publish the branch to a remote",
        iconName: "i-lucide-cloud-upload",
      },
);

function sync() {
  const remote = repository.remotes?.at(0);

  if (!hasUpstream.value && remote === undefined) {
    emit("showRemotes");
  } else {
    void runAct(syncing.value.act, repository.folder, { target: remote?.name ?? "" });
  }
}

const menu = computed<DropdownMenuItem[][]>(() => [
  SYNC_ACTS.map(({ act, label, iconName, needsUpstream }) => ({
    label,
    icon: iconName,
    disabled: needsUpstream && !hasUpstream.value,
    onSelect: () => run(act),
  })),
  [
    { label: "Stage all", icon: "i-lucide-plus", onSelect: () => run(Act.ActAddAll) },
    { label: "Unstage all", icon: "i-lucide-minus", onSelect: () => run(Act.ActUnstageAll) },
    {
      label: "Discard all changes",
      icon: "i-lucide-undo-2",
      color: "error",
      onSelect: () => run(Act.ActDiscardAll),
    },
    ...(repository.changedFiles?.some((file) => file.hasMergeConflict)
      ? [
          {
            label: "Abort the merge…",
            icon: "i-lucide-git-merge",
            color: "error" as const,
            onSelect: () => run(Act.ActAbortMerge),
          },
        ]
      : []),
  ],
  [{ label: "Remotes…", icon: "i-lucide-server", onSelect: () => emit("showRemotes") }],
]);

/** A button of a row, which runs its act on the row's file, or on every file under a header. */
interface RowButton {
  act: Act;
  label: string;
  iconName: string;
  isDestructive?: boolean;
}

/**
 * One of the lists of changed files: git's letter of a file in it, where it is in none of the
 * others, and the revisions a file is compared between, the open text for "".
 */
interface ChangeList {
  id: string;
  label: string;
  /** The letter a file is in the list by, and none for the files with a merge conflict. */
  statusField?: "indexStatus" | "worktreeStatus";
  comparedRevisions?: [string, string];
  buttons: RowButton[];
  isHiddenEmpty: boolean;
}

// A file with a merge conflict is in neither of the two other lists: what is staged is of the
// index, and every other change of the folder.
const CHANGE_LISTS: ChangeList[] = [
  {
    id: "conflicts",
    label: "Merge conflicts",
    buttons: [{ act: Act.ActAdd, label: "Mark resolved and stage", iconName: "i-lucide-plus" }],
    isHiddenEmpty: true,
  },
  {
    id: "staged",
    label: "Staged",
    statusField: "indexStatus",
    comparedRevisions: ["HEAD", ":0"],
    buttons: [{ act: Act.ActUnstage, label: "Unstage", iconName: "i-lucide-minus" }],
    isHiddenEmpty: false,
  },
  {
    id: "changes",
    label: "Changes",
    statusField: "worktreeStatus",
    comparedRevisions: [":0", ""],
    buttons: [
      {
        act: Act.ActDiscard,
        label: "Discard the changes",
        iconName: "i-lucide-undo-2",
        isDestructive: true,
      },
      { act: Act.ActAdd, label: "Stage", iconName: "i-lucide-plus" },
    ],
    isHiddenEmpty: false,
  },
];

function listFiles({ statusField }: ChangeList) {
  return (repository.changedFiles ?? []).filter((file) =>
    statusField === undefined
      ? file.hasMergeConflict
      : !file.hasMergeConflict && file[statusField] !== "",
  );
}

/** A row of the changes: the header of one of the lists, or a file under one. */
interface ListedItem extends TreeItem {
  id: string;
  list: ChangeList;
  children?: ListedItem[];
  file?: ChangedFile;
  /** git's letter for what changed of a file's row, as its list sees it. */
  status?: string;
}

const items = computed(() =>
  CHANGE_LISTS.map((list): ListedItem => {
    const files = listFiles(list);

    return {
      id: list.id,
      list,
      children: files.map((file) => ({
        id: JSON.stringify([list.id, file.path]),
        list,
        file,
        status: list.statusField === undefined ? "U" : file[list.statusField],
        onSelect: () => openChange(file, list),
      })),
    };
  }).filter((item) => !item.list.isHiddenEmpty || item.children?.length),
);

// The commit takes what is staged, under the message typed, which goes once it is made.
const commitMessage = ref("");
const hasMessage = computed(() => commitMessage.value.trim() !== "");
const stagedCount = computed(
  () => items.value.find((item) => item.id === "staged")?.children?.length ?? 0,
);
const canCommit = computed(() => hasMessage.value && stagedCount.value > 0);
const commitMenu = computed<DropdownMenuItem[]>(() => [
  {
    label: "Commit and push",
    icon: "i-lucide-arrow-up-from-line",
    disabled: !canCommit.value || !hasUpstream.value,
    onSelect: () => void commit(Act.ActCommitAndPush),
  },
  {
    label: "Amend the last commit, under this message",
    icon: "i-lucide-pencil-line",
    disabled: !hasMessage.value || repository.headHash === "",
    onSelect: () => void commit(Act.ActAmend),
  },
  {
    label: "Amend the last commit, under its own message",
    icon: "i-lucide-file-pen",
    disabled: stagedCount.value === 0 || repository.headHash === "",
    onSelect: () => void commit(Act.ActAmendFiles),
  },
]);

async function commit(act: Act) {
  const hasRun = await runAct(act, repository.folder, {
    commitMessage: commitMessage.value.trim(),
  });

  if (hasRun) {
    commitMessage.value = "";
  }
}

function commitTyped() {
  if (canCommit.value) {
    void commit(Act.ActCommit);
  }
}

// Every list shows until its header is folded.
const foldedIds = ref<string[]>([]);
const expanded = computed(() =>
  items.value.map((item) => item.id).filter((id) => !foldedIds.value.includes(id)),
);

function setExpanded(ids: string[]) {
  foldedIds.value = items.value.map((item) => item.id).filter((id) => !ids.includes(id));
}

function describeButton(rowButton: RowButton, item: ListedItem) {
  return item.file ? rowButton.label : `${rowButton.label}, of every file`;
}

// A renamed file is staged as two paths, the old one's deletion with it.
function runButton(rowButton: RowButton, item: ListedItem) {
  const files = item.file ? [item.file] : (item.children ?? []).map((child) => child.file);

  void runAct(rowButton.act, repository.folder, {
    paths: files.flatMap((file) => {
      if (item.list.id === "staged" && file?.indexStatus === "R") {
        return [file.path, file.oldPath];
      }

      return file ? [file.path] : [];
    }),
  });
}

// A file opens compared between its list's two revisions, where the right one, the open text,
// is the disk's for a deleted file, so nothing. A file with a merge conflict, and one git does
// not track, opens as it is. The last commit has a renamed file under its old path, and the index
// under its new one.
function openChange(file: ChangedFile, { id, comparedRevisions }: ChangeList) {
  const { path } = file;
  const leftPath = id === "staged" ? file.oldPath || path : path;

  if (comparedRevisions === undefined || file.worktreeStatus === "?") {
    openFile(file);
  } else {
    const [left, right] = comparedRevisions;
    const isOnDisk = right === "" && file.worktreeStatus === "D";

    void workbenchStore.openTab(
      makeCompareTab({ path: leftPath, revision: left }, { path, revision: right, isOnDisk }),
    );
  }
}

function openFile(file: ChangedFile) {
  void workbenchStore.openTab(makeFileTab(file.path, true));
}
</script>

<template>
  <section class="flex flex-col">
    <header class="flex h-8 shrink-0 items-center gap-1 ps-1.5 pe-1 text-12">
      <UButton
        :aria-expanded="!isFolded"
        :aria-label="name"
        :icon="isFolded ? 'i-lucide-chevron-right' : 'i-lucide-chevron-down'"
        size="xs"
        variant="ghost"
        @click="isFolded = !isFolded"
      />
      <OriginDot :color="color" />
      <span class="min-w-0 flex-1 truncate font-medium text-highlighted">{{ name }}</span>
      <WorkbenchSourceControlViewBranchMenu
        :repository="repository"
        @show-remotes="emit('showRemotes')"
      />
      <UButton
        class="shrink-0 tabular-nums"
        :disabled="repository.headHash === ''"
        :icon="syncing.iconName"
        :label="syncing.label"
        :loading="isRunning"
        size="xs"
        :title="syncing.title"
        variant="ghost"
        @click="sync"
      />
      <UButton
        aria-label="Refresh"
        icon="i-lucide-rotate-cw"
        size="xs"
        title="Refresh"
        variant="ghost"
        @click="emit('refresh')"
      />
      <UDropdownMenu :items="menu">
        <UButton
          aria-label="More actions"
          icon="i-lucide-ellipsis"
          size="xs"
          title="More actions"
          variant="ghost"
        />
      </UDropdownMenu>
    </header>
    <template v-if="!isFolded">
      <!-- A text area takes no listener of the keys, so the element around it hears them. -->
      <div class="flex flex-col gap-2 px-2.5 pb-2" @keydown.ctrl.enter="commitTyped">
        <UTextarea
          v-model="commitMessage"
          aria-label="Commit message"
          autoresize
          class="w-full"
          :maxrows="8"
          :placeholder="`Message for the commit on ${gitHead}`"
          :rows="3"
        />
        <div class="flex gap-1.5">
          <UButton
            block
            class="flex-1"
            :color="canCommit ? 'primary' : 'neutral'"
            :disabled="!canCommit"
            icon="i-lucide-check"
            :label="`Commit ${formatCount(stagedCount, 'staged file')}`"
            :variant="canCommit ? 'solid' : 'soft'"
            @click="commit(Act.ActCommit)"
          />
          <UDropdownMenu :content="{ align: 'end' }" :items="commitMenu">
            <UButton
              aria-label="Other ways to commit"
              icon="i-lucide-chevron-down"
              title="Other ways to commit"
            />
          </UDropdownMenu>
        </div>
      </div>
      <UTree
        collapsed-icon="i-lucide-chevron-right"
        :expanded="expanded"
        expanded-icon="i-lucide-chevron-down"
        :items="items"
        label-key="id"
        :ui="{ linkLabel: 'flex min-w-0 flex-1 items-center gap-2', linkTrailing: 'gap-0.5' }"
        @update:expanded="setExpanded"
      >
        <template #item-label="{ item }">
          <WorkbenchSourceControlViewFile
            v-if="item.file"
            :folder="repository.folder"
            :old-path="item.file.oldPath"
            :path="item.file.path"
            :status="item.status ?? ''"
          />
          <template v-else>
            <span class="font-medium text-highlighted">{{ item.list.label }}</span>
            <span class="text-dimmed">{{ formatNumber(item.children?.length ?? 0) }}</span>
          </template>
        </template>
        <template #item-trailing="{ item }">
          <UButton
            v-if="item.file && item.status !== 'D'"
            aria-label="Open the file"
            class="hidden p-0.5 group-hover:flex group-focus-visible:flex"
            icon="i-lucide-file-symlink"
            size="xs"
            title="Open the file"
            variant="ghost"
            @click.stop="openFile(item.file)"
          />
          <UButton
            v-for="rowButton in item.children?.length === 0 ? [] : item.list.buttons"
            :key="rowButton.act"
            :aria-label="describeButton(rowButton, item)"
            class="hidden p-0.5 group-hover:flex group-focus-visible:flex"
            :color="rowButton.isDestructive ? 'error' : 'neutral'"
            :icon="rowButton.iconName"
            size="xs"
            :title="describeButton(rowButton, item)"
            variant="ghost"
            @click.stop="runButton(rowButton, item)"
          />
        </template>
      </UTree>
    </template>
  </section>
</template>
