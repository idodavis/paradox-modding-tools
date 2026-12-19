<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, onActivated, onDeactivated, ref } from "vue";
import { RouterLink } from "vue-router";

import { useCommands } from "@/app/useCommands";
import { useFrame } from "@/app/useFrame";
import { useInstalls } from "@/app/useInstalls";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import InstallPicker from "@/components/InstallPicker.vue";
import OriginPicture from "@/components/OriginPicture.vue";
import PageHead from "@/components/PageHead.vue";
import { formatAgo, formatCount, formatError } from "@/lib/format";
import { findGameIcon } from "@/lib/game";
import { removeKept } from "@/lib/kept";
import {
  deletedPathsQuery,
  gamesQuery,
  useLaunchGame,
  useOpenWorkspace,
  useReset,
} from "@/queries/workspace";
import { ID } from "@internal/install";
import type { Install, Workspace } from "@services/workspace";

const { runCommand } = useCommands();
const frame = useFrame();
const { openWorkspace } = useSettings();
const { workspacesState, enterWorkspace, removeWorkspace } = useWorkspaces();
const { installsState, saveInstall, removeInstall } = useInstalls();
const { data: games } = useQuery(gamesQuery);

const workspaces = computed(() => workspacesState.value.data ?? []);
const installs = computed(() => installsState.value.data ?? []);
const summary = computed(() => {
  const ofGames = workspaces.value.filter((workspace) => workspace.game !== ID.$zero);
  const gameCount = new Set(ofGames.map((workspace) => workspace.game)).size;

  return workspaces.value.length === 0
    ? "No workspace yet"
    : `${formatCount(workspaces.value.length, "workspace")}, across ${formatCount(gameCount, "game")}`;
});

// With no workspace yet, the page opens with the two ways to a first one.
const WAYS_IN = [
  {
    title: "Make a new mod",
    text: "PMT makes its folder and its descriptor, and a workspace to work on it in.",
    icon: "i-lucide-file-plus",
    to: { name: "newworkspace", query: { mods: "new" } },
  },
  {
    title: "Work on mods I have",
    text: "Pick the mods you load, from the launcher's playsets, your mod folder or the Workshop.",
    icon: "i-lucide-folder-open",
    to: { name: "newworkspace" },
  },
];

// The workspaces stand under their game, and under "No game" where PMT has their install no
// longer.
function describeInstalls(gameInstalls: Install[]) {
  const added = gameInstalls.find((install) => install.id !== "");
  if (added !== undefined) {
    return `${added.version}, scanned ${formatAgo(added.scannedAt, Date.now())}`;
  }
  return gameInstalls.length === 0
    ? "Not found on this computer"
    : "Found on this computer, not added yet";
}

const gameGroups = computed(() => {
  const ofGames = (games.value ?? []).map((game) => ({
    id: game.id,
    name: game.name,
    hasGame: true,
    installLine: describeInstalls(installs.value.filter((install) => install.game === game.id)),
    workspaces: workspaces.value.filter((workspace) => workspace.game === game.id),
  }));
  const ofNone = {
    id: ID.$zero,
    name: "No game",
    hasGame: false,
    installLine: "PMT has their install no longer",
    workspaces: workspaces.value.filter((workspace) => workspace.game === ID.$zero),
  };

  return ofNone.workspaces.length === 0 ? ofGames : [...ofGames, ofNone];
});

function describeWorkspace(workspace: Workspace) {
  const install = installs.value.find((other) => other.id === workspace.installId);
  const modCount = formatCount(workspace.mods?.length ?? 0, "mod");

  return install === undefined
    ? `${modCount} · No install set`
    : `${modCount} · ${install.version}, scanned ${formatAgo(install.scannedAt, Date.now())}`;
}

// A card's click opens its workspace, and so do the two rows of its menu that act on an open one.
// The card says so while it opens, whatever asked for it.
const { mutate: launchGame } = useLaunchGame();
const { isLoading: isOpening, variables: openingId } = useOpenWorkspace();
const openRecord = computed(() =>
  workspaces.value.find((workspace) => workspace.id === openWorkspace.value?.id),
);

/** Opens a workspace unless it is the open one. Returns whether it is open. */
async function open(workspace: Workspace) {
  return workspace.id === openWorkspace.value?.id || enterWorkspace(workspace.id);
}

async function launch(workspace: Workspace) {
  if (await open(workspace)) {
    launchGame(workspace.installId);
  }
}

async function openSettings(workspace: Workspace) {
  if (await open(workspace)) {
    frame.openSettings("workspace");
  }
}

function listMenu(workspace: Workspace) {
  return [
    [
      { label: "Launch the game", icon: "i-lucide-play", onSelect: () => void launch(workspace) },
      {
        label: "Settings",
        icon: "i-lucide-settings",
        onSelect: () => void openSettings(workspace),
      },
    ],
    [
      {
        label: "Remove from PMT…",
        icon: "i-lucide-trash-2",
        color: "error" as const,
        onSelect: () => void removeWorkspace(workspace),
      },
    ],
  ];
}

