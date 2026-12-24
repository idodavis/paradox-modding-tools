<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { moveArrayElement, useSortable } from "@vueuse/integrations/useSortable";
import { omit } from "es-toolkit";
import { computed, nextTick, onActivated, ref, useTemplateRef, watch } from "vue";
import { useRouter } from "vue-router";

import { useFrame } from "@/app/useFrame";
import { useInstalls } from "@/app/useInstalls";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import InstallPicker from "@/components/InstallPicker.vue";
import OriginPicture from "@/components/OriginPicture.vue";
import PageHead from "@/components/PageHead.vue";
import StepNumber from "@/components/StepNumber.vue";
import TipStrip from "@/components/TipStrip.vue";
import { formatCount, formatError } from "@/lib/format";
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

import NewWorkspaceAddModsDialog from "./NewWorkspaceAddModsDialog.vue";
import NewWorkspaceModFiles from "./NewWorkspaceModFiles.vue";
import NewWorkspaceNewModForm from "./NewWorkspaceNewModForm.vue";

const { game = ID.$zero, mods = "" } = defineProps<{
  /** The id of the game the page opens on, from its address. */
  game?: ID;
  /** "new" where the page opens with a new mod in its list, from its address. */
  mods?: string;
}>();

const router = useRouter();
const frame = useFrame();
const { readSetting, writeSetting } = useSettings();
const { openWorkspace } = useOpenedWorkspace();
const { enterWorkspace } = useWorkspaces();

const hasTips = computed({
  get: () => readSetting<boolean>(SettingKey.TipsSetting),
  set: (newHasTips) => writeSetting(SettingKey.TipsSetting, newHasTips),
});

// 1. The game and its install: the game of the open workspace until one is picked, and its first
// added install until another is. The installs are shown under the games while asked for.
const { data: games } = useQuery(gamesQuery);
const { listGameInstalls, saveInstall, removeInstall } = useInstalls();
const pickedGameId = ref(ID.$zero);
const pickedInstallId = ref("");
const isPickingInstall = ref(false);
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

// A card per game, the one picked lit, one with no install on this computer faint.
const GAME_UI = {
  fieldset: "grid grid-cols-3 gap-2.5",
  item: "h-14 items-center rounded-tile bg-muted px-3.25 py-0",
  wrapper: "min-w-0 items-stretch text-start",
};
const gameCards = computed(() =>
  (games.value ?? []).map((other) => {
    const [first] = listGameInstalls(other.id);

    return {
      value: other.id,
      game: other,
      summary: first?.version ?? "Not found on this computer",
      class: first === undefined ? "opacity-60" : "",
    };
  }),
);

async function addInstall(saved: Install) {
  const id = await saveInstall(saved);
  if (id !== "") {
    pickedInstallId.value = id;
  }
}

/** Picks a game. Where it has no install added and a store knows one, that one is added. */
async function pickGame(id: ID) {
  // A mod added before any game was picked goes with the first one.
  if (gameId.value === ID.$zero) {
    listedByGame.value[id] = listed.value;
  }
  pickedGameId.value = id;

  const installs = listGameInstalls(id);
  const [first] = installs;
  if (first !== undefined && installs.every((other) => other.id === "")) {
    await addInstall(first);
  }
}

// 2. The mods, in load order, kept for each game until its workspace is made.
/** A mod of the list: one to add, with an id to tell it by while the list is reordered. */
interface ListedMod extends AddedMod {
  id: string;
}

const listedByGame = ref<Partial<Record<ID, ListedMod[]>>>({});
const playsetsByGame = ref<Partial<Record<ID, Playset[]>>>({});
const listed = computed({
  get: () => listedByGame.value[gameId.value] ?? [],
  set: (newListed) => {
    listedByGame.value[gameId.value] = newListed;
  },
});
const addedPlaysets = computed({
  get: () => playsetsByGame.value[gameId.value] ?? [],
  set: (newPlaysets) => {
    playsetsByGame.value[gameId.value] = newPlaysets;
  },
});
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
  mods: listed.value.map((mod) => omit(mod, ["id"])),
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

