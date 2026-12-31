<script setup lang="ts">
import { computed, nextTick, shallowRef, useTemplateRef, watch } from "vue";
import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import type { CommandPaletteGroup, CommandPaletteItem, DropdownMenuItem } from "@nuxt/ui";

import { hideDisabled } from "@/app/commands";
import GitFileRow from "@/components/GitFileRow.vue";
import ModName from "@/components/ModName.vue";
import OriginChip from "@/components/OriginChip.vue";
import { confirm, toast } from "@/lib/feedback";
import { describeAge, describeError, plural } from "@/lib/format";
import {
  commitsQuery,
  GIT_QUERY_KEYS,
  gitStatusQuery,
  refsQuery,
  remotesQuery,
} from "@/queries/git";
import { useAgentStore } from "@/stores/agent";
import { tabId, useEditorStore, type Source } from "@/stores/editor";
import { nameBranch, STAGE, useGitStore } from "@/stores/git";
import { useWorkspaceStore } from "@/stores/workspace";
import * as gitApi from "@services/git/service";
import { Operation, type Change, type Ref, type Remote } from "@services/git/models";
import type { Place } from "@services/workspace/models";

const { root, origins } = defineProps<{ root: string; origins: string[] }>();

/** A Mode is which list the branch menu shows. */
type Mode = "main" | "name" | "start" | "tag" | "pull" | "merge" | "delete";
/** A Section is a list of changed files with the buttons that act on all of them. */
interface Section {
  title: string;
  rows: Change[];
  side: "staged" | "changes" | "conflict";
  all: { label: string; icon: string; color?: "error"; run: (rows: Change[]) => void }[];
}

/** CHECKOUT_COMMITS is how many of the newest commits the branch menu offers to check out. */
const CHECKOUT_COMMITS = 200;
const PLACEHOLDERS: Record<Mode, string> = {
  main: "Switch branch, or type a name to create one",
  name: "Name the new branch",
  start: "The branch to make it from",
  tag: "A tag or commit",
  pull: "The remote branch to pull",
  merge: "The branch to merge",
  delete: "The branch to delete",
};
/** What the main button says while something is under way. */
const FINISH_LABELS: Record<Operation, string> = {
  [Operation.$zero]: "",
  [Operation.OperationMerge]: "Commit the merge",
  [Operation.OperationRebase]: "Continue the rebase",
};
// What an agent is asked for a commit's message, ahead of the staged diff,
// and how many characters of the diff it is sent.
const DRAFT_PROMPT =
  "Write the git commit message for the staged diff below. Give a subject line of at most 72 characters, then, " +
  "only if the change needs explaining, a blank line and a short body. Answer with the message alone: no quotes, " +
  "no code block, no trailer such as Co-Authored-By, no other words. Use no tool.";
const DRAFT_DIFF = 60_000;
const HEADING_CLASS =
  "flex h-7 shrink-0 items-center gap-1.5 ps-3 pe-1.5 text-11 font-semibold whitespace-nowrap text-toned";

const agent = useAgentStore();
const git = useGitStore();
const editor = useEditorStore();
const workspace = useWorkspaceStore();
const queryCache = useQueryCache();

const { data: status, error } = useQuery(() => gitStatusQuery(root));
const { data: refs } = useQuery(() => ({ ...refsQuery(root), enabled: !!status.value }));
const { data: remotes } = useQuery(() => ({ ...remotesQuery(root), enabled: !!status.value }));
const message = shallowRef("");
const branchMenu = shallowRef(false);
const mode = shallowRef<Mode>("main");
const term = shallowRef("");
const base = shallowRef("");
const remotesOpen = shallowRef(false);
const remote = shallowRef({ label: "origin", url: "" });
const box = useTemplateRef("box");
// The log is read only while the branch menu lists the commits to check out.
const { data: commits } = useQuery(() => ({
  ...commitsQuery({
    dir: root,
    refs: [status.value?.branch ?? "", status.value?.upstream ?? ""].filter(Boolean),
    limit: CHECKOUT_COMMITS,
  }),
  enabled: !!status.value && mode.value === "tag",
}));
const folded = computed(() => git.folded.has(root));
// The section is named for the repository's first mod; the header counts the others after it.
const origin = computed(() => origins[0] ?? "");
const others = computed(() => origins.slice(1).map(workspace.originName));

