<script setup lang="ts">
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { computed, onActivated, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { useFrame } from "@/app/useFrame";
import { useInstalls } from "@/app/useInstalls";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import AddModsDialog from "@/components/AddModsDialog.vue";
import InstallPicker from "@/components/InstallPicker.vue";
import ModGameVersion from "@/components/ModGameVersion.vue";
import ModList from "@/components/ModList.vue";
import NewModForm from "@/components/NewModForm.vue";
import OriginPicture from "@/components/OriginPicture.vue";
import PageHead from "@/components/PageHead.vue";
import StepNumber from "@/components/StepNumber.vue";
import TipStrip from "@/components/TipStrip.vue";
import { formatError } from "@/lib/format";
import { findGameIcon } from "@/lib/game";
import { splitPath } from "@/lib/path";
import {
  gamesQuery,
  knownModsQuery,
  newWorkspaceQuery,
  playsetsQuery,
  useCreateWorkspace,
} from "@/queries/workspace";
import { ID } from "@internal/install";
import type { NewModOptions, Playset } from "@internal/install";
import { Language } from "@internal/loc";
import { SettingKey } from "@services/app";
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
  get: () => readSetting(SettingKey.TipsSetting, true),
  set: (newHasTips) => writeSetting(SettingKey.TipsSetting, newHasTips),
});

// 1. The game and its install: the game of the open workspace until one is picked, and its first
// added install until another is.
const { data: games } = useQuery(gamesQuery);
const { listGameInstalls, saveInstall, removeInstall } = useInstalls();
const pickedGameId = ref(ID.$zero);
const pickedInstallId = ref("");
const gameId = computed(() => pickedGameId.value || (openWorkspace.value?.game ?? ID.$zero));
const pickedGame = computed(() => games.value?.find((other) => other.id === gameId.value));
const gameInstalls = computed(() => listGameInstalls(gameId.value));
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
    const [first] = listGameInstalls(other.id);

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

  const installs = listGameInstalls(id);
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
const typedName = ref<string>();
const pickedLanguage = ref<Language>();

// Go says what the workspace would be made as: its name, each mod as it is listed, what each new
// mod is made of, and why it cannot be made. It is asked again with each change of what the user
// says, and makes nothing.
const asked = computed(() => ({
  workspace: {
    id: "",
    name: (typedName.value ?? "").trim(),
    installId: installId.value,
    mods: null,
    agentFolder: "",
    agentFolderColor: "",
    gameColor: "",
    ignoredPairs: null,
    settings:
      pickedLanguage.value === undefined
        ? {}
        : { [SettingKey.LanguageSetting]: pickedLanguage.value },
  },
  mods: listed.value.map((mod) => ({
    folder: mod.folder,
    isExternal: mod.isExternal,
    new: mod.new,
    thumbnail: mod.thumbnail,
  })),
  playsets: addedPlaysets.value,
}));
const {
  state: describedState,
  data: described,
  isPlaceholderData: isAsking,
} = useQuery(() => ({
  ...newWorkspaceQuery(asked.value),
  enabled: installId.value !== "",
  placeholderData: (previous) => previous,
}));

// A mod on disk is found by its folder and not by its place, since Go's answer is a moment behind
// a list that was just reordered.
const rows = computed({
  get: () =>
    listed.value.map((mod, position) => {
      const known = mod.new
        ? undefined
        : described.value?.mods.find((other) => other.folder === mod.folder);

      return {
        id: mod.id,
        name: mod.new
          ? mod.new.name.trim() || "New mod"
          : (known?.name ?? splitPath(mod.folder).name),
        thumbnail: known?.thumbnail ?? "",
        color: described.value?.mods.at(position)?.color ?? "",
        mod,
        known,
      };
    }),
  set: (newRows) => {
    listed.value = newRows.map(({ mod }) => mod);
  },
});

/** Returns the mods on disk above a place of the list, each as a descriptor names a dependency. */
function listDependencyChoices(position: number) {
  return rows.value
    .slice(0, position)
    .flatMap(({ known, color }) =>
      known?.descriptor.name
        ? [{ id: known.descriptor.id, name: known.descriptor.name, color }]
        : [],
    );
}

function setMod(id: string, changed: Partial<AddedMod>) {
  listed.value = listed.value.map((mod) => (mod.id === id ? { ...mod, ...changed } : mod));
}

function removeMod(id: string) {
  listed.value = listed.value.filter((mod) => mod.id !== id);
}