// What is made: each new mod with what Go says it is made of, none until Go has answered. Go
// answers the new mods in their order, and a mod on disk by its folder, since its answer is a
// moment behind a list that was just reordered.
const newMods = computed(() =>
  listed.value
    .flatMap((mod) => (mod.new ? [{ id: mod.id, options: mod.new }] : []))
    .map((newMod, position) => ({ ...newMod, made: described.value?.newMods?.at(position) })),
);
const describedNewMods = computed(() =>
  (described.value?.mods ?? []).filter((other) => other.folder === ""),
);

const rows = computed({
  get: () =>
    listed.value.map((mod) => {
      const known = mod.new
        ? undefined
        : described.value?.mods?.find((other) => other.folder === mod.folder);
      const newPosition = newMods.value.findIndex((newMod) => newMod.id === mod.id);

      return {
        id: mod.id,
        name: mod.new
          ? mod.new.name.trim() || "New mod"
          : (known?.name ?? splitPath(mod.folder).name),
        thumbnail: known?.thumbnail ?? "",
        color: (known ?? describedNewMods.value.at(newPosition))?.color ?? "",
        mod,
        known,
      };
    }),
  set: (newRows) => {
    listed.value = newRows.map(({ mod }) => mod);
  },
});

// A row is dragged by its grip, or moved with Alt and the arrows. The list is drawn once it has a
// mod, so its element is watched for.
useSortable(useTemplateRef("modList"), rows, {
  animation: 150,
  handle: ".mod-list-grip",
  watchElement: true,
});

// A row that moves lets go of the keyboard, and takes it again once the list is drawn.
async function moveMod(position: number, by: number) {
  const holder = document.activeElement as HTMLElement;

  moveArrayElement(rows, position, position + by);
  await nextTick(); // the list changes in this one
  await nextTick();
  holder.focus();
}

/** Returns the mods on disk above a place of the list that a descriptor can name. */
function listModsAbove(position: number) {
  return rows.value
    .slice(0, position)
    .flatMap(({ known }) => (known?.descriptor.name ? [known] : []));
}

// A refusal is said at a new mod's name once it has one: an empty name is no fault yet.
function findRefusal(id: string, options: NewModOptions) {
  const refusal = newMods.value.find((newMod) => newMod.id === id)?.made?.refusal ?? "";

  return options.name.trim() === "" ? "" : formatError(refusal);
}