// The commit box takes the focus when the commit command targets this repository.
watch(
  () => git.commitTarget,
  async (target) => {
    if (target !== root) return;
    git.commitTarget = "";
    await nextTick();
    box.value?.textareaRef?.focus();
  },
  { immediate: true },
);

const changes = computed(() => status.value?.changes ?? []);
const conflicts = computed(() => changes.value.filter(isConflict));
const staged = computed(() => changes.value.filter((file) => file.staged));
const unstaged = computed(() => changes.value.filter((file) => file.unstaged));
const sections = computed<Section[]>(() => [
  {
    title: "Merge Conflicts",
    rows: conflicts.value,
    side: "conflict",
    all: [],
  },
  {
    title: "Staged Changes",
    rows: staged.value,
    side: "staged",
    all: [{ label: "Unstage all", icon: "i-lucide-minus", run: unstage }],
  },
  {
    title: "Changes",
    rows: unstaged.value,
    side: "changes",
    all: [
      {
        label: "Discard all changes",
        icon: "i-lucide-undo-2",
        color: "error",
        run: discard,
      },
      { label: "Stage all changes", icon: "i-lucide-plus", run: stage },
    ],
  },
]);
const operation = computed(() => status.value?.operation ?? Operation.$zero);
const isRebasing = computed(() => operation.value === Operation.OperationRebase);
const canCommit = computed(() =>
  operation.value ? !conflicts.value.length : !!message.value.trim() && staged.value.length > 0,
);

const { data: log } = useQuery(() => ({
  ...commitsQuery({ dir: root, refs: [], limit: 1 }),
  enabled: !!status.value && !status.value.branch,
}));
// The branch checked out, or the commit where there is none.
const current = computed(() => status.value?.branch || log.value?.[0]?.short || "HEAD");
const local = computed(() => (refs.value ?? []).filter((ref) => ref.kind === "branch"));
const remoteBranches = computed(() => (refs.value ?? []).filter((ref) => ref.kind === "remote"));

const { mutate: run } = useMutation({
  mutation: (work: () => Promise<unknown>) => work(),
});
const { mutate: commit } = useMutation({
  mutation: async ({ amend = false, pushes = false }: { amend?: boolean; pushes?: boolean }) => {
    if (isRebasing.value) return continueRebase();
    // A merge has a message of git's own, with notes in it that are not part of it.
    const text = message.value.trim() ? ["-m", message.value] : ["--no-edit", "--cleanup=strip"];
    await gitApi.Run(root, "commit", ...(amend ? ["--amend"] : []), ...text);
    message.value = "";
    if (pushes) await push();
  },
});
// Drafts the commit's message from the staged changes, with the agent used
// last on its Quick model, in a session no list shows.
const { mutate: draft, isLoading: drafting } = useMutation({
  mutation: async () => {
    const diff = await gitApi.DiffStaged(root);
    message.value = (await agent.run(`${DRAFT_PROMPT}\n\n${diff.slice(0, DRAFT_DIFF)}`)).trim();
  },
});

