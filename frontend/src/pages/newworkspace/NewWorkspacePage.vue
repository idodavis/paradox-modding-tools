<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { partition } from "es-toolkit";
import { computed, shallowRef, watch } from "vue";
import { useRouter } from "vue-router";

import { addModsDialog } from "@/app/commands";
import GameInstalls from "@/components/GameInstalls.vue";
import HowModWorks from "@/components/HowModWorks.vue";
import InstallsDialog from "@/components/InstallsDialog.vue";
import InstallVersion from "@/components/InstallVersion.vue";
import ModForm from "@/components/ModForm.vue";
import ModList from "@/components/ModList.vue";
import TipStrip from "@/components/TipStrip.vue";
import { confirm } from "@/lib/feedback";
import { nameOf } from "@/lib/file";
import { plural } from "@/lib/format";
import { makeFields, toAddedMod, toNewMod, type ModFields, type ModRow } from "@/lib/modFields";
import { loadQuery } from "@/lib/query";
import {
  gamesQuery,
  installsQuery,
  languagesQuery,
  modFoldersQuery,
  workspacesQuery,
} from "@/queries/workspace";
import { useNewWorkspaceStore } from "@/stores/newWorkspace";
import { gameIcon, useSettingsStore } from "@/stores/settings";
import { useWorkspaceStore } from "@/stores/workspace";
import type { DetectedInstall } from "@internal/engine/game/models";
import type { ListedWorkspace, Mod } from "@services/workspace/models";
import * as workspaceApi from "@services/workspace/service";

import CreatedFiles from "./CreatedFiles.vue";

const {
  game: givenGame = "",
  mods = "",
  from = "",
} = defineProps<{
  /** The id of the game to make it for. */
  game?: string;
  /** "new" to start with a mod to make. */
  mods?: string;
  /** The id of a workspace to copy the mods of. */
  from?: string;
}>();

const HEADING = "text-14 font-semibold";
// The game version, whose mod it is, and the button that leaves it out.
const COLUMNS = "5.5rem 6.5rem 1.5rem";
const OWNERS = [
  { label: "Yours", value: false },
  { label: "External", value: true },
];

const router = useRouter();
const settings = useSettingsStore();
const workspace = useWorkspaceStore();
const store = useNewWorkspaceStore();
const isForMod = computed(() => mods === "new");

const { data: games } = useQuery(gamesQuery);
const { data: workspaces } = useQuery(workspacesQuery);
const shownGame = computed(() => games.value?.find(({ id }) => id === store.gameId));
watch(() => [givenGame, mods, from], prepare, { immediate: true });

const { data: installs } = useQuery(() => ({
  ...installsQuery(store.gameId),
  enabled: !!store.gameId,
}));
const installId = computed({
  get: () =>
    (installs.value?.find(({ id }) => id === store.form.installId) ?? installs.value?.[0])?.id ??
    "",
  set: (id?: string) => store.change({ installId: id }),
});
const isPickingInstall = shallowRef(false);
const { mutate: pickGame } = useMutation({
  mutation: async ({ id, found }: { id: string; found?: DetectedInstall }) => {
    const install =
      found && (await workspaceApi.AddInstall(id, found.path, found.name, found.version));
    showGame(id);
    if (install) store.change({ installId: install.id });
  },
});

const { data: languages } = useQuery(() => ({
  ...languagesQuery(installId.value),
  enabled: !!installId.value,
}));
const language = computed({
  get: () => store.form.language || languages.value?.find(({ base }) => base)?.folder,
  set: (folder) => store.change({ language: folder }),
});

const rows = computed({
  get: () => store.form.rows,
  set: (next) => store.change({ rows: next }),
});
const newMods = computed(() =>
  rows.value.flatMap(({ id, fields }) => (fields ? [{ id, fields }] : [])),
);
const { data: resolved } = useQuery(() => ({
  ...modFoldersQuery({
    installId: installId.value,
    mods: newMods.value.map(({ fields }) => toNewMod(fields, store.form.language, rows.value)),
  }),
  enabled: !!installId.value && newMods.value.length > 0,
  placeholderData: (previous) => previous,
}));
/** The folder of each new mod by its row's id. The second of two of one name is refused, wherever it is made. */
const folders = computed(() =>
  Object.fromEntries(
    newMods.value.map(({ id }, index) => {
      const folder = resolved.value?.[index];
      const isRepeated =
        !!folder?.path &&
        resolved.value?.slice(0, index).some(({ path }) => nameOf(path) === nameOf(folder.path));

      return [
        id,
        isRepeated ? { ...folder, error: "another new mod has the same folder" } : folder,
      ];
    }),
  ),
);
const hasFiles = computed(() => newMods.value.some(({ id }) => folders.value[id]?.path));
const isExplaining = shallowRef(false);