function describeOwner(isInWorkshop = false) {
  return isInWorkshop
    ? "Steam's own copy is always external: read only, never published"
    : "Switch between yours, to edit and publish, and external, which PMT never changes";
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
const isAddingMods = ref(false);
const { data: knownMods } = useQuery(() => ({
  ...knownModsQuery(installId.value),
  enabled: installId.value !== "",
}));
const { data: playsets } = useQuery(() => ({
  ...playsetsQuery(installId.value),
  enabled: installId.value !== "",
}));
const listedFolders = computed(() => listed.value.flatMap((mod) => (mod.new ? [] : [mod.folder])));

function addPicked(folders: string[], picked: Playset[]) {
  addMods(folders);
  addedPlaysets.value = [...new Set([...addedPlaysets.value, ...picked])];
}

// Worth a look: the mods made for another version than the install's, by that version, and the
// mods a playset added switched off.
const otherVersions = computed(() => {
  const ofOtherVersion = rows.value.flatMap(({ known }) =>
    known?.isForOtherVersion ? [known] : [],
  );

  return [...Map.groupBy(ofOtherVersion, (mod) => mod.descriptor.gameVersion)];
});
const leftOut = computed(() => described.value?.leftOut ?? []);

function describeOtherVersion(gameVersion: string, count: number) {
  const made = `${formatCount(count, "mod")} ${count === 1 ? "is" : "are"} made for ${gameVersion}`;

  return `${made}, and the game is ${install.value?.version}`;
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

  listed.value = [];
  addedPlaysets.value = [];
  typedName.value = undefined;
  pickedLanguage.value = undefined;

  await router.push({ name: "library" });
  await enterWorkspace(id);
}

// Each time the page is shown it takes what its address says, and keeps what was filled in before.
onActivated(() => {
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
    if (!listed.value.some((mod) => mod.new?.name.trim() === "")) {
      addNewMod();
    }
    void router.replace({ query: game === ID.$zero ? {} : { game } });
  }
}
</script>

<template>
  <div class="flex h-full flex-col bg-(--bg-0)">
    <div class="min-h-0 flex-1 overflow-y-auto">
      <div class="mx-auto w-full max-w-297 px-6">
        <PageHead class="h-18" back-to="library" heading="New workspace">
          <span class="text-13 text-highlighted">I'm new to modding, show tips</span>
          <USwitch v-model="hasTips" aria-label="I'm new to modding, show tips" />
        </PageHead>

        <div class="grid grid-cols-[minmax(0,1fr)_24rem] items-start gap-9">
          <div class="min-w-0">
            <section class="mb-5.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5">
              <StepNumber class="mt-0.5" :step="1" />
              <div>
                <div class="mb-2.5 flex h-6 items-center gap-2.25">
                  <h2 class="flex-1 text-16 font-semibold text-highlighted">Game</h2>
                  <UButton
                    :disabled="pickedGame === undefined"
                    label="Another install…"
                    variant="ghost"
                    @click="isPickingInstall = !isPickingInstall"
                  />
                </div>
                <URadioGroup
                  indicator="hidden"
                  :items="gameCards"
                  :model-value="gameId"
                  :ui="GAME_UI"
                  variant="card"
                  @update:model-value="pickGame"
                >
                  <template #label="{ item: gameCard }">
                    <span class="flex items-center gap-2.75">
                      <img
                        alt=""
                        class="size-7.5 shrink-0 rounded-md"
                        :src="findGameIcon(gameCard.value)"
                      />
                      <span class="flex min-w-0 flex-col">
                        <span class="truncate text-13 font-medium text-highlighted">
                          {{ gameCard.game.name }}
                        </span>
                        <span class="truncate text-12 font-normal text-dimmed">
                          {{ gameCard.summary }}
                        </span>
                      </span>
                    </span>
                  </template>
                </URadioGroup>
                <UCard v-if="isPickingInstall && pickedGame" class="mt-3">
                  <InstallPicker
                    v-model="installId"
                    can-add
                    can-pick
                    :game="pickedGame"
                    :installs="gameInstalls"
                    :open-workspace="openWorkspace"
                    @remove="removeInstall"
                    @save="addInstall"
                  />
                </UCard>
              </div>
            </section>

            <section class="mb-5.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5">
              <StepNumber class="mt-0.5" :step="2" />
              <div>
                <div class="mb-2.5 flex h-6 items-center gap-2.25 text-12 text-dimmed">
                  <h2 class="text-16 font-semibold text-highlighted">Mods</h2>
                  <span class="min-w-0 flex-1 truncate">
                    They load top to bottom, after the game
                  </span>
                </div>
                <p
                  v-if="rows.length === 0"
                  class="flex h-16 items-center rounded-tile bg-muted px-4 text-13 text-dimmed ring ring-default"
                >
                  None yet. A workspace can also hold the game's files alone.
                </p>
                <ol
                  v-else
                  ref="modList"
                  class="flex flex-col divide-y divide-default overflow-hidden rounded-tile bg-muted ring ring-default"
                >
                  <li v-for="(row, position) in rows" :key="row.id" class="flex flex-col">
                    <div
                      class="flex h-9 items-center gap-2.5 px-2.5 hover:bg-elevated"
                      @keydown.alt.down.prevent="moveMod(position, 1)"
                      @keydown.alt.up.prevent="moveMod(position, -1)"
                    >
                      <UIcon
                        class="mod-list-grip size-3.5 shrink-0 cursor-grab text-dimmed"
                        name="i-lucide-grip-vertical"
                        title="Drag it, or press Alt and an arrow"
                      />
                      <span class="w-4.25 shrink-0 text-end text-11.5 text-dimmed tabular-nums">
                        {{ position + 1 }}
                      </span>
                      <OriginPicture
                        class="flex-1 text-13 text-highlighted"
                        :color="row.color"
                        :name="row.name"
                        :picture="row.thumbnail"
                      />
                      <UBadge v-if="row.mod.new" color="primary" label="New" size="md" />
                      <span v-else-if="row.known?.isMissing" class="shrink-0 text-12 text-error">
                        No mod in this folder
                      </span>
                      <span
                        v-else-if="row.known"
                        class="w-18 shrink-0 truncate text-12 tabular-nums"
                        :class="row.known.isForOtherVersion ? 'text-warning' : 'text-dimmed'"
                        :title="
                          row.known.isForOtherVersion
                            ? 'Made for another version of the game'
                            : undefined
                        "
                      >
                        {{ row.known.descriptor.gameVersion || "no version" }}
                      </span>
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
                        square
                        variant="ghost"
                        @click="removeMod(row.id)"
                      />
                    </div>
                    <NewWorkspaceNewModForm
                      v-if="row.mod.new && pickedGame"
                      class="pt-1 pr-4 pb-4 pl-12.5"
                      :game="pickedGame"
                      :mods-above="listModsAbove(position)"
                      :options="row.mod.new"
                      :refusal="findRefusal(row.id, row.mod.new)"
                      :thumbnail="row.mod.thumbnail"
                      @update:options="setMod(row.id, { new: $event })"
                      @update:thumbnail="setMod(row.id, { thumbnail: $event })"
                    />
                  </li>
                </ol>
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
                    @click="isAddingMods = true"
                  />
                </div>
              </div>
            </section>

            <section class="mb-5.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5">
              <StepNumber class="mt-0.5" :step="3" />
              <div>
                <h2 class="mb-2.5 flex h-6 items-center text-16 font-semibold text-highlighted">
                  Workspace
                </h2>
                <div class="grid grid-cols-2 gap-4">
                  <UFormField :hint="nameNote" label="Name">
                    <UInput v-model="name" class="w-full" :placeholder="described?.name" />
                  </UFormField>
                  <UFormField hint="of the text you write" label="Language">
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

          <aside class="min-w-0 overflow-hidden rounded-xl bg-default ring ring-default">
            <h2 class="px-4.25 pt-3.5 pb-0.75 text-14 font-semibold text-highlighted">
              What it makes
            </h2>
            <p v-if="describedState.status === 'error'" class="px-4.25 py-1.5 text-12 text-error">
              {{ formatError(describedState.error) }}
            </p>
            <p v-else-if="newMods.length === 0" class="px-4.25 py-1.5 text-12 text-dimmed">
              The workspace alone. A new mod's folders and files are listed here before anything is
              made.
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
            <template v-if="otherVersions.length > 0 || leftOut.length > 0">
              <hr class="mt-1.5 border-default" />
              <h2 class="px-4.25 pt-3.5 pb-0.75 text-14 font-semibold text-highlighted">
                Worth a look
              </h2>
              <div
                v-for="[gameVersion, made] in otherVersions"
                :key="gameVersion"
                class="flex items-start gap-2.5 px-4.25 pt-2 pb-2.5 text-12 text-toned"
              >
                <UIcon
                  class="mt-0.5 size-3.5 shrink-0 text-warning"
                  name="i-lucide-triangle-alert"
                />
                <div class="min-w-0 flex-1">
                  <p class="font-medium text-highlighted">
                    {{ describeOtherVersion(gameVersion, made.length) }}
                  </p>
                  <p class="flex flex-wrap gap-x-2.5">
                    <OriginPicture
                      v-for="mod in made"
                      :key="mod.folder"
                      :color="mod.color"
                      :name="mod.name"
                      size="sm"
                    />
                  </p>
                </div>
              </div>
              <div
                v-for="mod in leftOut"
                :key="mod.folder"
                class="flex items-start gap-2.5 px-4.25 pt-2 pb-2.5 text-12 text-toned"
              >
                <UIcon class="mt-0.5 size-3.5 shrink-0 text-dimmed" name="i-lucide-list" />
                <div class="min-w-0 flex-1">
                  <p class="font-medium text-highlighted">{{ mod.name }} was left out</p>
                  <p>It is switched off in the playset.</p>
                </div>
                <UButton label="Add it" size="sm" @click="addMods([mod.folder])" />
              </div>
            </template>
            <hr class="mt-1.5 border-default" />
            <button
              class="flex h-10 w-full items-center gap-2 px-4.25 text-12 text-secondary hover:underline"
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

    <NewWorkspaceAddModsDialog
      v-model:open="isAddingMods"
      :known-mods="knownMods ?? []"
      :listed-folders="listedFolders"
      :playsets="playsets ?? []"
      @add="addPicked"
    />
  </div>
</template>