const placeholder = computed(() =>
  operation.value
    ? "Message for the merge, or none for git's own"
    : `Message for the commit${status.value?.branch ? ` on ${status.value.branch}` : ""}`,
);
const canPublish = computed(
  () => !!status.value?.branch && !status.value.upstream && !status.value.initial,
);
// The main button commits, or finishes what is under way. With nothing staged or written, it publishes a branch that
// has commits and no upstream, or syncs one that is ahead of or behind its upstream.
const mainAction = computed(() => {
  const { ahead = 0, behind = 0 } = status.value ?? {};
  const idle = !operation.value && !staged.value.length && !message.value.trim();
  if (idle && canPublish.value)
    return { label: "Publish the branch", icon: "i-lucide-cloud-upload", onClick: sync };
  if (idle && (ahead || behind))
    return { label: `Sync ${ahead}↑ ${behind}↓`, icon: "i-lucide-arrow-down-up", onClick: sync };

  return {
    label: FINISH_LABELS[operation.value] || `Commit ${plural(staged.value.length, "staged file")}`,
    icon: "i-lucide-check",
    disabled: !canCommit.value,
    onClick: () => commit({}),
  };
});
const commitOptions = computed<DropdownMenuItem[]>(() => [
  {
    label: "Commit and push",
    icon: "i-lucide-arrow-up-from-line",
    disabled: !canCommit.value,
    onSelect: () => commit({ pushes: true }),
  },
  {
    label: "Amend the last commit",
    icon: "i-lucide-pencil",
    disabled: !!operation.value || !message.value.trim(),
    onSelect: () => commit({ amend: true }),
  },
]);
/** Fetch, Pull and Push, each disabled where git would refuse it. */
const transfers = computed(() => [
  {
    label: "Fetch",
    icon: "i-lucide-cloud-download",
    disabled: !remotes.value?.length,
    onSelect: () => act(fetchCommits),
  },
  {
    label: "Pull",
    icon: "i-lucide-arrow-down-to-line",
    disabled: !!operation.value || !status.value?.upstream,
    onSelect: () => act(pull),
  },
  {
    label: "Push",
    icon: "i-lucide-arrow-up-from-line",
    disabled: !status.value?.upstream,
    onSelect: () => act(push),
  },
]);
const moreActions = computed(() =>
  hideDisabled([
    [
      ...transfers.value,
      {
        label: "Publish the branch",
        icon: "i-lucide-cloud-upload",
        disabled: !canPublish.value,
        onSelect: sync,
      },
    ],
    [
      {
        label: "Stage all changes",
        icon: "i-lucide-plus",
        disabled: !unstaged.value.length,
        onSelect: () => stage(unstaged.value),
      },
      {
        label: "Unstage all",
        icon: "i-lucide-minus",
        disabled: !staged.value.length,
        onSelect: () => unstage(staged.value),
      },
    ],
    [
      {
        label: "Show the Git Output",
        icon: "i-lucide-terminal",
        onSelect: () => (editor.panel = "output"),
      },
    ],
  ]),
);
const footer = computed(() =>
  hideDisabled([
    [
      ...transfers.value,
      {
        label: "Pull from…",
        disabled: !!operation.value || !remoteBranches.value.length,
        onSelect: () => show("pull"),
      },
      {
        label: `Merge into ${current.value}…`,
        disabled: !!operation.value || !picks.value.merge.refs.length,
        onSelect: () => show("merge"),
      },
      { label: "Remotes…", icon: "i-lucide-server", onSelect: showRemotes },
      {
        label: "Delete…",
        color: "error",
        disabled: !picks.value.delete.refs.length,
        onSelect: () => show("delete"),
      },
    ],
  ]).flat(),
);
const picks = computed(() => {
  const all = [...local.value, ...remoteBranches.value];

  return {
    start: {
      label: "Make the new branch from",
      refs: all,
      pick: (ref: string) => show("name", ref),
    },
    pull: {
      label: "Pull from",
      refs: remoteBranches.value,
      pick: (ref: string) => act(() => bring(ref, "pulled", () => gitApi.Pull(root, ref))),
    },
    merge: {
      label: `Merge into ${current.value}`,
      refs: all.filter((ref) => !ref.current),
      pick: (ref: string) => act(() => bring(ref, "merged", () => gitApi.Merge(root, ref))),
    },
    delete: {
      label: "Delete a branch",
      refs: local.value.filter((ref) => !ref.current),
      pick: (ref: string) => act(() => deleteBranch(ref)),
    },
  };
});
const groups = computed<CommandPaletteGroup[]>(() => {
  const typed = term.value.trim();
  if (mode.value === "main") return buildMainGroups(typed);
  if (mode.value === "name")
    return [{ id: "create", ignoreFilter: true, items: buildCreateItems(typed, base.value) }];
  if (mode.value === "tag") return buildTagGroups();
  const { label: title, refs: choices, pick } = picks.value[mode.value];
  const items = choices.map((ref) => ({
    label: ref.name,
    icon: "i-lucide-git-branch",
    onSelect: () => pick(ref.name),
  }));

  return [{ id: mode.value, label: title, items }];
});

