<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import { formatAgo } from "@/lib/format";
import { describeDistance, gitRefsQuery, nameGitHead, SYNC_ACTS } from "@/queries/git";
import { Act, GitRefType } from "@services/git";
import type { GitRef, Repository } from "@services/git";

import { useGitActs } from "./useGitActs";

const { repository } = defineProps<{ repository: Repository }>();

const emit = defineEmits<{
  /** The user asked for the repository's remotes. */
  showRemotes: [];
}>();

const { runAct } = useGitActs();

/**
 * What the list is picked from for: the heading that says so, the words of its box, the git refs
 * it lists and the act a pick runs.
 */
interface MenuMode {
  heading: string;
  placeholder: string;
  gitRefTypes: GitRefType[];
  act: Act;
}

const BRANCHES = [GitRefType.GitRefBranch, GitRefType.GitRefRemoteBranch];
const MENU_MODES = {
  switch: {
    heading: "",
    placeholder: "Switch branch, or type a name to create one",
    gitRefTypes: BRANCHES,
    act: Act.ActSwitch,
  },
  name: {
    heading: "Create a branch",
    placeholder: "The new branch's name",
    gitRefTypes: [],
    act: Act.ActCreateBranch,
  },
  createFrom: {
    heading: "Where the new branch starts",
    placeholder: "Start the new branch from…",
    gitRefTypes: [...BRANCHES, GitRefType.GitRefTag],
    act: Act.ActCreateBranch,
  },
  detach: {
    heading: "Check out a git tag or commit",
    placeholder: "A branch, a git tag or a commit's hash",
    gitRefTypes: [...BRANCHES, GitRefType.GitRefTag],
    act: Act.ActDetach,
  },
  pullFrom: {
    heading: "Pull from a remote's branch",
    placeholder: "Pull from…",
    gitRefTypes: [GitRefType.GitRefRemoteBranch],
    act: Act.ActPullFrom,
  },
  merge: {
    heading: "Merge a branch into the one checked out",
    placeholder: "Merge from…",
    gitRefTypes: BRANCHES,
    act: Act.ActMerge,
  },
  delete: {
    heading: "Delete a branch",
    placeholder: "Delete the branch…",
    gitRefTypes: [GitRefType.GitRefBranch],
    act: Act.ActDeleteBranch,
  },
} satisfies Record<string, MenuMode>;

type ModeName = keyof typeof MENU_MODES;

/** The headers the git refs are listed under, in their order. */
const GIT_REF_GROUPS = [
  { gitRefType: GitRefType.GitRefBranch, label: "Local branches", iconName: "i-lucide-git-branch" },
  {
    gitRefType: GitRefType.GitRefRemoteBranch,
    label: "Remote branches",
    iconName: "i-lucide-cloud",
  },
  { gitRefType: GitRefType.GitRefTag, label: "Git tags", iconName: "i-lucide-tag" },
];

// The menu opens on the branches to switch to, with nothing typed.
const isOpen = ref(false);
const modeName = ref<ModeName>("switch");
const mode = computed<MenuMode>(() => MENU_MODES[modeName.value]);
const typed = ref("");
/** The name of the branch that the list picks a start for. */
const createdName = ref("");
const gitHead = computed(() => nameGitHead(repository));

function setOpen(isShown: boolean) {
  isOpen.value = isShown;
  showMode("switch");
}

function showMode(name: ModeName) {
  modeName.value = name;
  typed.value = "";
}

// Backspace in an empty box goes back to the branches to switch to.
function leaveMode(event: KeyboardEvent) {
  if (event.key === "Backspace" && typed.value === "") {
    showMode("switch");
  }
}

function run(act: Act, name = "", target = "") {
  isOpen.value = false;
  void runAct(act, repository.folder, { name, target });
}

function showRemotes() {
  isOpen.value = false;
  emit("showRemotes");
}

/** A button of the menu's foot: it runs an act, has the list pick for one, or opens more. */
interface FootButton {
  label: string;
  iconName?: string;
  isDisabled?: boolean;
  onClick: () => void;
}

const foot = computed<FootButton[]>(() => [
  ...SYNC_ACTS.map(({ act, label, iconName, needsUpstream }) => ({
    label,
    iconName,
    isDisabled: needsUpstream && repository.upstream === "",
    onClick: () => run(act),
  })),
  { label: "Pull from…", onClick: () => showMode("pullFrom") },
  {
    label: `Merge into ${gitHead.value}…`,
    iconName: "i-lucide-git-merge",
    onClick: () => showMode("merge"),
  },
  { label: "Remotes…", iconName: "i-lucide-server", onClick: showRemotes },
]);

// A pick runs the mode's act on the git ref. A remote's branch is switched to by a branch of this
// computer that follows it, and pulled from as its remote and its name there.
function pick(gitRef: GitRef) {
  const { act } = mode.value;
  const [remote = "", ...names] = gitRef.name.split("/");

  if (act === Act.ActCreateBranch) {
    run(act, createdName.value, gitRef.name);
  } else if (act === Act.ActPullFrom) {
    run(act, names.join("/"), remote);
  } else if (act === Act.ActSwitch && gitRef.gitRefType === GitRefType.GitRefRemoteBranch) {
    run(Act.ActTrack, gitRef.name);
  } else {
    run(act, gitRef.name);
  }
}

