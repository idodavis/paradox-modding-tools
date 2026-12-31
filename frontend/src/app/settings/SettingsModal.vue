<script setup lang="ts">
import type { NavigationMenuItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { useEventBus, useEventListener } from "@vueuse/core";
import { useFuse } from "@vueuse/integrations/useFuse";
import { useSortable } from "@vueuse/integrations/useSortable";
import { groupBy, sortBy } from "es-toolkit";
import { computed, nextTick, shallowRef, useTemplateRef, watch } from "vue";
import { useRouter } from "vue-router";

import type { Choice, Setting } from "@services/app/models";
import type { Mod } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";
import {
  COMMANDS,
  EDITOR_KEYS,
  findCommand,
  hasChangedShortcut,
  HEADINGS,
  listShortcuts,
  type Command,
} from "@/app/commands";
import { TOOL_CHOICES } from "@/app/pages";
import AddModMenu from "@/components/AddModMenu.vue";
import ColorPicker from "@/components/ColorPicker.vue";
import FileSelector from "@/components/FileSelector.vue";
import InstallPicker from "@/components/InstallPicker.vue";
import OriginChip from "@/components/OriginChip.vue";
import ScriptSnippet from "@/components/ScriptSnippet.vue";
import SettingRow from "@/components/SettingRow.vue";
import TermInfo from "@/components/TermInfo.vue";
import { confirm } from "@/lib/feedback";
import { plural } from "@/lib/format";
import { checksQuery } from "@/queries/health";
import { ownListingsQuery } from "@/queries/publish";
import { languagesQuery, stateQuery } from "@/queries/workspace";
import { useEditorStore } from "@/stores/editor";
import { gameIcon, THEMES, useSettingsStore } from "@/stores/settings";
import { COMMAND_BUS } from "@/stores/windows";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";

import AgentsSection, { findAgentsTab } from "./AgentsSection.vue";
import ShortcutRow from "./ShortcutRow.vue";
import WorkspaceModCard from "./WorkspaceModCard.vue";

/** One page of Settings. */
interface Section {
  value: string;
  /** Empty for the open workspace's, which has its name. */
  label: string;
  icon: string;
  about: string;
  isReset?: boolean;
}

/** What the open workspace's page holds that is no setting, as its name. */
interface Field {
  field: "name" | "language" | "install" | "mods" | "colors" | "checklist" | "remove";
  section: string;
  heading: string;
  label: string;
  description: string;
  words: string;
}

type CommandRow = Command & { section: string; words: string };
type Row = Setting | CommandRow | Field;
type EditorKey = (typeof EDITOR_KEYS)[number];

/** Rows under one heading. */
interface Group {
  label: string;
  description?: string;
  rows: readonly (Row | EditorKey)[];
}

/** The pages in the rail's order, a list for each part of it. The second is the open workspace's. */
const SECTIONS: readonly (readonly Section[])[] = [
  [
    {
      value: "general",
      label: "General",
      icon: "i-lucide-settings",
      about: "What new modders are shown, the pages a workspace has, and what it opens with.",
      isReset: true,
    },
    {
      value: "appearance",
      label: "Appearance",
      icon: "i-lucide-palette",
      about: "The theme, light or dark, the sizes, and the editor's text.",
      isReset: true,
    },
    {
      value: "code",
      label: "Code",
      icon: "i-lucide-code",
      about: "Typing and reading script, the explorer, coats of arms and the Terminal's shell.",
      isReset: true,
    },
    {
      value: "keyboard",
      label: "Keyboard",
      icon: "i-lucide-keyboard",
      about:
        "A shortcut works where its command applies. Click one to press new keys; Escape keeps it.",
      isReset: true,
    },
    {
      value: "agents",
      label: "Agents",
      icon: "i-lucide-sparkles",
      about:
        "The agents the agent pane runs, the files they follow, their permissions, and PMT's tools for agents you run yourself.",
    },
  ],
  [
    {
      value: "workspace",
      label: "",
      icon: "i-lucide-folder",
      about: "This workspace's name, language, install and mods, and what it sets differently.",
    },
    {
      value: "mods",
      label: "Mods and load order",
      icon: "i-lucide-layers",
      about: "Mods load top to bottom after the game.",
    },
  ],
  [
    {
      value: "changed",
      label: "Changed by you",
      icon: "i-lucide-pencil",
      about: "Every setting that is not as PMT has it, each with a way back.",
    },
  ],
];
const FIELDS: readonly Field[] = (
  [
    {
      field: "name",
      label: "Name",
      description: "Shown in the Library and the workspace switcher.",
      words: "rename title",
    },
    {
      field: "language",
      label: "Localization language",
      description: "Used for localization gaps, hover text and new mods' localization files.",
      words: "translation english",
    },
    {
      field: "install",
      label: "Game install",
      description: "The game files this workspace reads. Changing it reads the workspace again.",
      words: "folder version path",
    },
    {
      field: "mods",
      label: "Mods and load order",
      description: "The mods in the order the game loads them, each with its name, color and eras.",
      words: "add external workshop",
    },
    {
      field: "colors",
      label: "Mod colors",
      description: "Each mod gets a color when it joins a workspace and keeps it.",
      words: "origin automatic",
    },
    {
      field: "checklist",
      label: "Show the first-mod checklist",
      description: "On the Library's card while a step is left, with Guidance for new modders on.",
      words: "tutorial beginner",
    },
    {
      field: "remove",
      label: "Remove this workspace",
      description: "Its mods' folders stay on your disk.",
      words: "delete",
    },
  ] as const
).map((field) => ({ ...field, section: "workspace", heading: "This workspace" }));
const SAMPLE = `my_events.0001 = {
\ttype = character_event
\ttitle = my_events.0001.t
\ttrigger = { is_adult = yes }
\t# A chaplain asks for gold
\toption = { add_gold = -50 }
}`;

const router = useRouter();
const settings = useSettingsStore();
const store = useWorkspaceStore();
const commandBus = useEventBus(COMMAND_BUS);
const open = shallowRef(false);
const isHelpOpen = shallowRef(false);
const section = shallowRef("general");
const agentsTab = shallowRef("agents");
// The setting that Settings was opened at, until the next click.
const highlighted = shallowRef("");

commandBus.on((command, target) => {
  if (command === "compare.show") open.value = false;
  if (command !== "settings.open") return;
  openAt(target);
  open.value = true;
});
useEventListener(document, "pointerdown", () => (highlighted.value = ""), { capture: true });
// A file that is shown would stand behind the dialog. One an agent shows is not the user's act.
useEditorStore().$onAction(({ name, args }) => {
  if (["showHere", "open"].includes(name) && !args.some((arg) => arg === "agent"))
    open.value = false;
});

/** Shows a page by its name, a setting by its key, a mod by its id, or the agent folder. */
function openAt(target = ""): void {
  const setting = settings.find(target);
  const mod = store.listMods().find((row) => row.id === target);
  const tab = findAgentsTab(target);
  if (tab) agentsTab.value = tab;
  if (mod) origin.value = mod.id;
  highlighted.value = setting?.key ?? "";
  if (target) show(mod ? "mods" : tab ? "agents" : (setting?.section ?? target));
}

const page = useTemplateRef("page");
// The dialog draws its page some ticks after it opens.
watch([page, highlighted], ([shown, key]) => shown && key && scrollTo(`setting-${key}`, "center"), {
  flush: "post",
});

function show(name: string): void {
  section.value = name;
  search.value = "";
  isHelpOpen.value = false;
}

/** Scrolls to an element of the page. The start page behind the dialog has a setting's row too. */
function scrollTo(id: string, block: ScrollLogicalPosition = "start"): void {
  void nextTick(() => page.value?.querySelector(`#${CSS.escape(id)}`)?.scrollIntoView({ block }));
}

const { data: state } = useQuery(stateQuery);
const { data: checks } = useQuery(checksQuery);
const id = computed(() => store.activeId());
const record = computed(() => (store.isOpen() ? store.active()?.record : undefined));
const sections = computed(() =>
  SECTIONS.filter((_, part) => part !== 1 || record.value).map((part) =>
    part.map((row) => ({ ...row, label: row.label || (record.value?.name ?? "") })),
  ),
);
const current = computed(() => {
  const all = sections.value.flat();

  return all.find((row) => row.value === section.value) ?? all[0];
});

const rows = computed<Row[]>(() => {
  const choices: Record<string, readonly Choice[] | undefined> = {
    theme: THEMES,
    page: TOOL_CHOICES,
    pages: TOOL_CHOICES,
    checks: checks.value?.map(({ code, label }) => ({ value: code, label })),
  };
  const listed = settings.rows ?? [];
  const shortcuts = listed.find((row) => row.type === "shortcuts");
  // Under each heading, the commands with keys come first.
  const commands = sortBy(COMMANDS, [
    (command) => HEADINGS.indexOf(command.heading),
    (command) => !listShortcuts(command)[0]?.length,
  ]);

  return [
    ...listed
      .filter((row) => row.type !== "shortcuts")
      .map((row) => ({ ...row, choices: [...(choices[row.type] ?? row.choices ?? [])] })),
    ...commands.map((command) => ({
      ...command,
      section: "keyboard",
      words: `${shortcuts?.label} ${shortcuts?.words} ${describeKeys(command)}`,
    })),
    ...(record.value ? FIELDS : []),
  ];
});
const changed = computed(() =>
  rows.value.filter(
    (row) =>
      (isSetting(row) && settings.isChanged(row)) || (isCommand(row) && hasChangedShortcut(row)),
  ),
);

const search = shallowRef("");
const query = computed(() => search.value.trim().replaceAll("+", " "));
const { results } = useFuse(query, rows, {
  fuseOptions: {
    keys: [
      "label",
      "prefix",
      "section",
      "heading",
      "description",
      "words",
      "choices.label",
      "choices.value",
    ],
    // Looser, "ctrl shift p" finds the shortcuts one letter off it.
    threshold: 0.07,
    ignoreLocation: true,
  },
});
const found = computed(() => {
  const hits = new Set(results.value.map((hit) => hit.item));

  return rows.value.filter((row) => hits.has(row));
});

/** The rows shown, under their headings: a page's own, or those of every page under its title. */
const groups = computed<Group[]>(() => {
  const name = current.value.value;
  if (query.value) return groupByPage(found.value);
  if (name === "changed") return groupByPage(changed.value);
  if (name === "agents") return [];
  const own = rows.value.filter((row) => row.section === name);
  const listed: Group[] = Object.entries(groupBy(own, (row) => row.heading)).map(
    ([label, rows]) => ({ label, rows }),
  );
  if (name === "keyboard") {
    const description = "The editor's own keys, which stay as they are.";
    listed.push({ label: "Editor", description, rows: EDITOR_KEYS });
  }

  if (name === "workspace") {
    const different = rows.value.filter((row) => isSetting(row) && settings.isOwn(row.key));
    const description = different.length
      ? "Every other setting is as it is everywhere."
      : "The menu at the end of a setting's row sets it for this one alone.";
    listed.push({ label: `Different in ${current.value.label}`, description, rows: different });
  }

  return listed;
});

const rail = computed<NavigationMenuItem[][]>(() =>
  sections.value.map((part) =>
    part.flatMap((row) => {
      const isCurrent = !query.value && row.value === current.value.value;
      const listed = query.value ? found.value.filter((hit) => hit.section === row.value) : [];
      const count = row.value === "changed" ? changed.value.length : listed.length;
      const game = row.value === "workspace" && gameIcon(state.value?.game?.id ?? "");
      const headings = isCurrent && groups.value.length > 1 ? groups.value : [];

      return [
        {
          label: row.label,
          ...(game ? { avatar: { src: game } } : { icon: row.icon }),
          active: isCurrent,
          badge: count || undefined,
          disabled: !!query.value && !count,
          class: query.value && !count ? "opacity-45" : undefined,
          onSelect: () => show(row.value),
        },
        ...headings.map(({ label }) => ({
          label,
          class: "ps-8.5 text-12 text-dimmed",
          onSelect: () => scrollTo(`settings-${label}`),
        })),
      ];
    }),
  ),
);

function isSetting(row: Row | EditorKey): row is Setting {
  return "appOnly" in row;
}

function isCommand(row: Row | EditorKey): row is CommandRow {
  return "when" in row;
}

/** Tells whether rows show their work on a sample of script. */
function isSampled({ rows }: Group): boolean {
  return rows.some((row) => isSetting(row) && row.type === "font");
}

function groupByPage(listed: Row[]) {
  return sections.value
    .flat()
    .map(({ value, label }) => ({ label, rows: listed.filter((row) => row.section === value) }))
    .filter((group) => group.rows.length);
}

/** Returns a command's shortcuts as they are typed, such as "ctrl shift p". */
function describeKeys(command: Command): string {
  const typed = listShortcuts(command).flat().join(" ");

  return typed.replaceAll("meta", "ctrl").replaceAll("arrow", "");
}

const resettable = computed(() =>
  (settings.rows ?? []).filter(
    (row) => row.section === current.value.value && settings.appValue(row.key) !== row.default,
  ),
);

async function resetSection(): Promise<void> {
  const confirmed = await confirm.open({
    title: `Reset ${current.value.label}?`,
    body: "What you changed on this page goes back to PMT's own. What is set for one workspace alone stays.",
    confirm: "Reset",
    destructive: true,
  });
  if (confirmed) settings.reset(resettable.value.map((row) => row.key));
}

const { update } = store;
const { data: languages } = useQuery(() => ({
  ...languagesQuery(record.value?.install ?? ""),
  enabled: !!record.value?.install,
}));
// A workspace with no language of its own uses the game's base language.
const baseLanguage = computed(() => languages.value?.find((language) => language.base)?.folder);

/** Renames the workspace, or gives the box its name again where it was emptied. */
function rename(event: Event): void {
  const input = event.target as HTMLInputElement;
  if (!record.value) return;
  const name = input.value.trim() || record.value.name;
  input.value = name;
  if (name !== record.value.name) update({ ...record.value, name });
}

async function removeWorkspace(): Promise<void> {
  if (!record.value || !(await store.remove(record.value))) return;
  open.value = false;
  void router.push({ name: "library" });
}

const PANES = [{ slot: "list", defaultSize: 45, minSize: 35, maxSize: 70 }, { slot: "card" }];
const CREATE = findCommand("mod.create");
const ROW =
  "relative flex h-14 min-w-0 items-center gap-2.5 border-b border-default ps-2 pe-3 text-start";
const PICKED =
  "bg-(--accent-soft) before:absolute before:inset-y-0 before:start-0 before:w-0.5 before:bg-primary";
// The record holds the game's automatic color as "".
const GAME_COLORS = [{ value: "", background: "var(--game)", label: "Automatic" }];

const origin = shallowRef("");
const preview = shallowRef<Mod[]>();
const mods = computed(() => store.listMods());
const ownIds = computed(() => store.listOwnMods().map((mod) => mod.id));
// a mod's own listing holds its Workshop id as Go resolves it, from its record or else its descriptor
const { data: ownListings } = useQuery(() => ({
  ...ownListingsQuery(ownIds.value),
  enabled: store.isOpen(),
}));
const selected = computed(
  () =>
    mods.value.find((mod) => mod.id === origin.value) ??
    (origin.value === VANILLA ? undefined : mods.value[0]),
);
const order = computed({
  get: () => preview.value ?? mods.value,
  set: (next) => {
    preview.value = next;
    reorder(next.map((mod) => mod.id));
  },
});
const isCustom = computed(
  () => !!record.value?.gameColor || mods.value.some((mod) => store.isCustom(mod.color)),
);

useSortable(useTemplateRef<HTMLElement>("list"), order, {
  handle: ".mod-handle",
  animation: 150,
  watchElement: true,
});
watch(mods, () => (preview.value = undefined));

const { mutate: reorder } = useMutation({
  mutation: (ids: string[]) => workspace.ReorderMods(id.value, ids),
  onError: () => (preview.value = undefined),
});
const { mutate: updateMod } = useMutation({
  mutation: ({ modId, dir }: { modId: string; dir: string }) =>
    store.updateMod(id.value, modId, { dir }),
});
const { mutate: resetColors } = useMutation({ mutation: () => workspace.ResetColors(id.value) });

/** Returns what a mod's row says after its version: its role, or its state on Steam. */
function describeStanding(mod: Mod): string {
  if (mod.workshop) return "Steam's copy";
  if (mod.external) return "External mod";

  return ownListings.value?.[ownIds.value.indexOf(mod.id)]?.workshopId
    ? "On Steam"
    : "Not published";
}

function pickIcon(mod: Mod): string {
  if (mod.workshop) return "i-lucide-lock";

  return mod.external ? "i-lucide-package" : "i-lucide-chevron-right";
}
</script>

<template>
  <UModal
    v-model:open="open"
    title="Settings"
    description="Saved as you change them"
    :ui="{
      content: 'h-[min(55rem,92vh)] sm:max-w-[min(85rem,94vw)]',
      header: 'min-h-13 py-2.5 pe-14 sm:pe-14',
      wrapper: 'flex-1',
      body: 'flex min-h-0 flex-1 overflow-hidden p-0 sm:p-0',
    }"
  >
    <template #actions>
      <UPopover v-model:open="isHelpOpen" :content="{ align: 'end' }">
        <UButton label="Help" icon="i-lucide-circle-help" variant="ghost" size="sm" />
        <template #content>
          <div class="flex w-100 flex-col p-2">
            <button
              v-for="row in sections.flat()"
              :key="row.value"
              type="button"
              class="flex flex-col items-start rounded-md px-2 py-1.5 text-start hover:bg-accented"
              @click="show(row.value)"
            >
              <span class="text-13 text-highlighted">{{ row.label }}</span>
              <span class="text-12 text-dimmed">{{ row.about }}</span>
            </button>
          </div>
        </template>
      </UPopover>
    </template>
    <template #body>
      <nav
        class="flex w-62 shrink-0 flex-col gap-3 overflow-y-auto border-e border-default bg-muted px-2.5 py-3.5"
      >
        <UInput v-model="search" icon="i-lucide-search" placeholder="Find a setting" size="sm" />
        <UNavigationMenu
          :items="rail"
          orientation="vertical"
          :ui="{ linkLabel: 'text-start whitespace-normal', link: 'text-13' }"
        />
      </nav>
      <div ref="page" class="flex min-w-0 grow flex-col gap-5 overflow-y-auto px-8 py-6">
        <div class="flex items-center gap-3">
          <div class="flex min-w-0 grow flex-col gap-0.5">
            <h1 class="flex items-center gap-2 text-20">
              {{ query ? plural(found.length, "setting") : current.label }}
              <TermInfo v-if="!query && current.value === 'mods'" term="load order" />
            </h1>
            <p class="text-13 text-dimmed">
              {{ query ? `for “${search.trim()}”` : current.about }}
            </p>
          </div>
          <UButton
            v-if="!query && current.isReset"
            label="Reset this section"
            icon="i-lucide-rotate-ccw"
            variant="ghost"
            :disabled="!resettable.length"
            @click="resetSection()"
          />
          <template v-if="!query && current.value === 'mods'">
            <UButton label="Create a new mod" size="md" @click="CREATE?.onSelect?.()" />
            <AddModMenu>
              <UButton
                label="Add an existing mod"
                icon="i-lucide-plus"
                trailing-icon="i-lucide-chevron-down"
                size="md"
              />
            </AddModMenu>
          </template>
        </div>

        <section
          v-for="group in groups"
          :id="`settings-${group.label}`"
          :key="group.label"
          :class="isSampled(group) && 'items-center gap-x-6 xl:grid xl:grid-cols-2'"
        >
          <h2 class="col-span-full mt-2 flex items-baseline gap-2.5 text-16">
            {{ group.label }}
            <span v-if="group.description" class="text-12 font-normal text-dimmed">{{
              group.description
            }}</span>
          </h2>
          <div class="divide-y divide-accented">
            <template v-for="row in group.rows" :key="row.label">
              <SettingRow
                v-if="isSetting(row)"
                :setting-key="row.key"
                :choices="row.choices ?? undefined"
                :is-compared="!query && current.value === 'workspace'"
                :is-highlighted="row.key === highlighted"
                :search="search"
                @open="openAt(row.key)"
              />
              <ShortcutRow v-else-if="isCommand(row)" :command="row" />
              <div v-else-if="'kbds' in row" class="flex min-h-11 items-center gap-2.5 text-13">
                <span class="min-w-0 grow truncate">{{ row.label }}</span>
                <span class="flex min-w-32 justify-center gap-0.5">
                  <UKbd v-for="kbd in row.kbds" :key="kbd" :value="kbd" />
                </span>
                <span class="size-7 shrink-0" />
              </div>
              <UFormField
                v-else-if="record"
                class="px-0 py-2.75"
                :label="row.label"
                :description="row.description"
                :orientation="row.field === 'install' ? 'vertical' : 'horizontal'"
                :ui="{ label: 'text-13 text-highlighted' }"
              >
                <UInput
                  v-if="row.field === 'name'"
                  :model-value="record.name"
                  class="w-80"
                  @change="rename"
                />
                <USelect
                  v-else-if="row.field === 'language'"
                  :model-value="record.language || baseLanguage"
                  :items="languages ?? []"
                  value-key="folder"
                  class="w-60"
                  @update:model-value="update({ ...record, language: $event })"
                />
                <template v-else-if="row.field === 'install'">
                  <InstallPicker
                    :model-value="record.install"
                    :game-id="state?.game?.id ?? ''"
                    @update:model-value="update({ ...record, install: $event })"
                  />
                  <p v-if="state?.installFound === false" class="mt-2 text-12 text-error">
                    The install's folder was not found. Pick where the game is now with Change
                    folder.
                  </p>
                </template>
                <UButton
                  v-else-if="row.field === 'mods'"
                  label="Open Mods and load order"
                  icon="i-lucide-layers"
                  @click="show('mods')"
                />
                <div
                  v-else-if="row.field === 'colors'"
                  class="flex flex-wrap items-center justify-end gap-2"
                >
                  <OriginChip
                    v-for="chip in [VANILLA, ...store.listModIds()]"
                    :key="chip"
                    :origin="chip"
                  />
                  <UButton
                    label="Reset all to automatic"
                    size="sm"
                    :disabled="!isCustom"
                    @click="resetColors()"
                  />
                </div>
                <USwitch
                  v-else-if="row.field === 'checklist'"
                  :model-value="!record.hideChecklist"
                  @update:model-value="update({ ...record, hideChecklist: !$event })"
                />
                <UButton
                  v-else
                  label="Remove"
                  icon="i-lucide-trash-2"
                  color="error"
                  variant="ghost"
                  @click="removeWorkspace()"
                />
              </UFormField>
            </template>
          </div>
          <ScriptSnippet
            v-if="isSampled(group)"
            :text="SAMPLE"
            :line="8"
            class="my-2 rounded-md pb-2"
          />
        </section>

        <AgentsSection
          v-if="!query && current.value === 'agents'"
          v-model:tab="agentsTab"
          :highlight="highlighted"
        />
        <USplitter
          v-if="!query && current.value === 'mods' && state?.open && record"
          :items="PANES"
          auto-save-id="pmt.settings.mods"
          class="min-h-0 grow"
          :ui="{ handle: 'mx-2.5' }"
        >
          <template #list>
            <div
              class="flex min-w-0 flex-1 flex-col overflow-hidden rounded-lg border border-default bg-muted"
            >
              <div class="flex h-10 shrink-0 items-center border-b border-default px-3.5">
                <span class="text-13 font-semibold">Load order</span>
                <span class="grow" />
                <span class="text-12 text-dimmed">Drag to reorder</span>
              </div>
              <div class="min-h-0 grow overflow-y-auto">
                <button
                  type="button"
                  class="w-full text-dimmed"
                  :class="[ROW, selected ? 'hover:bg-accented' : PICKED]"
                  @click="origin = VANILLA"
                >
                  <span class="w-3.5 shrink-0" />
                  <span class="w-3.5 shrink-0 text-center font-mono text-11">0</span>
                  <span
                    class="size-5.5 shrink-0 rounded-md border border-accented"
                    :style="{ background: store.originColor(VANILLA) }"
                  />
                  <span class="flex min-w-0 grow flex-col">
                    <span class="truncate text-13 font-medium text-toned">{{
                      state.game?.name
                    }}</span>
                    <span class="truncate text-11">Game install, read only</span>
                  </span>
                  <UIcon name="i-lucide-lock" class="size-3.5" />
                </button>
                <div ref="list">
                  <div
                    v-for="(mod, index) in order"
                    :key="mod.id"
                    role="button"
                    tabindex="0"
                    :class="[ROW, selected?.id === mod.id ? PICKED : 'hover:bg-accented']"
                    @click="origin = mod.id"
                    @keydown.enter="origin = mod.id"
                  >
                    <UIcon
                      name="i-lucide-grip-vertical"
                      class="mod-handle size-3.5 shrink-0 cursor-grab text-dimmed"
                    />
                    <span class="w-3.5 shrink-0 text-center font-mono text-11 text-dimmed">{{
                      index + 1
                    }}</span>
                    <span
                      class="size-5.5 shrink-0 rounded-md border border-accented"
                      :style="{ background: store.originColor(mod.id) }"
                    />
                    <span class="flex min-w-0 grow flex-col">
                      <span class="truncate text-13 font-medium">{{ mod.descriptor.name }}</span>
                      <span v-if="mod.broken" class="truncate text-11 text-error"
                        >Folder not found</span
                      >
                      <span v-else class="truncate text-11 text-dimmed">
                        {{ mod.descriptor.version }} · {{ describeStanding(mod) }}
                      </span>
                    </span>
                    <FileSelector
                      v-if="mod.broken"
                      :path="mod.dir"
                      folder
                      :filter="[]"
                      @update:path="updateMod({ modId: mod.id, dir: $event })"
                    >
                      <template #default="{ browse }">
                        <UButton label="Locate" @click.stop="browse" />
                      </template>
                    </FileSelector>
                    <UIcon v-else :name="pickIcon(mod)" class="size-3.5 shrink-0 text-dimmed" />
                  </div>
                </div>
              </div>
              <p class="shrink-0 border-t border-default px-3.5 py-3 text-12 text-dimmed">
                Health and Almanac follow a new order as soon as you drop it. Colors stay with the
                mod, not the position.
              </p>
            </div>
          </template>
          <template #card>
            <WorkspaceModCard
              v-if="selected"
              :key="selected.id"
              :workspace-id="id"
              :mod="selected"
            />
            <div
              v-else
              class="flex min-w-0 flex-1 flex-col overflow-hidden rounded-lg border border-default bg-muted"
            >
              <div class="flex items-center gap-3.5 border-b border-default px-5 py-4">
                <img :src="gameIcon(state.game?.id ?? '')" alt="" class="size-9 rounded-lg" />
                <div class="flex min-w-0 flex-col gap-0.5">
                  <span class="truncate text-16">{{ state.game?.name }}</span>
                  <span class="text-12 text-dimmed">Game install, read only</span>
                </div>
              </div>
              <ColorPicker
                :model-value="record.gameColor"
                :items="GAME_COLORS"
                note="Automatic, a grey of the theme"
                class="px-5 py-4"
                @update:model-value="update({ ...record, gameColor: $event })"
              />
            </div>
          </template>
        </USplitter>
      </div>
    </template>
  </UModal>
</template>