/**
 * buildCreateItems returns the menu item that creates a branch with the typed name from the given start. It returns
 * none for an empty name or an existing branch.
 */
function buildCreateItems(typed: string, start: string): CommandPaletteItem[] {
  if (!typed || local.value.some((ref) => ref.name === typed)) return [];
  const create = () => gitApi.Run(root, "switch", "-c", typed, start);

  return [
    {
      label: `Create branch ${typed} from ${start}`,
      icon: "i-lucide-plus",
      onSelect: () => act(create),
    },
  ];
}

/** buildMainGroups returns the branch menu's main groups: ways to start a branch, then the local and remote ones. */
function buildMainGroups(typed: string): CommandPaletteGroup[] {
  const ways = [
    {
      label: `Create a branch from ${current.value}…`,
      icon: "i-lucide-plus",
      onSelect: () => show("name", current.value),
    },
    {
      label: "Create a branch from another branch…",
      icon: "i-lucide-plus",
      onSelect: () => show("start"),
    },
    {
      label: "Check out a tag or commit…",
      icon: "i-lucide-git-commit-horizontal",
      onSelect: () => show("tag"),
    },
  ];

  return [
    {
      id: "actions",
      ignoreFilter: true,
      items: [...buildCreateItems(typed, current.value), ...(typed ? [] : ways)],
    },
    {
      id: "local",
      label: "Local branches",
      items: local.value.map((ref) => ({
        label: ref.name,
        icon: ref.current ? "i-lucide-check" : "i-lucide-git-branch",
        suffix: describeBranch(ref),
        onSelect: () => act(buildCommand("switch", ref.name)),
      })),
    },
    {
      id: "remote",
      label: "Remote branches",
      items: remoteBranches.value.map((ref) => ({
        label: ref.name,
        icon: "i-lucide-cloud",
        suffix: describeBranch(ref),
        onSelect: () => act(buildCommand("switch", ref.name.slice(ref.name.indexOf("/") + 1))),
      })),
    },
  ];
}

/** describeBranch returns the suffix a branch shows in the branch menu: its state if current, else its age. */
function describeBranch(ref: Ref): string {
  const age = describeAge(ref.date, "long");
  const upstream = status.value?.upstream;
  const ahead = status.value?.ahead ?? 0;
  const behind = status.value?.behind ?? 0;
  if (ref.current) return upstream ? `current, ${ahead} up, ${behind} down` : "current";
  if (ref.kind === "branch") return age;
  if (ref.name === upstream && behind) return `${plural(behind, "commit")} you don't have`;

  return `${age}, checks out as a new local branch`;
}

/** buildTagGroups returns the groups of tags and of the newest commits, each of which can be checked out. */
function buildTagGroups(): CommandPaletteGroup[] {
  return [
    {
      id: "tags",
      label: "Tags",
      items: (refs.value ?? [])
        .filter((ref) => ref.kind === "tag")
        .map((ref) => ({
          label: ref.name,
          icon: "i-lucide-tag",
          onSelect: () => act(buildCommand("checkout", ref.name)),
        })),
    },
    {
      id: "commits",
      label: "Commits",
      items: (commits.value ?? []).map((revision) => ({
        label: revision.subject,
        suffix: revision.short,
        icon: "i-lucide-git-commit-horizontal",
        onSelect: () => act(buildCommand("checkout", revision.hash)),
      })),
    },
  ];
}