function startCreating(name: string) {
  createdName.value = name;
  showMode("createFrom");
}

// Go lists the git refs that fit the name typed, and the ones shown stay until it has.
const { data: gitRefs } = useQuery(() => ({
  ...gitRefsQuery({ folder: repository.folder, typed: typed.value.trim() }),
  enabled: isOpen.value,
  placeholderData: (shownBefore) => shownBefore,
}));

// What a typed name can become stands above the git refs, and with nothing typed, the ways to
// start a branch or check out a commit.
const typedItems = computed(() => {
  const name = typed.value.trim();
  const isBranch = (gitRefs.value ?? []).some(
    (gitRef) => gitRef.gitRefType === GitRefType.GitRefBranch && gitRef.name === name,
  );

  if (name === "") {
    return modeName.value !== "switch"
      ? []
      : [
          {
            label: `Create a branch from ${gitHead.value}…`,
            icon: "i-lucide-plus",
            onSelect: () => showMode("name"),
          },
          {
            label: "Create a branch from another branch…",
            icon: "i-lucide-plus",
            onSelect: () => showMode("name"),
          },
          {
            label: "Check out a git tag or commit…",
            icon: "i-lucide-git-commit-horizontal",
            onSelect: () => showMode("detach"),
          },
        ];
  }
  if (modeName.value === "detach") {
    return [
      {
        label: `Check out “${name}”`,
        icon: "i-lucide-git-commit-horizontal",
        onSelect: () => run(Act.ActDetach, name),
      },
    ];
  }

  return (modeName.value === "switch" || modeName.value === "name") && !isBranch
    ? [
        {
          label: `Create the branch “${name}” from ${gitHead.value}`,
          icon: "i-lucide-plus",
          onSelect: () => run(Act.ActCreateBranch, name, "HEAD"),
        },
        {
          label: `Create the branch “${name}” from…`,
          icon: "i-lucide-plus",
          onSelect: () => startCreating(name),
        },
      ]
    : [];
});

// The branch checked out says how far it is from the one it follows, and every other git ref
// when it was last committed to.
function describeGitRef(gitRef: GitRef, now: number) {
  if (!gitRef.isCurrent) {
    return formatAgo(gitRef.committedAt, now);
  }

  return gitRef.upstream === "" ? "current" : `current, ${describeDistance(gitRef)}`;
}

const groups = computed(() => {
  const now = Date.now();
  const listed = GIT_REF_GROUPS.filter(({ gitRefType }) =>
    mode.value.gitRefTypes.includes(gitRefType),
  ).map(({ gitRefType, label, iconName }) => ({
    id: gitRefType,
    label,
    ignoreFilter: true,
    items: (gitRefs.value ?? [])
      .filter((gitRef) => gitRef.gitRefType === gitRefType)
      .map((gitRef) => ({
        label: gitRef.name,
        icon: gitRef.isCurrent ? "i-lucide-check" : iconName,
        suffix: describeGitRef(gitRef, now),
        onSelect: () => pick(gitRef),
      })),
  }));

  return [{ id: "typed", ignoreFilter: true, items: typedItems.value }, ...listed].filter(
    (listedGroup) => listedGroup.items.length > 0,
  );
});
</script>

<template>
  <UPopover :content="{ align: 'start' }" :open="isOpen" @update:open="setOpen">
    <UButton
      class="min-w-0 font-mono"
      icon="i-lucide-git-branch"
      :label="gitHead"
      size="xs"
      :title="repository.branch ? 'Switch branch' : 'A commit is checked out, and no branch'"
      variant="ghost"
    />
    <template #content>
      <!-- The component takes no listener of the keys, so an element around it hears them. -->
      <div class="flex max-h-120 w-84 flex-col" @keydown="leaveMode">
        <p v-if="mode.heading" class="shrink-0 px-4 pt-3 text-12 font-semibold text-dimmed">
          {{ mode.heading }}
        </p>
        <UCommandPalette
          v-model:search-term="typed"
          class="min-h-0"
          :close="false"
          :groups="groups"
          :placeholder="mode.placeholder"
          :ui="{ empty: 'px-4 text-start' }"
        >
          <template #empty>{{ modeName === "name" ? "" : "No branch has this name." }}</template>
          <template #footer>
            <div class="flex flex-wrap items-center gap-1.5">
              <UButton
                v-for="footButton in foot"
                :key="footButton.label"
                :disabled="footButton.isDisabled"
                :icon="footButton.iconName"
                :label="footButton.label"
                size="xs"
                @click="footButton.onClick"
              />
              <UButton
                color="error"
                label="Delete…"
                size="xs"
                variant="ghost"
                @click="showMode('delete')"
              />
            </div>
          </template>
        </UCommandPalette>
      </div>
    </template>
  </UPopover>
</template>
