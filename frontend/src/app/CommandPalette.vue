<script setup lang="ts">
import type { CommandPaletteGroup, CommandPaletteItem } from "@nuxt/ui";
import { sanitizeSnippet } from "@nuxt/ui/utils/search";
import { useQuery } from "@pinia/colada";
import { refDebounced, useEventBus, useLocalStorage } from "@vueuse/core";
import type { UseFuseOptions } from "@vueuse/integrations/useFuse";
import { escapeRegExp } from "es-toolkit";
import { computed, shallowRef, useTemplateRef, watch } from "vue";

import type { Place } from "@services/workspace/models";
import OriginChip from "@/components/OriginChip.vue";
import { toDatabaseColor } from "@/lib/databaseColor";
import { keepMovedFocus } from "@/lib/focus";
import { describeError, list, toSentence } from "@/lib/format";
import { databasesQuery, symbolsQuery } from "@/queries/editor";
import { fileSearchQuery } from "@/queries/search";
import { workspacesQuery } from "@/queries/workspace";
import { useEditorStore } from "@/stores/editor";
import { SETTING_TEXTS, useSettingsStore } from "@/stores/settings";
import { COMMAND_BUS } from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";

import * as commands from "./commands";
import { homeRoute, listShownTools, PAGES, type Page, type PageName } from "./pages";
import { router } from "./router";
import { SETTINGS_PAGES } from "./settings/pages";

interface Row extends CommandPaletteItem {
  /** What Enter does, as the foot's button says it. A switch says its own. */
  act?: string;
  /** What the button in the row does, which shows while the row is picked. */
  other?: { label: string; onSelect: () => void };
  /** Tells whether the row's switch is on. */
  isOn?: () => boolean;
  /** The color of a definition's icon, as CSS. */
  iconColor?: string;
}

const GROUPS = {
  settings: { label: "Settings", list: listSettings },
  commands: { label: "Commands", list: listCommands },
  workspaces: { label: "Workspaces", list: listWorkspaces },
  help: { label: "Help", list: listHelp },
  definitions: { label: "Definitions", list: listSymbols },
  keys: { label: "Localization Keys", list: listSymbols },
  files: { label: "Files", list: listFiles },
};
type GroupId = keyof typeof GROUPS;
const ALL: GroupId[] = ["settings", "commands", "workspaces", "help", "definitions", "files"];
/** The groups whose rows Go finds and ranks. */
const FOUND: GroupId[] = ["definitions", "keys", "files"];
/** The groups that a mark typed first leaves. The foot names the first of each. */
const MARKS: Record<string, [GroupId, ...GroupId[]]> = {
  ">": ["commands", "workspaces", "help", "settings"],
  "@": ["definitions"],
  "#": ["keys"],
};
/** The most rows that Go gives for a group. */
const LIMIT = 50;
/** The most rows of a group that stands beside others. */
const SHOWN = 5;
const RECENT = 5;
const FUSE: UseFuseOptions<Row> = {
  // The component adds the label itself, with a weight of 1, which these stay under.
  fuseOptions: {
    keys: SETTING_TEXTS.map((key) => ({ ...key, weight: 0.1 })),
    threshold: 0.3,
  },
  resultLimit: Infinity,
};

const editor = useEditorStore();
const settings = useSettingsStore();
const workspace = useWorkspaceStore();
const commandBus = useEventBus(COMMAND_BUS);
const panel = useTemplateRef("panel");
const open = shallowRef(false);
const term = shallowRef("");
const words = computed(() => term.value.trim());
const narrowed = shallowRef<GroupId[]>();
// The list that a command hands over, to be picked from alone.
const handed = shallowRef<CommandPaletteGroup>();
const shownIds = computed(
  () => narrowed.value ?? (words.value ? ALL : (["files", "commands"] as GroupId[])),
);
const placeholder = computed(() => {
  const labels = (narrowed.value ?? ALL).map((id) => GROUPS[id].label.toLowerCase());

  return handed.value?.label ?? `Search ${list(labels)}`;
});

commandBus.on((command) => {
  if (command === "palette.open") show();
  if (command === "editor.goToFile") show(["files"]);
});
useEventBus<CommandPaletteGroup>("pmt.choices").on((group) => {
  show();
  handed.value = group;
});

/** Shows the search over some groups, or over all of them, with a text typed. */
function show(ids?: GroupId[], text = ""): void {
  narrowed.value = ids;
  handed.value = undefined;
  search(text);
  open.value = true;
  // The dialog focuses the box when it opens. Where it is open, a button may have the focus.
  panel.value?.querySelector("input")?.focus();
}

function search(text: string): void {
  term.value = text;
  isHeld.value = false;
}