/** buildCommand returns a function that runs git with the given arguments in this repository. */
function buildCommand(...args: string[]): () => Promise<string> {
  return () => gitApi.Run(root, ...args);
}

/** act runs one git action and closes the branch menu. */
function act(work: () => Promise<unknown>): void {
  branchMenu.value = false;
  run(work);
}

/** show switches the branch menu to the given mode and clears its search. */
function show(next: Mode, start = ""): void {
  mode.value = next;
  base.value = start;
  term.value = "";
}

/** Opens the branch menu on the name of a new branch at the commit checked out. */
function startBranch(): void {
  show("name", current.value);
  branchMenu.value = true;
}

/** Closes the branch menu and opens the remotes dialog. */
function showRemotes(): void {
  branchMenu.value = false;
  remotesOpen.value = true;
}

/** Folds the section, or unfolds it when it is folded. */
function toggle(): void {
  if (folded.value) git.folded.delete(root);
  else git.folded.add(root);
}

/** Opens a changed file, or its diff on the given side. A conflicted file opens as a file. */
function open(place: Place, side?: Section["side"], source: Source = "navigate"): void {
  if (!side || side === "conflict") {
    editor.show(place, undefined, source);

    return;
  }

  const diff = { key: place.foldedPath, side, root };
  editor.open(diff, place, undefined, source);
  if (source === "navigate") editor.pin(tabId(diff));
}

/** Tells whether the active tab is the diff of the given side of the given changed file. */
function isLit(side: Section["side"], row: Change): boolean {
  const tab = editor.activeTab();

  return tab?.side === side && tab.key === row.place.foldedPath;
}

function isConflict(file: Change): boolean {
  return file.status === "conflict";
}

function stage(files: Change[]): void {
  run(() => gitApi.Run(root, ...STAGE, ...files.map((file) => file.path)));
}

function unstage(files: Change[]): void {
  run(() => git.unstage(root, files));
}

function discard(files: Change[]): void {
  run(() => git.discard(root, files));
}

function tell(title: string): void {
  toast?.add({ title, color: "success" });
}

async function fetchCommits(): Promise<void> {
  await gitApi.Run(root, "fetch");
  const { upstream, behind } = await gitApi.ReadStatus(root);
  if (!upstream) tell("Fetched.");
  else tell(behind ? `${plural(behind, "commit")} to pull.` : "Up to date.");
}

/** Pulls from the upstream, as `bring` does. */
function pull(): Promise<boolean> {
  return bring(status.value?.upstream ?? "", "pulled", buildCommand("pull"));
}

async function push(): Promise<void> {
  const { ahead } = await gitApi.ReadStatus(root);
  await gitApi.Run(root, "push");
  tell(ahead ? `${plural(ahead, "commit")} pushed.` : "Up to date.");
}

/** Runs a pull or a merge of a branch and tells what it brought. Returns false where git stopped at a conflict. */
async function bring(
  ref: string,
  done: "pulled" | "merged",
  work: () => Promise<unknown>,
): Promise<boolean> {
  const head = (await gitApi.ListCommits(root, 1, []))?.[0]?.hash;
  await work();
  if (await tellConflicts()) return false;
  // A limit of -1 is none.
  const brought = await gitApi.ListCommits(root, -1, [head ? `${head}..${ref}` : ref]);
  tell(brought?.length ? `${plural(brought.length, "commit")} ${done}.` : "Up to date.");

  return true;
}