function addMods(folders: string[]) {
  const added = folders.map((folder) => ({
    id: crypto.randomUUID(),
    folder,
    isExternal: false,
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

// The Add mods dialog picks among the mods this computer has and the launcher's playsets.
const { data: knownMods } = useQuery(() => ({
  ...knownModsQuery(installId.value),
  enabled: installId.value !== "",
}));
const { data: playsets } = useQuery(() => ({
  ...playsetsQuery(installId.value),
  enabled: installId.value !== "",
}));
const addModsDialog = useOverlay().create(AddModsDialog);

async function pickMods() {
  const added = await addModsDialog.open({
    knownMods: knownMods.value ?? [],
    playsets: playsets.value ?? [],
    listedFolders: listed.value.flatMap((mod) => (mod.new ? [] : [mod.folder])),
  });
  if (added) {
    addMods(added.folders);
    addedPlaysets.value = [...new Set([...addedPlaysets.value, ...added.playsets])];
  }
}

function describeOwner(isInWorkshop = false) {
  return isInWorkshop
    ? "Steam's own copy is always external: read only, never published"
    : "Switch between yours, to edit and publish, and external, which PMT never changes";
}

// 3. The workspace: under the name Go gives it until the user types one, and again once they clear
// it, and in the game's base language until they pick another.
const name = computed({
  get: () => typedName.value ?? described.value?.name ?? "",
  set: (newName) => {
    typedName.value = newName;
  },
});
const nameNote = computed(() => {
  if (typedName.value || !described.value?.name) {
    return "";
  }

  return described.value.isNamedForPlayset
    ? "taken from the playset until you change it"
    : "taken from your mod until you change it";
});
const language = computed({
  get: () => pickedLanguage.value ?? Language.BaseLanguage,
  set: (newLanguage) => {
    pickedLanguage.value = newLanguage;
  },
});
const languageChoices = computed(() =>
  (install.value?.languages ?? []).map((other) => ({ label: other.label, value: other.language })),
);
const languageLabel = computed(
  () => languageChoices.value.find((choice) => choice.value === language.value)?.label ?? "",
);

// What is made: each new mod with what Go says it is made of, none until Go has answered.
const newMods = computed(() =>
  listed.value
    .flatMap((mod) => (mod.new ? [{ id: mod.id, options: mod.new }] : []))
    .map((newMod, position) => ({ ...newMod, made: described.value?.newMods.at(position) })),
);
const worthLooks = computed(() => {
  const ofOtherVersion = rows.value.filter(({ known }) => known?.isForOtherVersion);
  const byVersion = Map.groupBy(ofOtherVersion, ({ known }) => known?.descriptor.gameVersion ?? "");
  const otherVersions = [...byVersion].map(([gameVersion, made]) => ({
    id: gameVersion,
    heading: `${made.length === 1 ? "1 mod is" : `${made.length} mods are`} made for ${gameVersion}, and the game is ${install.value?.version}`,
    text: "",
    mods: made,
    addedFolder: "",
  }));
  const switchedOff = (described.value?.leftOut ?? []).map((mod) => {
    const playset = addedPlaysets.value.find((other) => other.offFolders?.includes(mod.folder));

    return {
      id: mod.folder,
      heading: `${mod.name} was left out`,
      text: `It is switched off in ${playset?.name}.`,
      mods: [],
      addedFolder: mod.folder,
    };
  });

  return [...otherVersions, ...switchedOff];
});

const { mutateAsync: createWorkspace, isLoading: isMaking } = useCreateWorkspace();
const heldBack = computed(() => {
  if (installId.value === "") {
    return "Pick a game and its install.";
  }

  return formatError(describedState.value.error ?? described.value?.refusal ?? "");
});

// Go makes the workspace and every new mod, or nothing, and the mutation says why. The Library is
// shown while the workspace opens.
async function make() {
  const id = await createWorkspace({
    workspace: { ...asked.value.workspace, name: described.value?.name ?? "" },
    mods: asked.value.mods,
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
    <div class="min-h-0 flex-1 overflow-y-auto">
      <div class="mx-auto w-full max-w-297 px-6">
        <PageHead class="h-18" back-to="library" heading="New workspace">
          <USwitch v-model="hasTips" label="I'm new to modding, show tips" />
        </PageHead>

        <div class="grid grid-cols-[minmax(0,1fr)_24rem] items-start gap-9">
          <div class="min-w-0">
            <section class="mb-5.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5">
              <StepNumber class="mt-0.5" :step="1" />
              <div>
                <div class="mb-2.5 flex h-6 items-center gap-2.25">
                  <h2 class="flex-1 text-16 text-highlighted">Game</h2>
                  <UPopover :content="{ align: 'end' }">
                    <UButton
                      :disabled="pickedGame === undefined"
                      label="Another install…"
                      variant="ghost"
                    />
                    <template #content>
                      <InstallPicker
                        v-if="pickedGame"
                        v-model="installId"
                        can-add
                        can-pick
                        class="w-128 p-3"
                        :game="pickedGame"
                        :installs="gameInstalls"
                        :open-workspace="openWorkspace"
                        @remove="removeInstall"
                        @save="addInstall"
                      />
                    </template>
                  </UPopover>
                </div>
                <div class="grid grid-cols-3 gap-2.5" role="radiogroup">
                  <button
                    v-for="gameCard in gameCards"
                    :key="gameCard.game.id"
                    :aria-checked="gameCard.game.id === gameId"
                    class="flex h-14 min-w-0 items-center gap-2.75 rounded-tile bg-muted px-3.25 text-left ring ring-default ring-inset hover:bg-elevated aria-checked:bg-(--accent-soft) aria-checked:ring-primary"
                    :class="gameCard.isFound ? '' : 'opacity-60'"
                    role="radio"
                    type="button"
                    @click="pickGame(gameCard.game.id)"
                  >
                    <img
                      alt=""
                      class="size-7.5 shrink-0 rounded-md"
                      :src="findGameIcon(gameCard.game.id)"
                    />
                    <span class="flex min-w-0 flex-col">
                      <span class="truncate text-13 font-medium text-highlighted">
                        {{ gameCard.game.name }}
                      </span>
                      <span class="truncate text-12 text-dimmed">{{ gameCard.summary }}</span>
                    </span>
                  </button>
                </div>
              </div>
            </section>

            <section class="mb-5.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5">
              <StepNumber class="mt-0.5" :step="2" />
              <div>
                <div class="mb-2.5 flex h-6 items-center gap-2.25 text-12 text-dimmed">
                  <h2 class="text-16 text-highlighted">Mods</h2>
                  <span class="min-w-0 flex-1 truncate">
                    They load top to bottom, after the game
                  </span>
                  <span v-if="rows.length > 0">{{ rows.length }}</span>
                </div>
                <p
                  v-if="rows.length === 0"
                  class="flex h-16 items-center rounded-tile bg-muted px-4 text-13 text-dimmed ring ring-default"
                >
                  None yet. A workspace can also hold the game's files alone.
                </p>
                <ModList v-else v-model="rows" can-drag>
                  <template #default="{ row }">
                    <UBadge v-if="row.mod.new" color="primary" label="New" />
                    <span v-else-if="row.known?.isMissing" class="shrink-0 text-12 text-error">
                      No mod in this folder
                    </span>
                    <ModGameVersion v-else-if="row.known" class="w-18" :mod="row.known" />
                    <UButton
                      v-if="row.known"
                      class="w-15.5 justify-start px-0"
                      :class="row.known.isExternal ? 'text-dimmed' : 'text-highlighted'"
                      :disabled="row.known.isInWorkshop"
                      :label="row.known.isExternal ? 'External' : 'Yours'"
                      size="xs"
                      :title="describeOwner(row.known.isInWorkshop)"
                      variant="link"
                      @click="setMod(row.id, { isExternal: !row.known.isExternal })"
                    />
                    <UButton
                      :aria-label="`Take ${row.name} out of the list`"
                      icon="i-lucide-x"
                      size="xs"
                      variant="ghost"
                      @click="removeMod(row.id)"
                    />
                  </template>
                  <template #below="{ row, position }">
                    <NewModForm
                      v-if="row.mod.new && pickedGame"
                      class="pt-1 pr-4 pb-4 pl-12.5"
                      :dependency-choices="listDependencyChoices(position)"
                      :game="pickedGame"
                      :options="row.mod.new"
                      :thumbnail="row.mod.thumbnail"
                      @update:options="setMod(row.id, { new: $event })"
                      @update:thumbnail="setMod(row.id, { thumbnail: $event })"
                    />
                  </template>
                </ModList>
                <div class="mt-2.5 flex gap-2">
                  <UButton
                    :disabled="installId === ''"
                    icon="i-lucide-plus"
                    label="New mod"
                    @click="addNewMod"
                  />
                  <UButton
                    :disabled="installId === ''"
                    icon="i-lucide-layers"
                    label="Add mods…"
                    @click="pickMods"
                  />
                </div>
              </div>
            </section>

            <section class="mb-5.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5">
              <StepNumber class="mt-0.5" :step="3" />
              <div>
                <h2 class="mb-2.5 flex h-6 items-center text-16 text-highlighted">Workspace</h2>
                <div class="grid grid-cols-2 gap-4">
                  <UFormField>
                    <template #label>
                      Name <span class="text-dimmed">{{ nameNote }}</span>
                    </template>
                    <UInput v-model="name" class="w-full" :placeholder="described?.name" />
                  </UFormField>
                  <UFormField>
                    <template #label>
                      Language <span class="text-dimmed">of the text you write</span>
                    </template>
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
              </div>
            </section>
          </div>

          <aside
            v-if="newMods.length > 0 || worthLooks.length > 0"
            class="min-w-0 overflow-hidden rounded-xl bg-muted ring ring-default"
          >
            <template v-if="newMods.length > 0">
              <h2 class="px-4.25 pt-3.5 pb-0.75 text-14 font-semibold text-highlighted">
                What it makes
              </h2>
              <p v-if="describedState.status === 'error'" class="px-4.25 py-1.5 text-12 text-error">
                {{ formatError(describedState.error) }}
              </p>
              <template v-else-if="pickedGame && installId !== ''">
                <NewWorkspaceModFiles
                  v-for="newMod in newMods"
                  :key="newMod.id"
                  class="pb-1.5"
                  :game="pickedGame"
                  :has-tips="hasTips"
                  :language-label="languageLabel"
                  :new-mod="newMod.made"
                  :options="newMod.options"
                  @update:options="setMod(newMod.id, { new: $event })"
                />
              </template>
              <hr class="mt-1.5 border-default" />
            </template>
            <template v-if="worthLooks.length > 0">
              <h2 class="px-4.25 pt-3.5 pb-0.75 text-14 font-semibold text-highlighted">
                Worth a look
              </h2>
              <div
                v-for="worthLook in worthLooks"
                :key="worthLook.id"
                class="flex items-start gap-2.5 px-4.25 pt-2 pb-2.5 text-12 text-toned"
              >
                <UIcon
                  class="mt-0.5 size-3.5 shrink-0"
                  :class="worthLook.addedFolder ? 'text-dimmed' : 'text-warning'"
                  :name="worthLook.addedFolder ? 'i-lucide-list' : 'i-lucide-triangle-alert'"
                />
                <div class="min-w-0 flex-1">
                  <p class="font-medium text-highlighted">{{ worthLook.heading }}</p>
                  <p v-if="worthLook.text">{{ worthLook.text }}</p>
                  <p v-else class="flex flex-wrap gap-x-2.5">
                    <OriginPicture
                      v-for="mod in worthLook.mods"
                      :key="mod.id"
                      :color="mod.color"
                      :name="mod.name"
                      size="sm"
                    />
                  </p>
                </div>
                <UButton
                  v-if="worthLook.addedFolder"
                  label="Add it"
                  size="sm"
                  @click="addMods([worthLook.addedFolder])"
                />
              </div>
              <hr class="mt-1.5 border-default" />
            </template>
            <button
              class="flex h-10 w-full items-center gap-2 px-4.25 text-12 text-primary hover:underline"
              type="button"
              @click="frame.openModWorks(gameId, newMods.at(0)?.options.name ?? '')"
            >
              <UIcon class="size-3.5" name="i-lucide-layers" />
              How a mod works
            </button>
          </aside>
        </div>
      </div>
    </div>

    <footer class="mx-auto w-full max-w-297 shrink-0 px-6">
      <div class="flex h-15 items-center gap-2 border-t border-default">
        <span class="min-w-0 flex-1 truncate text-12 text-dimmed">{{ heldBack }}</span>
        <UButton label="Cancel" :to="{ name: 'library' }" variant="ghost" />
        <UButton
          color="primary"
          :disabled="heldBack !== '' || isAsking || described === undefined"
          :label="newMods.length > 0 ? 'Make the mod and open it' : 'Make the workspace'"
          :loading="isMaking"
          variant="solid"
          @click="make"
        />
      </div>
    </footer>
    <TipStrip>
      A <strong>workspace</strong> is a collection of mods, yours and ones from the Workshop, tied
      to one install of the game and its version.
    </TipStrip>
  </div>
</template>
