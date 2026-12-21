<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, onActivated, onDeactivated, ref } from "vue";
import { RouterLink } from "vue-router";

import { findOpeningPage } from "@/app/pages";
import { useCommands } from "@/app/useCommands";
import { useFrame } from "@/app/useFrame";
import { useInstalls } from "@/app/useInstalls";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import InstallPicker from "@/components/InstallPicker.vue";
import OriginPicture from "@/components/OriginPicture.vue";
import PageHead from "@/components/PageHead.vue";
import { formatCount, formatError, formatScan } from "@/lib/format";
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
import { DumpsState } from "@internal/schema";
import { SettingKey } from "@services/app";
import type { Workspace } from "@services/workspace";

const { runCommand } = useCommands();
const frame = useFrame();
const { openWorkspace, readSetting } = useSettings();
const { workspacesState, enterWorkspace, removeWorkspace } = useWorkspaces();
const { installsState, listGameInstalls, saveInstall, removeInstall } = useInstalls();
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

// The open workspace's card goes to the page a workspace opens on.
const openingPage = computed(() =>
  findOpeningPage(
    readSetting(SettingKey.OpensOnSetting, ""),
    readSetting(SettingKey.PagesSetting, []),
  ),
);

// The workspaces stand under their game, and under "No game" where PMT has their install no
// longer.
const NO_MODS = "No mods, game files only";
const gameGroups = computed(() => {
  const ofGames = (games.value ?? []).map((game) => ({
    id: game.id,
    name: game.name,
    hasGame: true,
    workspaces: workspaces.value.filter((workspace) => workspace.game === game.id),
  }));
  const ofNone = {
    id: ID.$zero,
    name: "No game",
    hasGame: false,
    workspaces: workspaces.value.filter((workspace) => workspace.game === ID.$zero),
  };

  return ofNone.workspaces.length === 0 ? ofGames : [...ofGames, ofNone];
});

function describeWorkspace(workspace: Workspace) {
  const install = installs.value.find((other) => other.id === workspace.installId);
  const modCount = formatCount(workspace.mods?.length ?? 0, "mod");

  return `${modCount}, ${install ? formatScan(install, Date.now()) : "no install set"}`;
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
const shownInstalls = computed(() => listGameInstalls(installsGameId.value));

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
  <div class="h-full overflow-y-auto">
    <div class="mx-auto flex w-full max-w-268 flex-col gap-5.5 px-6 pt-6.5 pb-6">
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
          class="rounded-tile bg-elevated px-4.5 pt-4 pb-4.5 ring ring-accented"
        >
          <div class="flex items-center gap-3">
            <img
              alt=""
              class="size-8.5 shrink-0 rounded-md"
              :src="findGameIcon(openWorkspace.game)"
            />
            <div class="flex min-w-0 flex-1 flex-col">
              <span class="flex items-center gap-2 text-16 text-highlighted">
                <span class="truncate">{{ openWorkspace.name }}</span>
                <UBadge color="primary" label="Open" />
              </span>
              <span class="truncate text-12 text-dimmed">
                {{ formatScan(openWorkspace.install, Date.now()) }}
              </span>
            </div>
            <UButton
              v-if="openingPage"
              color="primary"
              :icon="openingPage.icon"
              :label="`Go to ${openingPage.title}`"
              :to="{ name: openingPage.name }"
              variant="solid"
            />
            <UButton label="Settings" @click="frame.openSettings('workspace')" />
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
          <div class="mt-4 grid grid-cols-3 gap-6 text-12 text-toned">
            <div>
              <h3 class="mb-1.5 font-medium text-dimmed">Load order</h3>
              <div class="flex flex-wrap gap-1.5">
                <OriginPicture
                  v-for="mod in openWorkspace.mods ?? []"
                  :key="mod.id"
                  class="h-6.5 rounded-md bg-muted pr-2.25 pl-1.5 font-medium ring ring-default"
                  :color="mod.color"
                  :name="mod.name"
                  size="sm"
                />
                <span v-if="!openWorkspace.mods?.length">{{ NO_MODS }}</span>
              </div>
            </div>
            <div v-if="openWorkspace.dumpsLabel.label">
              <h3 class="mb-1.5 font-medium text-dimmed">Game documentation</h3>
              <button
                class="flex items-center gap-1.5 text-left hover:text-highlighted"
                :title="openWorkspace.dumpsLabel.sentence"
                type="button"
                @click="runCommand('dumps.guide')"
              >
                <UIcon
                  v-if="openWorkspace.dumps.dumpsState === DumpsState.DumpsOwn"
                  class="size-3.25 shrink-0 text-success"
                  name="i-lucide-check"
                />
                {{ openWorkspace.dumpsLabel.label }}
              </button>
            </div>
          </div>
        </section>

        <section v-for="gameGroup in gameGroups" :key="gameGroup.id">
          <header class="mb-2 flex h-7 items-center gap-2.25">
            <img
              v-if="gameGroup.hasGame"
              alt=""
              class="size-4.5 shrink-0 rounded-sm"
              :src="findGameIcon(gameGroup.id)"
            />
            <h2 class="text-14 font-semibold text-highlighted">{{ gameGroup.name }}</h2>
            <span class="min-w-0 flex-1 truncate text-12 text-dimmed">
              {{ formatCount(gameGroup.workspaces.length, "workspace") }}
            </span>
            <template v-if="gameGroup.hasGame">
              <UButton label="Installs…" variant="ghost" @click="installsGameId = gameGroup.id" />
              <UButton
                icon="i-lucide-plus"
                label="New workspace"
                :to="{ name: 'newworkspace', query: { game: gameGroup.id } }"
                variant="ghost"
              />
            </template>
          </header>
          <p v-if="gameGroup.workspaces.length === 0" class="text-13 text-dimmed">
            No workspace of this game yet.
          </p>
          <div v-else class="grid grid-cols-3 gap-3.5">
            <article
              v-for="workspace in gameGroup.workspaces"
              :key="workspace.id"
              class="flex h-27.5 cursor-pointer flex-col rounded-tile bg-muted pt-3 pr-3 pb-3.5 pl-3.75 ring ring-default hover:bg-elevated"
              role="button"
              tabindex="0"
              @click="open(workspace)"
              @keydown.enter.self="open(workspace)"
            >
              <div class="flex h-6.5 items-center gap-2">
                <span class="min-w-0 truncate text-14 font-semibold text-highlighted">
                  {{ workspace.name }}
                </span>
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
              <p
                v-if="workspace.openError"
                class="mt-0.75 flex items-center gap-2 text-12 text-error"
              >
                <span class="min-w-0 flex-1 truncate" :title="workspace.openError">
                  {{ formatError(workspace.openError) }}
                </span>
                <UButton label="Try again" size="xs" @click.stop="enterWorkspace(workspace.id)" />
              </p>
              <p v-else class="mt-0.75 truncate text-12 text-dimmed">
                {{ describeWorkspace(workspace) }}
              </p>
              <div class="mt-auto flex items-center gap-1.75 overflow-hidden">
                <OriginPicture
                  v-for="mod in workspace.mods ?? []"
                  :key="mod.id"
                  :color="mod.color"
                  :has-name="false"
                  :name="mod.name"
                  :picture="mod.thumbnail"
                />
                <span v-if="!workspace.mods?.length" class="text-12 text-dimmed">{{
                  NO_MODS
                }}</span>
              </div>
            </article>
          </div>
        </section>
      </template>

      <Teleport v-if="isShown" defer to="#status-bar-items">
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
  </div>
</template>