/** Tells what git stopped at. Returns false if there is no conflict. */
async function tellConflicts(): Promise<boolean> {
  const { operation: stopped, changes: files } = await gitApi.ReadStatus(root);
  const count = files?.filter(isConflict).length;
  if (!count) return false;
  const conflicts = `${plural(count, "file")} ${count === 1 ? "has a conflict" : "have conflicts"}`;
  toast?.add({ title: `The ${stopped || "merge"} stopped: ${conflicts}.`, color: "warning" });

  return true;
}

/** Pulls, then pushes what the branch has, or publishes a branch with no upstream. With no remote it asks for one. */
function sync(): void {
  run(async () => {
    const label = remotes.value?.[0]?.label;
    const { upstream, ahead } = status.value ?? {};
    if (!label) showRemotes();
    else if (!upstream) await publish(label);
    else if ((await pull()) && ahead) await push();
  });
}

/** Pushes the branch to a remote, which becomes its upstream. */
async function publish(label: string): Promise<void> {
  const branch = status.value?.branch ?? "";
  await gitApi.Run(root, "push", "-u", label, branch);
  tell(`${branch} is on ${label}.`);
}

async function continueRebase(): Promise<void> {
  await gitApi.Run(root, "rebase", "--continue");
  if (!(await tellConflicts())) tell("The rebase is finished.");
}

/** Gives up the merge or the rebase under way, after asking the user. */
function abort(): void {
  const name = operation.value;
  run(async () => {
    const confirmed = await confirm.open({
      title: `Abort the ${name}?`,
      body: `The files go back to how they were before the ${name}. Conflicts you resolved are lost.`,
      confirm: `Abort the ${name}`,
      destructive: true,
    });
    if (confirmed) await gitApi.Run(root, name, "--abort");
  });
}

/** Adds a remote, or changes the address of one with the same label. The first remote also gets a push. */
function saveRemote(): void {
  const { label, url } = remote.value;
  const exists = !!remotes.value?.some((row) => row.label === label);
  const publishes = !remotes.value?.length && canPublish.value;
  run(async () => {
    await gitApi.Run(root, "remote", exists ? "set-url" : "add", label, url.trim());
    if (publishes) await publish(label);
  });
  remote.value = { label: "origin", url: "" };
}

/** Removes a remote, after asking the user. */
function removeRemote({ label, url }: Remote): void {
  run(async () => {
    const confirmed = await confirm.open({
      title: `Remove ${label}?`,
      body: `This repository no longer fetches from or pushes to ${url}. Nothing there changes.`,
      confirm: "Remove",
      destructive: true,
    });
    if (confirmed) await gitApi.Run(root, "remote", "remove", label);
  });
}

/** Deletes a branch. It asks first where the branch alone has commits. */
async function deleteBranch(branch: string): Promise<void> {
  const count = await gitApi.DeleteBranch(root, branch, false);
  if (!count) return;
  const confirmed = await confirm.open({
    title: `Delete ${branch}?`,
    body: `${branch} has ${plural(count, "commit")} that no other branch, remote or tag has. Deleting it loses ${count === 1 ? "it" : "them"}.`,
    confirm: "Delete anyway",
    destructive: true,
  });
  if (confirmed) await gitApi.DeleteBranch(root, branch, true);
}
</script>