const otherVersions = computed(() => rows.value.filter(({ mod }) => mod?.otherVersion));
const skipped = computed(() =>
  store.form.skipped.filter(({ dir }) => !rows.value.some(({ mod }) => mod?.dir === dir)),
);

const name = computed({
  get: () =>
    store.form.name ??
    toFreeName(
      store.form.playset ||
        newMods.value.find(({ fields }) => fields.name)?.fields.name.trim() ||
        rows.value.find(({ mod }) => mod && !mod.external)?.name ||
        "",
    ),
  set: (text) => store.change({ name: text }),
});
const nameError = computed(() =>
  hasWorkspace(name.value) ? "Another workspace has this name" : undefined,
);

const canCreate = computed(
  () =>
    !!installId.value &&
    !!name.value.trim() &&
    !nameError.value &&
    newMods.value.every(({ id, fields }) => fields.name.trim() && !folders.value[id]?.error),
);
const { mutate: create, isLoading: isCreating } = useMutation({
  mutation: async () => {
    const { form } = store;
    const isCreated = await workspace.create(
      { name: name.value.trim(), install: installId.value, language: form.language },
      form.rows.map(({ mod, fields }) =>
        toAddedMod(mod, fields && toNewMod(fields, form.language, form.rows)),
      ),
    );
    if (isCreated) store.clear();
  },
});

/** Fills the page in as its address asks. Without a game there, it is the last one picked, or the open workspace's. */
async function prepare(): Promise<void> {
  await loadQuery(gamesQuery);
  const listed = await loadQuery(workspacesQuery);
  const source = listed?.find(({ record }) => record.id === from);
  showGame(source?.game?.id || givenGame || store.gameId || workspace.active()?.game?.id || "");
  if (!source) return;
  if (!rows.value.length || (await confirmCopy(source.record.name))) copyWorkspace(source);
  // Coming back to the page must not copy it over what was changed since.
  await router.replace({ query: {} });
}

function confirmCopy(source: string) {
  return confirm.open({
    title: "Replace what you filled in?",
    body: `The mods of ${source} replace the ${plural(rows.value.length, "mod")} on this page, and what you typed is lost.`,
    confirm: "Replace",
    destructive: true,
  });
}

/** Empties the form of the game. */
function clear(): void {
  store.clear();
  showGame(store.gameId);
}

/** Tells whether a workspace has a name, in any case, as Go does. */
function hasWorkspace(text: string): boolean {
  const wanted = text.trim().toLowerCase();

  return !!workspaces.value?.some(({ record }) => record.name.trim().toLowerCase() === wanted);
}

/** Returns a name with the first number after it that no workspace has, or as it is if none has it. */
function toFreeName(text: string): string {
  let free = text;
  for (let number = 2; hasWorkspace(free); number++) free = `${text} ${number}`;

  return free;
}

function showGame(id: string): void {
  store.gameId = id;
  if (id && isForMod.value && !newMods.value.length) addNewMod();
}

function copyWorkspace({ record, mods: copied }: ListedWorkspace): void {
  const [missing, found] = partition(copied ?? [], ({ broken }) => broken);
  store.change({
    installId: record.install,
    name: toFreeName(`${record.name} copy`),
    language: record.language,
    playset: "",
    rows: found.map(toRow),
    skipped: missing,
  });
}

function toRow(mod: Mod): ModRow {
  return { id: crypto.randomUUID(), name: mod.descriptor.name || nameOf(mod.dir), mod };
}

function toFieldsRow(id: string, fields: ModFields): ModRow {
  return { id, name: fields.name || "New mod", fields };
}

function addNewMod(): void {
  rows.value = [...rows.value, toFieldsRow(crypto.randomUUID(), makeFields(shownGame.value))];
}

async function addMods(): Promise<void> {
  const taken = rows.value.flatMap(({ mod }) => mod?.dir ?? []);
  const picked = await addModsDialog.open({ installId: installId.value, taken });
  if (!picked) return;
  addRows(picked.mods);
  store.change({
    playset: store.form.playset || picked.playset,
    skipped: [...store.form.skipped, ...picked.skipped],
  });
}

/** Adds mods above the new ones, which stay last, since they are the ones that change the others. */
function addRows(added: Mod[]): void {
  const end = rows.value.findLastIndex(({ mod }) => mod) + 1;
  rows.value = rows.value.toSpliced(end, 0, ...added.map(toRow));
}

function replaceRow(row: ModRow): void {
  rows.value = rows.value.map((other) => (other.id === row.id ? row : other));
}

function setExternal(row: ModRow, external: boolean): void {
  if (row.mod) replaceRow({ ...row, mod: { ...row.mod, external } });
}

function changeFields({ id, fields }: Omit<ModRow, "name">, changes: Partial<ModFields>): void {
  if (fields) replaceRow(toFieldsRow(id, { ...fields, ...changes }));
}