// The installs of one game, in a dialog: the id of that game, and "" while it is closed.
const installsGameId = ref(ID.$zero);
const installsGame = computed(() => games.value?.find((game) => game.id === installsGameId.value));
const shownInstalls = computed(() =>
  installs.value.filter((install) => install.game === installsGameId.value),
);

// Reset wants its word typed, having said what goes.
const RESET_WORD = "RESET";
const isResetOpen = ref(false);
const typedReset = ref("");
const { data: resetPaths } = useQuery(() => ({
  ...deletedPathsQuery(""),
  enabled: isResetOpen.value,
}));
const { mutate: resetAll } = useReset();

function askReset() {
  typedReset.value = "";
  isResetOpen.value = true;
}

function reset() {
  for (const workspace of workspaces.value) {
    removeKept({ workspace: workspace.id });
  }
  resetAll();
  isResetOpen.value = false;
}

// The status bar holds the page's two links while the page is shown.
const isShown = ref(false);
onActivated(() => (isShown.value = true));
onDeactivated(() => (isShown.value = false));
</script>

<template>
  <div class="flex h-full flex-col gap-6 overflow-y-auto p-6">
    <PageHead heading="Library" :summary="summary">
      <UButton
        icon="i-lucide-file-plus"
        label="New mod"
        :to="{ name: 'newworkspace', query: { mods: 'new' } }"
      />
      <UButton
        color="primary"
        icon="i-lucide-plus"
        label="New workspace"
        :to="{ name: 'newworkspace' }"
        variant="solid"
      />
    </PageHead>

    <p v-if="workspacesState.status === 'pending'" class="text-13 text-dimmed">
      Reading your workspaces…
    </p>
    <p v-else-if="workspacesState.status === 'error'" class="text-13 text-error">
      {{ formatError(workspacesState.error) }}
    </p>
    <template v-else>
      <section v-if="workspaces.length === 0" class="grid grid-cols-2 gap-4">
        <RouterLink
          v-for="wayIn in WAYS_IN"
          :key="wayIn.title"
          class="flex items-center gap-4 rounded-tile bg-muted p-5 ring ring-default hover:bg-elevated"
          :to="wayIn.to"
        >
          <UIcon class="size-8 shrink-0 text-primary" :name="wayIn.icon" />
          <span class="flex min-w-0 flex-col gap-0.5">
            <span class="text-16 text-highlighted">{{ wayIn.title }}</span>
            <span class="text-13 text-dimmed">{{ wayIn.text }}</span>
          </span>
        </RouterLink>
      </section>

      <section
        v-if="openWorkspace"
        class="flex flex-col gap-3 rounded-tile bg-elevated p-4 ring ring-accented"
      >
        <div class="flex items-center gap-3">
          <img alt="" class="size-9 shrink-0" :src="findGameIcon(openWorkspace.game)" />
          <div class="flex min-w-0 flex-1 flex-col">
            <span class="flex items-center gap-2 text-16 text-highlighted">
              <span class="truncate">{{ openWorkspace.name }}</span>
              <UBadge color="primary" label="Open" />
            </span>
            <span class="truncate text-12 text-dimmed">
              {{ openWorkspace.install.name }} {{ openWorkspace.install.version }}, scanned
              {{ formatAgo(openWorkspace.install.scannedAt, Date.now()) }}
            </span>
          </div>
          <UButton
            icon="i-lucide-settings"
            label="Settings"
            @click="frame.openSettings('workspace')"
          />
          <UDropdownMenu
            v-if="openRecord"
            :content="{ align: 'end' }"
            :items="listMenu(openRecord)"
          >
            <UButton
              :aria-label="`More for ${openWorkspace.name}`"
              icon="i-lucide-ellipsis"
              square
              variant="ghost"
            />
          </UDropdownMenu>
        </div>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-12">
          <span class="text-dimmed">Load order</span>
          <OriginPicture
            v-for="mod in openWorkspace.mods ?? []"
            :key="mod.id"
            :color="mod.color"
            :name="mod.name"
            :picture="mod.thumbnail"
            size="sm"
          />
          <span v-if="!openWorkspace.mods?.length" class="text-toned">
            No mods, game files only
          </span>
        </div>
        <UButton
          v-if="openWorkspace.dumpsLabel.label"
          class="self-start px-0"
          icon="i-lucide-book-open-text"
          :label="openWorkspace.dumpsLabel.label"
          :title="openWorkspace.dumpsLabel.sentence"
          variant="link"
          @click="runCommand('dumps.guide')"
        />
      </section>

      <section v-for="gameGroup in gameGroups" :key="gameGroup.id" class="flex flex-col gap-2.5">
        <header class="flex items-center gap-2.5">
          <img
            v-if="gameGroup.hasGame"
            alt=""
            class="size-5 shrink-0"
            :src="findGameIcon(gameGroup.id)"
          />
          <h2 class="text-14 text-highlighted">{{ gameGroup.name }}</h2>
          <span class="min-w-0 flex-1 truncate text-12 text-dimmed">
            {{ formatCount(gameGroup.workspaces.length, "workspace") }} ·
            {{ gameGroup.installLine }}
          </span>
          <template v-if="gameGroup.hasGame">
            <UButton
              icon="i-lucide-hard-drive"
              label="Installs…"
              size="sm"
              variant="ghost"
              @click="installsGameId = gameGroup.id"
            />
            <UButton
              icon="i-lucide-plus"
              label="New workspace"
              size="sm"
              :to="{ name: 'newworkspace', query: { game: gameGroup.id } }"
            />
          </template>
        </header>
        <div class="flex flex-wrap gap-3">
          <article
            v-for="workspace in gameGroup.workspaces"
            :key="workspace.id"
            class="flex h-26 w-72 cursor-pointer flex-col gap-1.5 rounded-tile bg-muted p-3 ring ring-default hover:bg-elevated"
            role="button"
            tabindex="0"
            @click="open(workspace)"
            @keydown.enter.self="open(workspace)"
          >
            <div class="flex items-center gap-2">
              <span class="min-w-0 truncate text-13 text-highlighted">{{ workspace.name }}</span>
              <UBadge v-if="workspace.id === openWorkspace?.id" color="primary" label="Open" />
              <UBadge v-else-if="isOpening && openingId === workspace.id" label="Opening…" />
              <UDropdownMenu :content="{ align: 'end' }" :items="listMenu(workspace)">
                <UButton
                  :aria-label="`More for ${workspace.name}`"
                  class="ml-auto"
                  icon="i-lucide-ellipsis"
                  size="xs"
                  square
                  variant="ghost"
                  @click.stop
                />
              </UDropdownMenu>
            </div>
            <p v-if="workspace.openError" class="flex items-center gap-2 text-12 text-error">
              <span class="min-w-0 flex-1 truncate" :title="workspace.openError">
                {{ formatError(workspace.openError) }}
              </span>
              <UButton label="Try again" size="xs" @click.stop="enterWorkspace(workspace.id)" />
            </p>
            <p v-else class="truncate text-12 text-dimmed">{{ describeWorkspace(workspace) }}</p>
            <div class="mt-auto flex items-center gap-1 overflow-hidden">
              <OriginPicture
                v-for="mod in workspace.mods ?? []"
                :key="mod.id"
                :color="mod.color"
                :has-name="false"
                :name="mod.name"
                :picture="mod.thumbnail"
              />
              <span v-if="!workspace.mods?.length" class="text-12 text-dimmed">
                No mods, game files only
              </span>
            </div>
          </article>
          <p v-if="gameGroup.workspaces.length === 0" class="text-13 text-dimmed">
            No workspace of this game yet.
          </p>
        </div>
      </section>
    </template>

    <Teleport v-if="isShown" defer to="#status-bar-facts">
      <UButton label="Licenses" size="xs" variant="ghost" @click="runCommand('help.licenses')" />
      <UButton
        color="error"
        label="Reset all PMT data"
        size="xs"
        variant="ghost"
        @click="askReset"
      />
    </Teleport>

    <UModal
      description="Add one that Steam knows or another folder, pick another folder for one that moved, or delete one that no workspace uses."
      :open="installsGame !== undefined"
      :title="`Installs of ${installsGame?.name}`"
      :ui="{ content: 'sm:max-w-2xl' }"
      @update:open="installsGameId = ID.$zero"
    >
      <template #body>
        <InstallPicker
          v-if="installsGame"
          can-add
          :game="installsGame"
          :installs="shownInstalls"
          :open-workspace="openWorkspace"
          @remove="removeInstall"
          @save="saveInstall"
        />
      </template>
    </UModal>

    <UModal
      v-model:open="isResetOpen"
      description="Every install and workspace is taken out of PMT, and what PMT read and kept of them is deleted. The games, the mods and the agent folders stay."
      title="Reset all PMT data?"
      :ui="{ footer: 'justify-end' }"
    >
      <template #body>
        <div class="flex flex-col gap-3 text-13">
          <p class="text-toned">These folders are deleted:</p>
          <ul class="flex flex-col gap-0.5 font-mono text-12 text-highlighted">
            <li v-for="path in resetPaths ?? []" :key="path" class="break-all">{{ path }}</li>
          </ul>
          <UFormField :label="`Type ${RESET_WORD} to go ahead`">
            <UInput v-model="typedReset" class="w-full" />
          </UFormField>
        </div>
      </template>
      <template #footer>
        <UButton label="Cancel" @click="isResetOpen = false" />
        <UButton
          color="error"
          :disabled="typedReset !== RESET_WORD"
          label="Reset all PMT data"
          variant="solid"
          @click="reset"
        />
      </template>
    </UModal>
  </div>
</template>