<template>
  <div class="flex shrink-0 flex-col">
    <div class="group flex h-7 shrink-0 items-center gap-1 ps-1 pe-1.5 whitespace-nowrap">
      <UButton
        :icon="folded ? 'i-lucide-chevron-right' : 'i-lucide-chevron-down'"
        variant="ghost"
        size="xs"
        square
        :aria-label="folded ? 'Unfold' : 'Fold'"
        :aria-expanded="!folded"
        @click="toggle"
      />
      <OriginChip :origin="origin" dot />
      <ModName :origin="origin" class="min-w-0 truncate text-11 font-semibold text-highlighted" />
      <UTooltip v-if="others.length" :text="others.join(', ')">
        <span class="shrink-0 text-11 text-dimmed">+ {{ others.length }}</span>
      </UTooltip>
      <span class="grow" />
      <UPopover v-model:open="branchMenu" :content="{ align: 'end' }" @update:open="show('main')">
        <UButton
          icon="i-lucide-git-branch"
          variant="ghost"
          size="xs"
          class="min-w-0 shrink"
          :ui="{ label: 'truncate font-mono' }"
          :label="status && nameBranch(status)"
        />
        <template #content>
          <UCommandPalette
            v-model:search-term="term"
            :groups="groups"
            :placeholder="PLACEHOLDERS[mode]"
            class="h-100 w-110"
            :ui="{ itemLabelSuffix: 'text-11 text-dimmed' }"
          >
            <template #footer>
              <div v-if="mode === 'main'" class="flex flex-wrap gap-1.5">
                <UButton
                  v-for="{ label, icon, color, onSelect } in footer"
                  :key="label"
                  :label="label"
                  :icon="icon"
                  :color="color"
                  :variant="color && 'ghost'"
                  size="sm"
                  @click="onSelect?.($event)"
                />
              </div>
              <UButton
                v-else
                label="Back"
                icon="i-lucide-arrow-left"
                variant="ghost"
                size="sm"
                @click="show('main')"
              />
            </template>
          </UCommandPalette>
        </template>
      </UPopover>
      <UTooltip v-if="status?.upstream" :text="`${status.ahead} to push, ${status.behind} to pull`">
        <UButton
          :label="`${status.ahead}↑ ${status.behind}↓`"
          variant="ghost"
          size="xs"
          :disabled="!!operation"
          @click="sync"
        />
      </UTooltip>
      <UTooltip
        v-else-if="canPublish"
        text="This branch is only on your computer. Publish pushes it to a remote."
      >
        <UButton
          label="Publish"
          icon="i-lucide-cloud-upload"
          variant="ghost"
          size="xs"
          @click="sync"
        />
      </UTooltip>
      <UTooltip text="Commit">
        <UButton
          icon="i-lucide-check"
          variant="ghost"
          size="xs"
          square
          aria-label="Commit"
          class="hidden group-hover:flex"
          :disabled="!canCommit"
          @click="commit({})"
        />
      </UTooltip>
      <UTooltip text="Refresh">
        <UButton
          icon="i-lucide-refresh-cw"
          variant="ghost"
          size="xs"
          square
          aria-label="Refresh"
          @click="queryCache.invalidateQueries({ key: GIT_QUERY_KEYS.repositories() })"
        />
      </UTooltip>
      <UDropdownMenu :items="moreActions" :content="{ align: 'end' }">
        <UButton
          icon="i-lucide-ellipsis"
          variant="ghost"
          size="xs"
          square
          aria-label="More source control actions"
        />
      </UDropdownMenu>
    </div>
    <UCollapsible :open="!folded">
      <template #content>
        <p v-if="error" class="px-3 py-1.5 text-dimmed">{{ describeError(error) }}</p>
        <template v-else>
          <div
            class="flex flex-col gap-2 px-3 pt-1 pb-2"
            @keydown.ctrl.enter="canCommit && commit({})"
          >
            <div
              v-if="status && !status.branch && !isRebasing"
              class="flex flex-col items-start text-12"
            >
              <p>No branch checked out. New commits are on no branch.</p>
              <UButton
                label="Create a branch here…"
                variant="link"
                size="sm"
                class="px-0"
                @click="startBranch"
              />
            </div>
            <UTextarea
              v-if="!isRebasing"
              ref="box"
              v-model="message"
              :placeholder="placeholder"
              :rows="3"
              size="sm"
              class="[&_textarea]:resize-none"
            />
            <div class="flex gap-1">
              <UButton
                v-bind="mainAction"
                color="primary"
                variant="solid"
                size="sm"
                class="grow justify-center"
              />
              <UDropdownMenu v-if="!isRebasing" :items="commitOptions">
                <UButton
                  icon="i-lucide-chevron-down"
                  size="sm"
                  square
                  aria-label="Commit options"
                />
              </UDropdownMenu>
              <UTooltip
                v-if="agent.current && !isRebasing"
                :text="
                  staged.length
                    ? `Draft the message with ${agent.current.name}`
                    : 'Stage a change, and the agent can draft the message'
                "
              >
                <UButton
                  icon="i-lucide-sparkles"
                  size="sm"
                  square
                  :loading="drafting"
                  :disabled="!staged.length"
                  :aria-label="`Draft the message with ${agent.current.name}`"
                  @click="draft()"
                />
              </UTooltip>
            </div>
          </div>
          <template v-for="section in sections" :key="section.title">
            <template v-if="section.rows.length || section.side !== 'conflict' || operation">
              <div :class="HEADING_CLASS">
                {{ section.title
                }}<span class="font-normal text-dimmed">{{ section.rows.length }}</span>
                <span class="grow" />
                <UButton
                  v-if="section.side === 'conflict' && operation"
                  :label="`Abort the ${operation}…`"
                  color="error"
                  variant="ghost"
                  size="xs"
                  @click="abort"
                />
                <UButton
                  v-for="action in section.rows.length ? section.all : []"
                  :key="action.label"
                  :icon="action.icon"
                  :color="action.color ?? 'neutral'"
                  variant="ghost"
                  size="xs"
                  square
                  :aria-label="action.label"
                  @click="action.run(section.rows)"
                />
              </div>
              <div
                v-for="row in section.rows"
                :key="row.path"
                class="contents"
                @click="open(row.place, section.side, 'changes')"
                @dblclick="open(row.place, section.side)"
              >
                <GitFileRow
                  :class="{ 'bg-accented': isLit(section.side, row) }"
                  :change="row"
                  :side="section.side"
                  @open="open(row.place)"
                  @stage="stage([row])"
                  @unstage="unstage([row])"
                  @discard="discard([row])"
                />
              </div>
            </template>
          </template>
        </template>
      </template>
    </UCollapsible>
    <UModal
      v-model:open="remotesOpen"
      :title="`Remotes of ${workspace.originName(origin)}`"
      description="Where this repository fetches from and pushes to."
      :ui="{ content: 'h-90 sm:max-w-xl', body: 'overflow-y-auto' }"
    >
      <template #body>
        <div class="flex flex-col gap-2 text-12">
          <p v-if="!remotes?.length" class="text-dimmed">This repository has no remote yet.</p>
          <div v-for="row in remotes" :key="row.label" class="flex h-7 items-center gap-1.5">
            <span class="w-16 shrink-0 truncate font-mono text-highlighted">{{ row.label }}</span>
            <span class="min-w-0 grow truncate font-mono text-toned">{{ row.url }}</span>
            <UButton
              icon="i-lucide-pencil"
              variant="ghost"
              size="xs"
              square
              :aria-label="`Change the address of ${row.label}`"
              @click="remote = { label: row.label, url: row.url }"
            />
            <UButton
              icon="i-lucide-trash-2"
              color="error"
              variant="ghost"
              size="xs"
              square
              :aria-label="`Remove ${row.label}`"
              @click="removeRemote(row)"
            />
          </div>
          <form
            class="flex items-center gap-1.5 border-t border-default pt-3"
            @submit.prevent="saveRemote"
          >
            <UInput
              v-model="remote.label"
              placeholder="origin"
              size="sm"
              class="w-16 shrink-0 font-mono"
            />
            <UInput
              v-model="remote.url"
              placeholder="https://github.com/you/my-mod.git"
              size="sm"
              class="min-w-0 grow font-mono"
            />
            <UButton
              type="submit"
              label="Save"
              icon="i-lucide-plus"
              size="sm"
              :disabled="!remote.url.trim()"
            />
          </form>
        </div>
      </template>
    </UModal>
  </div>
</template>