/** Narrows the search by a mark typed first, which does not stay in the box. */
function takeMark(event: InputEvent): void {
  const input = event.target as HTMLInputElement;
  const ids = MARKS[event.data?.charAt(0) ?? ""];
  if (!ids || handed.value || input.selectionStart) return;
  event.preventDefault();
  show(ids, event.data?.slice(1) + input.value.slice(input.selectionEnd ?? 0));
}

// Go is asked once the typing rests, and its rows show for the words they were found for alone.
const rested = refDebounced(words, 150);
const canAsk = computed(
  () => open.value && !handed.value && workspace.isOpen() && words.value.length > 1,
);
const asked = computed(() => (canAsk.value && words.value === rested.value ? words.value : ""));
const isKeys = computed(() => shownIds.value.includes("keys"));
const asksFiles = computed(() => !!asked.value && shownIds.value.includes("files"));
const asksSymbols = computed(
  () => !!asked.value && (isKeys.value || shownIds.value.includes("definitions")),
);
const files = useQuery(() => ({
  ...fileSearchQuery({ query: asked.value, limit: LIMIT }),
  enabled: asksFiles.value,
}));
const symbols = useQuery(() => ({
  ...symbolsQuery({ query: asked.value, localization: isKeys.value, limit: LIMIT }),
  enabled: asksSymbols.value,
}));
const { data: origins } = useQuery(() => ({ ...databasesQuery, enabled: asksSymbols.value }));
/** The databases by name, with their icons and colors. */
const databases = computed(() => {
  const groups = (origins.value ?? []).flatMap((origin) => origin.groups ?? []);

  return new Map(
    groups.flatMap((group) => group.databases ?? []).map((database) => [database.name, database]),
  );
});
const isAnswered = computed(
  () =>
    !!asked.value &&
    !(asksFiles.value && files.isPending.value) &&
    !(asksSymbols.value && symbols.isPending.value),
);
const emptyText = computed(() => {
  const error = files.error.value ?? symbols.error.value;
  if (canAsk.value && !isAnswered.value) return "Searching…";
  if (isAnswered.value && error) return describeError(error);

  return handed.value || words.value.length > 1 ? "Nothing found." : "Type two letters or more.";
});

const { data: workspaces } = useQuery(workspacesQuery);
const recent = useLocalStorage<string[]>("pmt.palette.recent", []);
const picked = shallowRef<{ ref: HTMLElement; value: Row }>();
// The component picks its first row again when its rows change. So once an arrow key or the pointer
// has picked one, the rows stay as they are until the next letter or another workspace.
const isHeld = shallowRef(false);
watch([() => workspace.activeId(), () => workspace.isOpen()], () => (isHeld.value = false));
const groups = computed<CommandPaletteGroup<Row>[]>((held) => {
  if (isHeld.value && held) return held;
  if (handed.value) return [makeGroup("handed", "", handed.value.items ?? [])];
  const listed = shownIds.value
    .filter((id) => !FOUND.includes(id) || isAnswered.value)
    .map((id) => makeGroup(id, GROUPS[id].label, GROUPS[id].list()));

  return words.value ? listed : [makeGroup("recent", "Recently Used", listRecent()), ...listed];
});

function hold(event: Event): void {
  const isOnRow = event.type === "keydown" || !!(event.target as Element).closest("[role=option]");
  if (picked.value && isOnRow) isHeld.value = true;
}

function makeGroup(id: string, label: string, items: Row[]) {
  return {
    id,
    label,
    ignoreFilter: FOUND.includes(id as GroupId),
    items: items.map((row) => ({
      ...row,
      onSelect: (event: Event) => run(row.onSelect, event),
      flip: row.onSelect,
    })),
    postFilter: (_: string, rows: Row[]) => trim(id as GroupId, label, rows.map(light)),
  };
}

/** Closes the search and does a row's act, which may show the search again with a list. */
function run(act: Row["onSelect"], event: Event): void {
  open.value = false;
  act?.(event);
}

/** Cuts a group that stands beside others to its best rows, and a last one that shows it alone. */
function trim(id: GroupId, label: string, rows: Row[]): Row[] {
  const isAlone = !!narrowed.value || !!handed.value || !words.value;
  if (isAlone || rows.length <= SHOWN + 1) return rows;
  const count = rows.length === LIMIT ? "More" : `${rows.length - SHOWN} more`;
  const more = {
    label: `${count} ${label.toLowerCase()}`,
    ui: { item: "ps-9", itemLabelBase: "text-12 text-secondary" },
    act: "Show more",
    onSelect: () => show([id], term.value),
  };

  return [...rows.slice(0, SHOWN), more];
}

