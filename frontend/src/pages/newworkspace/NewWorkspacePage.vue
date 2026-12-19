<script setup lang="ts">
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { computed, onActivated, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { useFrame } from "@/app/useFrame";
import { useInstalls } from "@/app/useInstalls";
import { FRAME_SETTINGS, useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import AddModsDialog from "@/components/AddModsDialog.vue";
import InstallPicker from "@/components/InstallPicker.vue";
import ModList from "@/components/ModList.vue";
import NewModForm from "@/components/NewModForm.vue";
import PageHead from "@/components/PageHead.vue";
import TipStrip from "@/components/TipStrip.vue";
import { ORIGIN_COLORS } from "@/lib/color";
import { formatError } from "@/lib/format";
import { findGameIcon } from "@/lib/game";
import { splitPath } from "@/lib/path";
import {
  gamesQuery,
  knownModsQuery,
  newModsQuery,
  playsetsQuery,
  useCreateWorkspace,
} from "@/queries/workspace";
import { ID } from "@internal/install";
import type { NewModOptions, Playset } from "@internal/install";
import { Language } from "@internal/loc";
import type { Install } from "@services/app";
import type { AddedMod } from "@services/workspace";

import NewWorkspaceModFiles from "./NewWorkspaceModFiles.vue";

const { game = ID.$zero, mods = "" } = defineProps<{
  /** The id of the game the page opens on, from its address. */
  game?: ID;
  /** "new" where the page opens with a new mod in its list, from its address. */
  mods?: string;
}>();

const router = useRouter();
const frame = useFrame();
const { openWorkspace, readSetting, writeSetting } = useSettings();
const { enterWorkspace } = useWorkspaces();

const hasTips = computed({
  get: () => readSetting(FRAME_SETTINGS.tips, true),
  set: (newHasTips) => writeSetting(FRAME_SETTINGS.tips, newHasTips),
});

// 1. The game and its install: the game of the open workspace until one is picked, and its first
// added install until another is.
const { data: games } = useQuery(gamesQuery);
const { installsState, saveInstall, removeInstall } = useInstalls();
const pickedGameId = ref(ID.$zero);
const pickedInstallId = ref("");
const gameId = computed(() => pickedGameId.value || (openWorkspace.value?.game ?? ID.$zero));
const pickedGame = computed(() => games.value?.find((other) => other.id === gameId.value));

function listInstalls(ofGame: ID) {
  return (installsState.value.data ?? []).filter((install) => install.game === ofGame);
}

const gameInstalls = computed(() => listInstalls(gameId.value));
const install = computed(() => {
  const added = gameInstalls.value.filter((other) => other.id !== "");

  return added.find((other) => other.id === pickedInstallId.value) ?? added.at(0);
});
const installId = computed({
  get: () => install.value?.id ?? "",
  set: (newInstallId) => {
    pickedInstallId.value = newInstallId;
  },
});
const gameCards = computed(() =>
  (games.value ?? []).map((other) => {
    const [first] = listInstalls(other.id);

    return {
      game: other,
      isFound: first !== undefined,
      summary: first === undefined ? "Not found on this computer" : first.version,
    };
  }),
);

async function addInstall(saved: Omit<Install, "scannedAt">) {
  const id = await saveInstall(saved);
  if (id !== "") {
    pickedInstallId.value = id;
  }
}

/**
 * Picks a game. The mods of the game before it go, and a new mod stays without that game's folders
 * and dependencies. Where the game has no install added and a store knows one, that one is added.
 */
async function pickGame(id: ID) {
  if (id !== gameId.value) {
    listed.value = listed.value.flatMap((mod) =>
      mod.new
        ? [{ ...mod, new: { ...mod.new, parentFolder: "", folders: null, dependencies: [] } }]
        : [],
    );
    addedPlaysets.value = [];
  }
  pickedGameId.value = id;
  pickedInstallId.value = "";

  const installs = listInstalls(id);
  const [first] = installs;
  if (first !== undefined && installs.every((other) => other.id === "")) {
    await addInstall(first);
  }
}

// 2. The mods, in load order.
/** A mod of the list: one to add, with an id to tell it by while the list is reordered. */
interface ListedMod extends AddedMod {
  id: string;
}

const listed = ref<ListedMod[]>([]);
const addedPlaysets = ref<Playset[]>([]);
const listedFolders = computed(() => listed.value.flatMap((mod) => (mod.new ? [] : [mod.folder])));

// Go is asked of the listed folders too, since one the user browsed for is in no list of its own.
const { data: knownMods, isPlaceholderData: isAskingKnownMods } = useQuery(() => ({
  ...knownModsQuery({ installId: installId.value, otherFolders: listedFolders.value }),
  enabled: installId.value !== "",
  placeholderData: (previous) => previous,
}));
const { data: playsets } = useQuery(() => ({
  ...playsetsQuery(installId.value),
  enabled: installId.value !== "",
}));

function findKnownMod(folder: string) {
  return knownMods.value?.find((known) => known.folder === folder);
}

const rows = computed({
  get: () =>
    listed.value.map((mod, position) => {
      const known = findKnownMod(mod.folder);

      return {
        id: mod.id,
        name: mod.new
          ? mod.new.name.trim() || "New mod"
          : (known?.name ?? splitPath(mod.folder).name),
        thumbnail: known?.thumbnail ?? "",
        color: ORIGIN_COLORS[position % ORIGIN_COLORS.length],
        mod,
        known,
        // Go lists no folder that holds no mod of the game.
        isNoMod: !mod.new && !known && knownMods.value !== undefined && !isAskingKnownMods.value,
      };
    }),
  set: (newRows) => {
    setOrder(newRows.map(({ mod }) => mod));
  },
});

/** Returns the mods of a list that are on disk, each as a descriptor names a dependency. */
function listDependencyChoices(above: ListedMod[]) {
  return above.flatMap((mod) => {
    const known = findKnownMod(mod.folder);

    return known ? [{ id: known.descriptor.id, name: known.descriptor.name || known.name }] : [];
  });
}

/** Lists the mods in another order, or fewer of them. A new mod then needs only mods above it. */
function setOrder(newListed: ListedMod[]) {
  listed.value = newListed.map((mod, position) => {
    if (!mod.new) {
      return mod;
    }

    const names = listDependencyChoices(newListed.slice(0, position)).map((choice) => choice.name);
    const dependencies = (mod.new.dependencies ?? []).filter((needed) =>
      names.includes(needed.name),
    );

    return { ...mod, new: { ...mod.new, dependencies } };
  });
}

function setMod(id: string, changed: Partial<AddedMod>) {
  listed.value = listed.value.map((mod) => (mod.id === id ? { ...mod, ...changed } : mod));
}

function removeMod(id: string) {
  setOrder(listed.value.filter((mod) => mod.id !== id));
}

function addMods(folders: string[]) {
  const added = folders.map((folder) => ({
    id: crypto.randomUUID(),
    folder,
    isExternal: findKnownMod(folder)?.isInWorkshop ?? false,
    new: null,
    thumbnail: "",
  }));

  listed.value = [...listed.value, ...added];
}

function addNewMod() {
  const options: NewModOptions = {
    name: "",
    description: "",
    parentFolder: "",
    folders: null,
    language: Language.$zero,
    dependencies: [],
  };

  listed.value = [
    ...listed.value,
    { id: crypto.randomUUID(), folder: "", isExternal: false, new: options, thumbnail: "" },
  ];
}

const addModsDialog = useOverlay().create(AddModsDialog);

async function pickMods() {
  const added = await addModsDialog.open({
    knownMods: knownMods.value ?? [],
    playsets: playsets.value ?? [],
    listedFolders: listedFolders.value,
  });
  if (added) {
    addMods(added.folders);
    addedPlaysets.value = [...new Set([...addedPlaysets.value, ...added.playsets])];
  }
}

function describeOwner(mod: ListedMod) {
  if (mod.new) {
    return "A mod you make is yours";
  }
  return findKnownMod(mod.folder)?.isInWorkshop
    ? "Steam's own copy is always external: read only, never published"
    : "Switch between yours, to edit and publish, and external, which PMT never changes";
}

// 3. The workspace: named for the playset or for the first mod of the user's own until they name
// it, in the game's base language until they pick another. A language is kept as the workspace's
// own only where it is not the one in force already.
const typedName = ref<string>();
const suggestedName = computed(() => {
  const own = rows.value.find(({ mod, isNoMod }) => !mod.isExternal && !isNoMod);

  return addedPlaysets.value.at(0)?.name ?? own?.mod.new?.name ?? own?.name ?? "";
});
const name = computed({
  get: () => typedName.value ?? suggestedName.value,
  set: (newName) => {
    typedName.value = newName;
  },
});
const pickedLanguage = ref<Language>();
const language = computed({
  get: () => pickedLanguage.value ?? Language.BaseLanguage,
  set: (newLanguage) => {
    pickedLanguage.value = newLanguage;
  },
});
const languageChoices = computed(() =>
  (install.value?.languages ?? []).map((other) => ({ label: other.label, value: other.language })),
);
const ownSettings = computed(() =>
  language.value === readSetting(FRAME_SETTINGS.language, Language.BaseLanguage)
    ? {}
    : { [FRAME_SETTINGS.language]: language.value },
);

// What is made. A new mod is made in the workspace's language, with every folder its game lists
// until the user unticks one.
function makeNewOptions(options: NewModOptions): NewModOptions {
  const allFolders = (pickedGame.value?.modFolders ?? []).map((modFolder) => modFolder.folder);

  return { ...options, language: language.value, folders: options.folders ?? allFolders };
}

const newMods = computed(() =>
  listed.value.flatMap((mod) =>
    mod.new ? [{ id: mod.id, options: makeNewOptions(mod.new) }] : [],
  ),
);
const worthLooks = computed(() => {
  const otherVersions = rows.value.flatMap(({ id, name: modName, known }) =>
    known?.isForOtherVersion
      ? [
          {
            id,
            sentence: `${modName} is made for ${known.descriptor.gameVersion}, and the game is ${install.value?.version}.`,
            addedFolder: "",
          },
        ]
      : [],
  );
  const switchedOff = addedPlaysets.value.flatMap((playset) =>
    (playset.offFolders ?? [])
      .filter((folder) => listed.value.every((mod) => mod.folder !== folder))
      .map((folder) => ({
        id: folder,
        sentence: `${findKnownMod(folder)?.name ?? splitPath(folder).name} is switched off in ${playset.name}, so it was left out.`,
        addedFolder: folder,
      })),
  );

  return [...otherVersions, ...switchedOff];
});

// Go says what each new mod is made of, or why it cannot be made, and makes nothing. It is asked
// again with each change of what the user says.
const { state: madeState } = useQuery(() => ({
  ...newModsQuery({
    installId: installId.value,
    options: newMods.value.map((newMod) => newMod.options),
  }),
  enabled: installId.value !== "" && newMods.value.length > 0,
  placeholderData: (previous) => previous,
}));
const made = computed(() => (newMods.value.length > 0 ? (madeState.value.data ?? []) : []));

const { mutateAsync: createWorkspace, isLoading: isMaking } = useCreateWorkspace();
const heldBack = computed(() => {
  if (installId.value === "") {
    return "Pick a game and its install.";
  }
  if (newMods.value.some((newMod) => newMod.options.name.trim() === "")) {
    return "Name the new mod.";
  }

  const refused = made.value.find((newMod) => newMod.refusal !== "");
  if (refused) {
    return formatError(refused.refusal);
  }

  const noMod = rows.value.find(({ isNoMod }) => isNoMod);
  if (noMod) {
    return `Take ${noMod.name} out of the list: its folder holds no mod of ${pickedGame.value?.name}.`;
  }
  return name.value.trim() === "" ? "Name the workspace." : "";
});

// Go makes the workspace and every new mod, or nothing, and the mutation says why. The Library is
// shown while the workspace opens.
async function make() {
  const id = await createWorkspace({
    workspace: {
      id: "",
      name: name.value.trim(),
      installId: installId.value,
      mods: null,
      agentFolder: "",
      agentFolderColor: "",
      gameColor: "",
      ignoredPairs: null,
      settings: ownSettings.value,
    },
    mods: listed.value.map((mod) => ({
      folder: mod.folder,
      isExternal: mod.isExternal,
      new: mod.new && makeNewOptions(mod.new),
      thumbnail: mod.thumbnail,
    })),
  }).catch(() => "");
  if (id === "") {
    return;
  }

  await router.push({ name: "library" });
  await enterWorkspace(id);
}

// Each time the page is shown it holds what its address says and nothing of the time before.
onActivated(() => {
  listed.value = [];
  addedPlaysets.value = [];
  typedName.value = undefined;
  pickedLanguage.value = undefined;
  pickedGameId.value = ID.$zero;
  pickedInstallId.value = "";

  if (game !== ID.$zero) {
    void pickGame(game);
  }
  takeNewMod();
});

// "New mod…" is an order the address gives once. Taken, it leaves the address, so the command
// gives it again where this page is shown already.
watch(() => mods, takeNewMod);

function takeNewMod() {
  if (mods === "new") {
    addNewMod();
    void router.replace({ query: { ...router.currentRoute.value.query, mods: undefined } });
  }
}
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto p-6">
      <PageHead
        back-to="library"
        summary="One install of a game and the mods you load with it, in their load order."
        heading="New workspace"
      >
        <USwitch v-model="hasTips" label="I'm new to modding, show tips" />
      </PageHead>

      <div class="grid grid-cols-[minmax(0,1fr)_22rem] items-start gap-6">
        <div class="flex min-w-0 flex-col gap-6">
          <section class="flex flex-col gap-2.5">
            <h2 class="text-14 text-highlighted">1. Game</h2>
            <div class="flex flex-wrap gap-2" role="radiogroup">
              <button
                v-for="gameCard in gameCards"
                :key="gameCard.game.id"
                :aria-checked="gameCard.game.id === gameId"
                class="flex w-60 items-center gap-3 rounded-tile bg-muted p-3 text-left ring ring-default ring-inset hover:bg-elevated aria-checked:ring-2 aria-checked:ring-primary"
                :class="gameCard.isFound ? '' : 'opacity-60'"
                role="radio"
                type="button"
                @click="pickGame(gameCard.game.id)"
              >
                <img alt="" class="size-9 shrink-0" :src="findGameIcon(gameCard.game.id)" />
                <span class="flex min-w-0 flex-col">
                  <span class="truncate text-13 text-highlighted">{{ gameCard.game.name }}</span>
                  <span class="truncate text-12 text-dimmed">{{ gameCard.summary }}</span>
                </span>
              </button>
            </div>
            <InstallPicker
              v-if="pickedGame"
              v-model="installId"
              can-add
              can-pick
              :game="pickedGame"
              :installs="gameInstalls"
              :open-workspace="openWorkspace"
              @remove="removeInstall"
              @save="addInstall"
            />
          </section>

          <section class="flex flex-col gap-2.5">
            <div class="flex items-center gap-3">
              <h2 class="text-14 text-highlighted">2. Mods</h2>
              <span class="min-w-0 flex-1 truncate text-12 text-dimmed">
                In load order: the game reads them from the top down, after its own files.
              </span>
              <UButton
                :disabled="installId === ''"
                icon="i-lucide-list-plus"
                label="Add mods…"
                size="sm"
                @click="pickMods"
              />
              <UButton
                :disabled="installId === ''"
                icon="i-lucide-file-plus"
                label="New mod"
                size="sm"
                @click="addNewMod"
              />
            </div>
            <p
              v-if="rows.length === 0"
              class="rounded-tile bg-muted p-4 text-13 text-dimmed ring ring-default"
            >
              No mods yet. A workspace with none shows the game's own files.
            </p>
            <ModList v-else v-model="rows" can-drag>
              <template #default="{ row }">
                <UBadge v-if="row.mod.new" color="primary" label="New" />
                <span v-else-if="row.isNoMod" class="shrink-0 text-12 text-error">
                  No mod in this folder
                </span>
                <span
                  v-else
                  class="shrink-0 font-mono text-12"
                  :class="row.known?.isForOtherVersion ? 'text-warning' : 'text-dimmed'"
                >
                  {{ row.known && (row.known.descriptor.gameVersion || "no version") }}
                </span>
                <UButton
                  class="w-16 justify-center"
                  :disabled="row.mod.new !== null || row.known?.isInWorkshop"
                  :label="row.mod.isExternal ? 'External' : 'Yours'"
                  size="xs"
                  :title="describeOwner(row.mod)"
                  variant="ghost"
                  @click="setMod(row.id, { isExternal: !row.mod.isExternal })"
                />
                <UButton
                  :aria-label="`Take ${row.name} out of the list`"
                  icon="i-lucide-x"
                  size="xs"
                  square
                  variant="ghost"
                  @click="removeMod(row.id)"
                />
              </template>
              <template #below="{ row, position }">
                <NewModForm
                  v-if="row.mod.new && pickedGame"
                  class="border-t border-default p-3"
                  :dependency-choices="listDependencyChoices(listed.slice(0, position))"
                  :game="pickedGame"
                  :options="row.mod.new"
                  :thumbnail="row.mod.thumbnail"
                  @update:options="setMod(row.id, { new: $event })"
                  @update:thumbnail="setMod(row.id, { thumbnail: $event })"
                />
              </template>
            </ModList>
          </section>

          <section class="flex flex-col gap-2.5">
            <h2 class="text-14 text-highlighted">3. Workspace</h2>
            <div class="grid grid-cols-2 gap-4">
              <UFormField label="Name" required>
                <UInput v-model="name" class="w-full" placeholder="My workspace" />
              </UFormField>
              <UFormField
                help="PMT shows the game's texts in it, and a new mod's first localization file is made for it."
                label="Language"
              >
                <USelect
                  class="w-full"
                  :disabled="languageChoices.length === 0"
                  :items="languageChoices"
                  :model-value="languageChoices.length === 0 ? undefined : language"
                  placeholder="Pick a game first"
                  @update:model-value="language = $event"
                />
              </UFormField>
            </div>
          </section>
        </div>

        <aside class="flex min-w-0 flex-col gap-5">
          <section class="flex flex-col gap-2.5">
            <h2 class="text-14 text-highlighted">What it makes</h2>
            <p v-if="madeState.status === 'error'" class="text-12 text-error">
              {{ formatError(madeState.error) }}
            </p>
            <template v-else-if="pickedGame && installId !== ''">
              <NewWorkspaceModFiles
                v-for="(newMod, position) in newMods"
                :key="newMod.id"
                :game="pickedGame"
                :new-mod="made[position]"
                :options="newMod.options"
                @update:options="setMod(newMod.id, { new: $event })"
              />
            </template>
            <p class="text-12 text-dimmed">
              {{
                newMods.length === 0
                  ? "Nothing on disk: PMT keeps the workspace, and the folders of its mods stay as they are."
                  : "PMT keeps the workspace. The folders of the other mods stay as they are."
              }}
            </p>
          </section>
          <section v-if="worthLooks.length > 0" class="flex flex-col gap-2">
            <h2 class="text-14 text-highlighted">Worth a look</h2>
            <p
              v-for="worthLook in worthLooks"
              :key="worthLook.id"
              class="flex items-start gap-2 text-12 text-toned"
            >
              <UIcon class="mt-0.5 size-3.5 shrink-0 text-warning" name="i-lucide-triangle-alert" />
              <span class="min-w-0 flex-1">{{ worthLook.sentence }}</span>
              <UButton
                v-if="worthLook.addedFolder"
                label="Add it"
                size="xs"
                @click="addMods([worthLook.addedFolder])"
              />
            </p>
          </section>
          <UButton
            class="self-start"
            icon="i-lucide-circle-help"
            label="How a mod works"
            variant="link"
            @click="frame.openModWorks(gameId, newMods.at(0)?.options.name ?? '')"
          />
        </aside>
      </div>
    </div>

    <footer class="flex shrink-0 items-center gap-2 border-t border-default px-6 py-3">
      <span class="min-w-0 flex-1 truncate text-12 text-dimmed">{{ heldBack }}</span>
      <UButton label="Cancel" :to="{ name: 'library' }" />
      <UButton
        color="primary"
        :disabled="heldBack !== '' || isAskingKnownMods"
        :label="newMods.length > 0 ? 'Make the mod and open it' : 'Make the workspace'"
        :loading="isMaking"
        variant="solid"
        @click="make"
      />
    </footer>
    <TipStrip>
      A <strong>workspace</strong> is a collection of mods, yours and ones from the Workshop, tied
      to one install of the game and its version.
    </TipStrip>
  </div>
</template>
