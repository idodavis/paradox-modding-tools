<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { until, useEventBus } from "@vueuse/core";
import { uniqBy } from "es-toolkit";
import { computed, shallowRef } from "vue";
import { useRouter } from "vue-router";

import { LAUNCHES } from "@/app/commands";
import { homeRoute, useShown } from "@/app/pages";
import GameInstalls from "@/components/GameInstalls.vue";
import InstallsDialog from "@/components/InstallsDialog.vue";
import InstallVersion from "@/components/InstallVersion.vue";
import ModAvatar from "@/components/ModAvatar.vue";
import OriginChip from "@/components/OriginChip.vue";
import SeverityCounts from "@/components/SeverityCounts.vue";
import StatusFacts from "@/components/StatusFacts.vue";
import TermInfo from "@/components/TermInfo.vue";
import { describeLexicon, describeScan, plural } from "@/lib/format";
import { deleteStored, workspaceKey } from "@/lib/storage";
import { reportQuery } from "@/queries/health";
import { gamesQuery, stateQuery, workspacesQuery } from "@/queries/workspace";
import { gameIcon } from "@/stores/settings";
import { COMMAND_BUS } from "@/stores/windows";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { Workspace } from "@services/app/models";
import type { ListedWorkspace } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

const FOCUS_RING =
  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary";

const router = useRouter();
const toast = useToast();
const store = useWorkspaceStore();
const commandBus = useEventBus(COMMAND_BUS);
const resetting = shallowRef(false);
const confirmation = shallowRef("");
const visible = useShown();

const { data: workspaces, isPending } = useQuery(workspacesQuery);
const { data: games } = useQuery(gamesQuery);
const { data: state } = useQuery(stateQuery);
const { data: report } = useQuery(() => ({
  ...reportQuery(store.listModIds()),
  enabled: store.isOpen(),
}));

const rows = computed(() => workspaces.value ?? []);
const active = computed(() => rows.value.find((row) => row.record.id === store.activeId()));
const isListingInstalls = shallowRef(false);
/** Each game's workspaces but the active one, whose card stands above them. */
const groups = computed(() =>
  [...(games.value ?? []), undefined]
    .map((game) => ({
      game,
      cards: rows.value.filter((row) => row !== active.value && row.game?.id === game?.id),
    }))
    .filter((group) => group.cards.length),
);
const summary = computed(() => {
  const gameCount = uniqBy(rows.value, (row) => row.game?.id).length;

  return `${plural(rows.value.length, "workspace")} across ${plural(gameCount, "game")}.`;
});
const dumps = computed(() => (store.isOpen() ? state.value?.dumps : undefined));
// The dump folders are left out when there are none, as when PMT reads its own copy.
const lexicon = computed(() => {
  if (!state.value) return "";
  const count = state.value.dumps.folders?.length ?? 0;
  const folders = count ? `, from ${plural(count, "dump folder")}` : "";

  return `${describeLexicon(state.value)}${folders}.`;
});

const { mutate: resetData, isLoading: resettingData } = useMutation({
  mutation: async () => {
    const removed = rows.value;
    await workspace.ResetData();

    return removed;
  },
  onSuccess: (removed) => {
    store.open("");
    removed.forEach(({ record }) => deleteStored(workspaceKey(record.id)));
    resetting.value = false;
    confirmation.value = "";
    toast.add({ title: "PMT's data was reset", color: "success" });
  },
});

/**
 * Goes to the page a workspace opens on, which makes it the active one. Given an action, it stays
 * on the page where the workspace is already open, and runs the action once the workspace is open.
 * It runs nothing if the page change fails.
 */
async function open(record: Workspace, action?: () => void): Promise<void> {
  if (!action || record.id !== store.activeId() || !store.isOpen()) {
    // This page stays where another app window shows the other, with the workspace switched.
    const failure = await router.push(homeRoute(record));
    if (!action || (failure && record.id !== store.activeId())) return;
    await until(() => store.isOpen()).toBe(true, { timeout: 10_000 });
  }

  action();
}

/** Opens Settings on a workspace's own page, and the workspace first if it is not the open one. */
function openSettings(record: Workspace): Promise<void> {
  return open(record, () => commandBus.emit("settings.open", "workspace"));
}