/** Marks the words typed. The component's own marks cut off what stands before them. */
function light(row: Row): Row {
  const typed = words.value.split(/[\s"^!]+/).filter(Boolean);
  const pattern = RegExp(typed.map(escapeRegExp).join("|") || "(?!)", "gi");
  const mark = (text = "") => sanitizeSnippet(text.replace(pattern, "<mark>$&</mark>"));

  return {
    ...row,
    labelHtml: mark(row.label),
    suffixHtml: mark(row.suffix),
    descriptionHtml: mark(row.description),
  };
}

function describeAct({ isOn, act = "Pick" }: Row): string {
  if (!isOn) return act;

  return isOn() ? "Turn off" : "Turn on";
}

function listRecent(): Row[] {
  const places = shownIds.value.includes("files") ? editor.listRecent() : [];
  const ids = shownIds.value.includes("commands") ? recent.value : [];
  const used = ids.flatMap((id) => commands.findCommand(id) ?? []).filter((row) => row.when());

  return [...places.map(makeFile), ...used.map(makeCommand)];
}

function listSettings(): Row[] {
  return settings.rows.flatMap(({ type, ...setting }) => {
    const { key, heading } = setting;
    const act = "Show in Settings";
    const onSelect = () => commandBus.emit("settings.open", key);
    const prefix = heading && `${heading}:`;
    const row = { ...setting, prefix, icon: "i-lucide-settings", slot: "row", act, onSelect };
    const toggle = {
      ...row,
      words: `toggle ${setting.words}`,
      other: { label: act, onSelect },
      isOn: () => settings.isOn(key),
      onSelect: () => settings.write(key, String(!settings.isOn(key))),
    };
    if (type === "switch") return [toggle];
    if (type !== "pages" && type !== "checks") return [row];
    // The settings of the pages and the checks list those that are off.
    const isListed = (value: string) => settings.list(key).includes(value);
    const choices = setting.choices ?? [];
    const on = choices.filter(({ value }) => !isListed(value));
    // The last page shown cannot be hidden, so it has no row.
    const items =
      type === "pages" && on.length === 1 ? choices.filter((row) => row !== on[0]) : choices;
    const toggles = items.map(({ value, label }) => {
      return {
        ...toggle,
        prefix: type === "pages" ? "" : "Check:",
        label: type === "pages" ? `Show the ${label} page` : label,
        description: setting.label,
        words: `${toggle.words} ${value}`,
        choices: [],
        other: {
          label: act,
          onSelect: () => commandBus.emit("settings.open", type === "pages" ? key : value),
        },
        isOn: () => !isListed(value),
        onSelect: () => settings.writeItem(key, value, !isListed(value)),
      };
    });

    return [row, ...toggles];
  });
}

function listCommands(): Row[] {
  const tools = workspace.activeId() ? listShownTools() : [];
  const pages: PageName[] = ["library", "new-workspace", ...tools];
  // With nothing typed, those used last stand above.
  const listed = commands.COMMANDS.filter(
    (row) => row.when() && (words.value || !recent.value.includes(row.id)),
  );

  return [
    ...listed.map(makeCommand),
    ...pages.map((name) => {
      const { title, icon = "i-lucide-plus" }: Page = PAGES[name];
      const onSelect = () => commands.openPage(name);

      return { label: title, prefix: "Page:", icon, act: "Open", onSelect };
    }),
  ];
}

function makeCommand(command: commands.Command): Row {
  return {
    ...command,
    // It stands in Settings alone, and is no text to find a command by here.
    heading: undefined,
    kbds: commands.listShortcuts(command)[0],
    act: "Run",
    onSelect: (event) => {
      const others = recent.value.filter((id) => id !== command.id);
      recent.value = [command.id, ...others].slice(0, RECENT);
      command.onSelect?.(event);
    },
  };
}

function listWorkspaces(): Row[] {
  return (workspaces.value ?? []).map(({ record }) => ({
    label: record.name,
    icon: record.id === workspace.activeId() ? "i-lucide-check" : "i-lucide-folder",
    act: "Open",
    onSelect: () => void router.push(homeRoute(record)),
  }));
}

function listHelp(): Row[] {
  return [
    {
      label: "Words PMT uses",
      words: "beginner new modder help meaning term workspace install load order scope game files",
      icon: "i-lucide-circle-help",
      act: "Open Help",
      onSelect: () => commandBus.emit("help.open"),
    },
    {
      label: "How a mod works",
      words: "beginner new modder help tutorial learn start folder file key override",
      icon: "i-lucide-layers",
      act: "Open",
      onSelect: () => commandBus.emit("help.howModWorks"),
    },
  ];
}

/** Lists definitions by their titles, or localization keys with their texts. */
function listSymbols(): Row[] {
  return (symbols.data.value ?? []).map(
    ({ name, title, database: databaseName, label = "", site }) => {
      const { place, range } = site;
      const database = isKeys.value ? undefined : databases.value.get(databaseName);
      const { startLineNumber: lineNumber, startColumn: column } = range;
      const details = isKeys.value ? [title] : [toSentence(label), title && name];
      const canOverride = !isKeys.value && place.readOnly && commands.canCopyToMod([place]);
      const override = {
        label: "Override in a mod…",
        onSelect: () => void commands.overrideEntry(place, lineNumber, column, title || name),
      };

      return {
        ...makeFile(place),
        label: isKeys.value ? name : title || name,
        suffix: undefined,
        description: [...details, place.relativePath].filter(Boolean).join(" · "),
        icon: isKeys.value ? "i-lucide-languages" : (database?.icon ?? "i-lucide-braces"),
        iconColor: database && toDatabaseColor(database.color),
        other: canOverride ? override : undefined,
        onSelect: () => editor.show(place, { lineNumber, column }),
      };
    },
  );
}

function listFiles(): Row[] {
  return (files.data.value ?? []).map(makeFile);
}

function makeFile(place: Place): Row {
  return {
    label: place.name,
    suffix: place.folder,
    icon: "i-lucide-file",
    slot: "row",
    origin: place.origin,
    act: "Open in Code",
    onSelect: () => editor.show(place),
  };
}
</script>

<template>
  <UModal
    v-model:open="open"
    title="Search and Commands"
    :content="{ onCloseAutoFocus: keepMovedFocus }"
    :ui="{ content: 'top-14 translate-y-0 sm:max-w-195' }"
  >
    <template #content>
      <!-- What the box and the rows hear passes through here. The component is not told that the pointer
      left, or it would let go of the row that Enter runs. -->
      <div
        ref="panel"
        class="contents"
        @beforeinput="takeMark"
        @keydown.backspace="term || show()"
        @keydown.up.down.home.end="hold"
        @pointermove="hold"
        @pointerleave.capture.stop
      >
        <UCommandPalette
          :search-term="term"
          :groups="groups"
          :fuse="FUSE"
          :placeholder="placeholder"
          class="max-h-140"
          @highlight="picked = $event"
          @leave="picked = undefined"
          @update:search-term="search"
        >
          <template #close>
            <UKbd value="Esc" />
          </template>
          <template #empty>
            <!-- The component does not say that the row it picked is gone. -->
            <span :ref="() => (picked = undefined)">{{ emptyText }}</span>
          </template>
          <template #row-leading="{ item, ui }">
            <UIcon
              :name="item.icon"
              :class="ui.itemLeadingIcon()"
              :style="{ color: item.iconColor }"
            />
          </template>
          <template #row-trailing="{ item }">
            <!-- The rows would take its keys for their own. -->
            <span
              v-if="item.other"
              class="hidden group-data-highlighted:flex"
              @click.stop
              @keydown.enter.space.stop
            >
              <UButton
                :label="item.other.label"
                size="xs"
                @click="run(item.other.onSelect, $event)"
              />
            </span>
            <OriginChip v-if="item.origin" :origin="item.origin" />
            <span v-else-if="!item.isOn" class="text-12 text-dimmed">
              opens {{ SETTINGS_PAGES.flat().find((row) => row.value === item.section)?.label }}
            </span>
            <template v-else>
              <UBadge v-if="settings.isOwn(item.key)" label="Workspace" size="sm" />
              <span class="flex" @click.stop @mousedown.prevent>
                <USwitch
                  v-bind="{ tabindex: -1 }"
                  :model-value="item.isOn()"
                  size="sm"
                  :aria-label="item.label"
                  @update:model-value="item.flip"
                />
              </span>
            </template>
          </template>
          <template #footer>
            <div class="flex h-7.5 items-center gap-3.5 text-12 text-dimmed">
              <span v-if="narrowed || handed" class="flex items-center gap-1.5">
                <UKbd value="backspace" />in the empty box shows every group
              </span>
              <template v-else>
                <span v-for="([id], mark) in MARKS" :key="mark" class="flex items-center gap-1.5">
                  <UKbd :value="mark" />{{ GROUPS[id].label.toLowerCase() }}
                </span>
              </template>
              <UButton
                v-if="picked"
                :label="describeAct(picked.value)"
                trailing-icon="i-lucide-corner-down-left"
                color="primary"
                variant="solid"
                size="sm"
                class="ms-auto"
                @click="picked.ref.click()"
              />
            </div>
          </template>
        </UCommandPalette>
      </div>
    </template>
  </UModal>
</template>