function listOthers({ id }: ModRow): ModRow[] {
  return rows.value.filter((row) => row.id !== id);
}

function removeRow({ id }: ModRow): void {
  rows.value = rows.value.filter((row) => row.id !== id);
}
</script>

<template>
  <form class="flex h-full min-h-0 flex-col" @submit.prevent="create()">
    <div class="min-h-0 grow overflow-y-auto">
      <div class="mx-auto flex w-285 max-w-full flex-col gap-5 px-6 pt-6 pb-8">
        <header class="flex items-center gap-2.5">
          <UButton
            icon="i-lucide-arrow-left"
            variant="ghost"
            size="sm"
            square
            aria-label="Back to the Library"
            :to="{ name: 'library' }"
          />
          <h1 class="text-20">{{ isForMod ? "New Mod" : "New Workspace" }}</h1>
          <span v-if="isForMod" class="text-13 text-dimmed"
            >Also creates a workspace for the mod.</span
          >
          <span class="grow" />
          <UButton
            v-if="store.forms[store.gameId]"
            label="Clear"
            icon="i-lucide-eraser"
            variant="ghost"
            @click="clear()"
          />
          <USwitch
            label="Tips"
            :model-value="settings.isOn('general.tips')"
            @update:model-value="settings.write('general.tips', String($event))"
          />
        </header>

        <div class="grid grid-cols-[minmax(0,1fr)_22rem] items-start gap-6">
          <div class="flex flex-col gap-7">
            <section class="flex flex-col gap-2.5">
              <div class="flex h-7 items-center gap-2">
                <h2 :class="HEADING">Game</h2>
                <span class="grow" />
                <USelect
                  v-if="installs && installs.length > 1"
                  v-model="installId"
                  :items="installs"
                  label-key="name"
                  value-key="id"
                  aria-label="Install"
                  class="w-56"
                />
                <UButton
                  v-if="shownGame"
                  label="Another install…"
                  variant="ghost"
                  @click="isPickingInstall = true"
                />
              </div>
              <div class="grid grid-cols-3 gap-2.5">
                <GameInstalls
                  v-for="row in games ?? []"
                  v-slot="{ recorded, detected }"
                  :key="row.id"
                  :game-id="row.id"
                >
                  <button
                    type="button"
                    class="flex h-14 items-center gap-2.5 rounded-md border px-3 text-start"
                    :class="
                      row.id === shownGame?.id
                        ? 'border-primary bg-(--accent-soft)'
                        : 'border-default bg-muted hover:border-accented'
                    "
                    :aria-pressed="row.id === shownGame?.id"
                    @click="
                      pickGame({ id: row.id, found: recorded.length ? undefined : detected[0] })
                    "
                  >
                    <img
                      :src="gameIcon(row.id)"
                      :alt="row.name"
                      class="size-7 rounded-sm object-contain"
                    />
                    <span class="flex min-w-0 flex-col">
                      <span class="truncate text-13 font-medium">{{ row.name }}</span>
                      <InstallVersion
                        v-if="recorded[0] ?? detected[0]"
                        :install="(recorded[0] ?? detected[0])!"
                        class="text-12 text-dimmed first-letter:uppercase"
                      />
                      <span v-else class="text-12 text-dimmed">Not found on this computer</span>
                    </span>
                  </button>
                </GameInstalls>
              </div>
            </section>

            <template v-if="installId && shownGame">
              <section class="flex flex-col gap-2.5">
                <h2 :class="HEADING">
                  Mods
                  <span class="font-medium text-dimmed tabular-nums">{{ rows.length }}</span>
                </h2>
                <ModList
                  v-if="rows.length"
                  v-model="rows"
                  :columns="COLUMNS"
                  class="rounded-lg border border-default"
                >
                  <template #header>
                    <span>Game Version</span>
                    <span>Type</span>
                    <span />
                  </template>
                  <template #cells="{ row }">
                    <template v-if="row.mod">
                      <span
                        class="truncate text-12"
                        :class="row.mod.otherVersion ? 'text-warning' : 'text-dimmed'"
                        >{{ row.mod.descriptor.supportedVersion || "Not set" }}</span
                      >
                      <span v-if="row.mod.workshop" class="text-12 text-dimmed">External</span>
                      <USelect
                        v-else
                        :model-value="row.mod.external"
                        :items="OWNERS"
                        size="xs"
                        :aria-label="`Type of ${row.name}`"
                        @update:model-value="setExternal(row, $event)"
                      />
                    </template>
                    <template v-else>
                      <span />
                      <span><UBadge label="New" color="primary" /></span>
                    </template>
                    <UButton
                      icon="i-lucide-x"
                      variant="ghost"
                      size="xs"
                      square
                      :aria-label="`Leave out ${row.name}`"
                      @click.stop="removeRow(row)"
                    />
                  </template>
                  <template #under="{ row }">
                    <ModForm
                      v-if="row.fields"
                      class="cursor-default pt-2 pb-3"
                      :model-value="row.fields"
                      :game="shownGame"
                      :folder="folders[row.id]"
                      :rows="listOthers(row)"
                      @update:model-value="changeFields(row, $event)"
                    />
                  </template>
                </ModList>
                <p
                  v-else
                  class="rounded-lg border border-dashed border-accented px-4 py-5 text-center text-13 text-dimmed"
                >
                  No mods yet
                </p>
                <div class="flex gap-2">
                  <UButton label="New mod" icon="i-lucide-plus" size="md" @click="addNewMod()" />
                  <UButton label="Add mods…" icon="i-lucide-layers" size="md" @click="addMods()" />
                </div>
              </section>

              <section class="flex flex-col gap-2.5">
                <h2 :class="HEADING">Workspace</h2>
                <div class="grid grid-cols-2 gap-4">
                  <UFormField label="Name" :error="nameError">
                    <UInput v-model="name" class="w-full" />
                  </UFormField>
                  <UFormField label="Language" help="Language of your mods' localization">
                    <USelect
                      v-model="language"
                      :items="languages ?? []"
                      value-key="folder"
                      class="w-full"
                    />
                  </UFormField>
                </div>
              </section>
            </template>
            <p v-else-if="shownGame && installs" class="text-13 text-warning">
              {{ shownGame.name }} not found. Add its folder under Another install…
            </p>
          </div>

          <aside
            v-if="shownGame && installId"
            class="flex flex-col gap-5 rounded-lg border border-default bg-muted p-4"
          >
            <section class="flex flex-col gap-3">
              <h2 class="text-13 font-semibold">Files Created</h2>
              <template v-for="{ id, fields } in newMods" :key="id">
                <CreatedFiles
                  v-if="folders[id]?.path"
                  :model-value="fields.folders"
                  :game="shownGame"
                  :folder="folders[id]"
                  @update:model-value="changeFields({ id, fields }, { folders: $event })"
                />
              </template>
              <p v-if="!hasFiles" class="text-12 text-dimmed">None</p>
            </section>
            <section v-if="otherVersions.length || skipped.length" class="flex flex-col gap-3">
              <h2 class="text-13 font-semibold">Warnings</h2>
              <div v-if="otherVersions.length" class="flex items-start gap-2 text-12">
                <UIcon
                  name="i-lucide-triangle-alert"
                  class="mt-0.5 size-3.5 shrink-0 text-warning"
                />
                <div class="flex min-w-0 flex-col gap-1">
                  <span>{{ plural(otherVersions.length, "mod") }} for another game version</span>
                  <span v-for="row in otherVersions" :key="row.id" class="text-dimmed"
                    >{{ row.name }}, {{ row.mod?.descriptor.supportedVersion }}</span
                  >
                </div>
              </div>
              <div v-for="mod in skipped" :key="mod.dir" class="flex items-start gap-2 text-12">
                <UIcon
                  :name="mod.broken ? 'i-lucide-folder-x' : 'i-lucide-circle-off'"
                  class="mt-0.5 size-3.5 shrink-0 text-warning"
                />
                <div class="flex min-w-0 grow flex-col">
                  <span class="break-words">{{ mod.descriptor.name || nameOf(mod.dir) }}</span>
                  <span class="text-dimmed">{{
                    mod.broken ? "Mod folder missing" : "Off in the playset"
                  }}</span>
                </div>
                <UButton v-if="!mod.broken" label="Add" size="xs" @click="addRows([mod])" />
              </div>
            </section>
            <UButton
              label="How a mod works"
              icon="i-lucide-layers"
              variant="ghost"
              class="self-start"
              @click="isExplaining = true"
            />
          </aside>
        </div>
      </div>
    </div>

    <footer class="flex shrink-0 justify-end gap-2 border-t border-default px-6 py-3">
      <UButton label="Cancel" variant="ghost" size="md" :to="{ name: 'library' }" />
      <UButton
        type="submit"
        :label="isForMod ? 'Create mod' : 'Create workspace'"
        color="primary"
        variant="solid"
        size="md"
        :disabled="!canCreate"
        :loading="isCreating"
      />
    </footer>
    <TipStrip> A <b>workspace</b> is one game install and a list of mods in load order. </TipStrip>

    <InstallsDialog
      v-if="shownGame"
      v-model:open="isPickingInstall"
      v-model:install-id="installId"
      :game-id="shownGame.id"
    />
    <HowModWorks
      v-model:open="isExplaining"
      :game-id="store.gameId"
      :mod-title="newMods[0]?.fields.name ?? ''"
    />
  </form>
</template>