function describeMenu(row: ListedWorkspace): DropdownMenuItem[] {
  const { record } = row;
  const isActive = row === active.value;

  return [
    ...LAUNCHES.map(({ label, icon, onSelect }) => ({
      label: isActive ? label : `Open and ${label.toLowerCase()}`,
      icon,
      onSelect: () => void open(record, () => onSelect?.()),
    })),
    {
      label: isActive ? "Settings" : "Open its settings",
      icon: "i-lucide-settings",
      onSelect: () => void openSettings(record),
    },
    {
      label: "Remove from PMT…",
      icon: "i-lucide-trash-2",
      color: "error",
      onSelect: () => void store.remove(record),
    },
  ];
}
</script>

<template>
  <div class="flex h-full justify-center overflow-y-auto px-6 py-6">
    <div class="flex w-280 max-w-full flex-col gap-6 self-start">
      <div class="flex items-center gap-4">
        <div class="flex min-w-0 flex-col gap-0.5">
          <h1 class="text-20">Library</h1>
          <p class="text-13 text-dimmed">
            {{ summary }} A workspace is one game install plus the mods you load with it.
          </p>
        </div>
        <span class="grow" />
        <UButton
          label="Game installs…"
          variant="ghost"
          size="md"
          @click="isListingInstalls = true"
        />
        <UButton
          label="New mod"
          size="md"
          :to="{ name: 'new-workspace', query: { mods: 'new' } }"
        />
        <UButton
          label="New workspace"
          icon="i-lucide-plus"
          color="primary"
          variant="solid"
          size="md"
          :to="{ name: 'new-workspace' }"
        />
      </div>

      <template v-if="!isPending && !rows.length">
        <section class="grid grid-cols-2 gap-4">
          <div class="flex flex-col gap-3.5 rounded-lg border border-default bg-muted p-6">
            <UIcon name="i-lucide-file-plus" class="size-5 text-dimmed" />
            <div class="flex flex-col gap-1">
              <h2 class="text-16">Make a New Mod</h2>
              <p class="text-13 text-toned">
                Pick the game and name your mod. PMT makes its folders, its descriptor and a
                localization file, then opens it in Code.
              </p>
            </div>
            <div class="flex flex-wrap gap-3.5">
              <span
                v-for="game in games"
                :key="game.id"
                class="flex items-center gap-1.5 text-12 text-toned"
              >
                <img :src="gameIcon(game.id)" :alt="game.name" class="size-4.5 rounded-sm" />{{
                  game.name
                }}
              </span>
            </div>
            <UButton
              label="Make a new mod"
              trailing-icon="i-lucide-arrow-right"
              color="primary"
              variant="solid"
              size="md"
              class="self-start"
              :to="{ name: 'new-workspace', query: { mods: 'new' } }"
            />
          </div>
          <div class="flex flex-col gap-3.5 rounded-lg border border-default bg-muted p-6">
            <UIcon name="i-lucide-folder" class="size-5 text-dimmed" />
            <div class="flex flex-col gap-1">
              <h2 class="text-16">Work on a Mod I Have</h2>
              <p class="text-13 text-toned">
                Choose your mod's folder. PMT sets up a workspace with it and its game, and Health
                lists its problems.
              </p>
            </div>
            <UButton
              label="Choose a mod folder"
              size="md"
              class="mt-auto self-start"
              :to="{ name: 'new-workspace' }"
            />
          </div>
        </section>

        <section class="flex flex-col gap-2.5">
          <div class="flex items-center gap-2">
            <span class="text-13 font-semibold">Found on This Computer</span>
            <span class="text-12 text-dimmed">
              PMT reads each game's files from its install. Nothing is changed in them.
            </span>
          </div>
          <div
            class="flex flex-col divide-y divide-default rounded-lg border border-default bg-muted"
          >
            <GameInstalls
              v-for="game in games"
              v-slot="{ recorded, detected }"
              :key="game.id"
              :game-id="game.id"
            >
              <div
                v-for="install in [...recorded, ...detected]"
                :key="install.path"
                class="flex h-11 items-center gap-2.5 px-3.5"
              >
                <img :src="gameIcon(game.id)" :alt="game.name" class="size-4.5 rounded-sm" />
                <span class="w-45 shrink-0 text-13 font-medium">{{ game.name }}</span>
                <InstallVersion
                  :install="install"
                  class="w-36 shrink-0 text-12 text-dimmed first-letter:uppercase"
                />
                <span class="min-w-0 grow truncate font-mono text-12 text-dimmed">{{
                  install.path
                }}</span>
              </div>
            </GameInstalls>
          </div>
          <p class="text-12 text-dimmed">
            To pick an install, its language and several mods yourself, use
            <RouterLink :to="{ name: 'new-workspace' }" class="text-secondary hover:underline"
              >New workspace</RouterLink
            >.
          </p>
        </section>
      </template>

      <UContextMenu v-if="active" :items="describeMenu(active)">
        <section
          class="flex flex-col gap-4 rounded-lg border border-accented bg-elevated p-5"
          :class="FOCUS_RING"
          role="link"
          tabindex="0"
          :aria-label="active.record.name"
          @click.self="open(active.record)"
          @keydown.enter.self="open(active.record)"
          @keydown.space.self.prevent="open(active.record)"
        >
          <div class="flex items-center gap-3">
            <img
              v-if="active.game"
              :src="gameIcon(active.game.id)"
              :alt="active.game.name"
              class="size-9 rounded-lg"
            />
            <div class="flex min-w-0 flex-col gap-0.5">
              <div class="flex items-center gap-2">
                <span class="truncate text-16">{{ active.record.name }}</span>
                <UBadge label="Active" color="primary" />
              </div>
              <span v-if="active.install.id" class="text-12 text-dimmed">
                {{ active.install.name }} <InstallVersion :install="active.install" />,
                {{ describeScan(active.install.scannedAt) }}
              </span>
            </div>
            <span class="grow" />
            <UButton
              label="Open Code"
              icon="i-lucide-code"
              color="primary"
              variant="solid"
              size="md"
              :to="{ name: 'code', params: { id: active.record.id } }"
            />
            <UButton
              label="Health"
              size="md"
              :to="{ name: 'health', params: { id: active.record.id } }"
            />
            <UButton label="Settings" size="md" @click="openSettings(active.record)" />
            <UDropdownMenu :items="describeMenu(active)">
              <UButton icon="i-lucide-ellipsis" size="md" square aria-label="More" />
            </UDropdownMenu>
          </div>
          <div
            v-if="store.failure?.id === active.record.id"
            class="flex items-start gap-2 text-12 text-error"
          >
            <UIcon name="i-lucide-circle-alert" class="mt-0.5 size-3.5 shrink-0" />
            <span class="min-w-0 grow whitespace-pre-wrap">{{ store.failure.reason }}</span>
            <UButton label="Try again" size="xs" @click="store.open(active.record.id)" />
          </div>
          <div class="grid grid-cols-3 gap-6">
            <div class="flex min-w-0 flex-col gap-2">
              <span class="flex items-center gap-1 text-12 font-medium text-toned">
                Load Order
                <TermInfo term="load order" />
              </span>
              <div class="flex flex-wrap gap-1.5">
                <OriginChip :origin="VANILLA" />
                <OriginChip v-for="mod in active.mods ?? []" :key="mod.id" :origin="mod.id" />
              </div>
            </div>
            <div class="flex min-w-0 flex-col gap-2">
              <span class="flex items-center gap-1 text-12 font-medium text-toned">
                Game Documentation
                <TermInfo term="game documentation" />
              </span>
              <button
                v-if="dumps"
                type="button"
                class="flex h-5 items-center gap-1.25 self-start text-12 text-toned hover:text-highlighted"
                @click="commandBus.emit('docs.guide')"
              >
                <UIcon
                  :name="dumps.current ? 'i-lucide-check' : 'i-lucide-triangle-alert'"
                  class="size-3.5"
                  :class="dumps.current ? 'text-success' : 'text-warning'"
                />
                {{ dumps.label }}
              </button>
              <span v-if="dumps && !dumps.current" class="text-12 text-dimmed">
                It may be older than {{ state?.install.version || "the game" }}.
                <UButton
                  label="Get the game's own"
                  variant="link"
                  color="secondary"
                  size="xs"
                  class="p-0"
                  @click="commandBus.emit('docs.guide')"
                />
              </span>
              <span v-else class="text-12 text-dimmed">{{
                dumps ? lexicon : "Read when you open Code."
              }}</span>
            </div>
            <div class="flex min-w-0 flex-col gap-2">
              <span class="text-12 font-medium text-toned">Health</span>
              <template v-if="report">
                <SeverityCounts :counts="report.counts" />
                <span class="text-12 text-dimmed">From the last scan.</span>
              </template>
              <span v-else class="text-12 text-dimmed">Counted when you open Code.</span>
            </div>
          </div>
        </section>
      </UContextMenu>

      <section v-for="group in groups" :key="group.game?.id ?? ''" class="flex flex-col gap-3">
        <div class="flex items-center gap-2.5">
          <img
            v-if="group.game"
            :src="gameIcon(group.game.id)"
            :alt="group.game.name"
            class="size-4.5 rounded-sm"
          />
          <span class="text-13 font-semibold">{{ group.game?.name ?? "No game" }}</span>
          <span class="text-12 text-dimmed">{{ plural(group.cards.length, "workspace") }}</span>
          <span class="grow" />
          <UButton
            label="New workspace"
            icon="i-lucide-plus"
            variant="ghost"
            size="xs"
            :to="{ name: 'new-workspace', query: { game: group.game?.id } }"
          />
        </div>
        <div class="grid grid-cols-3 gap-4">
          <UContextMenu v-for="row in group.cards" :key="row.record.id" :items="describeMenu(row)">
            <div
              class="flex min-w-0 cursor-pointer flex-col gap-3 rounded-lg border border-default bg-muted p-4 hover:border-accented"
              :class="FOCUS_RING"
              role="link"
              tabindex="0"
              @click="open(row.record)"
              @keydown.enter.self="open(row.record)"
              @keydown.space.self.prevent="open(row.record)"
            >
              <div class="flex min-w-0 items-center gap-2">
                <span class="truncate text-13 font-semibold">{{ row.record.name }}</span>
                <span class="grow" />
                <UDropdownMenu :items="describeMenu(row)">
                  <UButton
                    icon="i-lucide-ellipsis"
                    variant="ghost"
                    size="sm"
                    square
                    aria-label="More"
                    @click.stop
                  />
                </UDropdownMenu>
              </div>
              <span v-if="!row.install.id" class="flex items-center gap-1.25 text-12 text-warning">
                <UIcon name="i-lucide-triangle-alert" class="size-3.5" />No install set
              </span>
              <span v-else class="text-12 text-dimmed">
                {{ row.install.name }} <InstallVersion :install="row.install" />,
                {{ describeScan(row.install.scannedAt) }}
              </span>
              <div class="flex flex-wrap gap-1.5">
                <UTooltip v-for="mod in row.mods ?? []" :key="mod.id" :text="mod.descriptor.name">
                  <ModAvatar :mod="mod" />
                </UTooltip>
                <span v-if="!row.mods?.length" class="text-12 text-dimmed"
                  >No mods, game files only</span
                >
              </div>
            </div>
          </UContextMenu>
        </div>
      </section>
    </div>

    <InstallsDialog
      v-if="games?.length"
      v-model:open="isListingInstalls"
      :game-id="active?.game?.id ?? games[0]!.id"
    />

    <StatusFacts :facts="[{ label: 'Workspaces', value: `${rows.length}` }]" />
    <Teleport v-if="visible" defer to="#status-end">
      <button type="button" class="h-6 hover:underline" @click="commandBus.emit('help.licenses')">
        Licenses
      </button>
      <UModal
        v-model:open="resetting"
        title="Reset all of PMT's data?"
        description="Mods, game files and your settings stay."
      >
        <button type="button" class="h-6 text-error hover:underline">Reset all PMT data</button>
        <template #body>
          <ul class="flex list-disc flex-col gap-1 ps-4 text-13 text-toned">
            <li>
              Every workspace is removed from PMT, and every install record: add your installs
              again.
            </li>
            <li>
              The workspaces' own folders stay in Documents, under Paradox Modding Tools, with their
              agents' files and the text and pictures of their collections.
            </li>
            <li>
              The history of the games' versions stays, so Patch Center can still compare with a
              version you no longer have.
            </li>
            <li>The caches are cleared, so the next open scans the game again.</li>
          </ul>
          <UFormField label="Type RESET to confirm" class="mt-4">
            <UInput v-model="confirmation" placeholder="RESET" />
          </UFormField>
        </template>
        <template #footer="{ close }">
          <span class="grow" />
          <UButton label="Cancel" @click="close" />
          <UButton
            label="Reset all data"
            color="error"
            variant="soft"
            :disabled="confirmation !== 'RESET'"
            :loading="resettingData"
            @click="resetData()"
          />
        </template>
      </UModal>
    </Teleport>
  </div>
</template>
