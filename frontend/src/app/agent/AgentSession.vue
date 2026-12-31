<!--
  One session with an agent: its transcript, what runs beside its answer and
  the prompt box.
-->
<script setup lang="ts">
import type { SessionConfigOption } from "@agentclientprotocol/sdk/experimental/v2";
import type { DropdownMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import {
  refDebounced,
  until,
  useEventBus,
  useEventListener,
  useIntervalFn,
  useTimestamp,
} from "@vueuse/core";
import { groupBy } from "es-toolkit";
import { computed, shallowRef, useTemplateRef, watch } from "vue";

import { FileState, type File } from "@services/agent/models";
import type { Skeleton } from "@services/app/models";
import { ShowFolder } from "@services/app/service";
import type { Chip } from "@services/mcp/models";
import type { Place } from "@services/workspace/models";
import AgentSignIn from "@/components/AgentSignIn.vue";
import { reportError } from "@/lib/feedback";
import { describeCost, describeDuration, list, plural } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { agentFilesQuery } from "@/queries/agent";
import { symbolsQuery } from "@/queries/editor";
import { fileSearchQuery } from "@/queries/search";
import { placeQuery } from "@/queries/workspace";
import {
  CHOICE_CATEGORIES,
  createAgentFile,
  FILE_STATES,
  isBypassMode,
  listChoices,
  useAgentStore,
  type Image,
  type Session,
} from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { useSettingsStore } from "@/stores/settings";
import { useToolViewStore } from "@/stores/toolView";
import { COMMAND_BUS } from "@/stores/windows";
import { FILE_DRAG, ORIGIN_AGENT_FOLDER, useWorkspaceStore } from "@/stores/workspace";

import AgentPlan from "./AgentPlan.vue";
import AgentSetting from "./AgentSetting.vue";
import AgentTranscript, { splitChips } from "./AgentTranscript.vue";
import AgentUsage from "./AgentUsage.vue";
import AgentWork from "./AgentWork.vue";

/** A SelectOption is one of the agent's settings whose value is one of a list. */
type SelectOption = Extract<SessionConfigOption, { type: "select" }>;

const { session, narrow = false } = defineProps<{ session: Session; narrow?: boolean }>();

// The kinds of setting drawn as a picker each. The agent's other settings are in one menu.
const CATEGORIES = ["model", "thought_level", "mode"];
// The id of the setting whose choices are the agent's subagents, as Claude
// names it.
const SUBAGENTS = "agent";
// The name of a new skill, command or subagent: letters, digits and dashes.
const IDENTIFIER = /^[a-z0-9][a-z0-9-]*$/i;
// The prompt box is an inset card whose border turns lighter, not colored, while it has the focus.
const PROMPT_CARD =
  "rounded-lg px-2.5 focus-within:ring-accented has-[textarea:focus-visible]:outline-0 has-[textarea:focus-visible]:ring-accented";
// What sits under the transcript: the row of what runs, over the prompt box.
const DOCK = "flex flex-col gap-1.5 self-center border-t-0";
// A wide pane keeps the transcript and the prompt box to a readable column; a narrow one fills them.
const FRAMES = {
  narrow: { content: "px-3.5 py-4", column: "", prompt: `${DOCK} mb-3 w-[calc(100%-1.5rem)]` },
  wide: {
    content: "px-7 py-5",
    column: "mx-auto w-full max-w-200",
    prompt: `${DOCK} mb-4.5 w-[calc(100%-3.5rem)] max-w-200`,
  },
};
// What PMT says of each kind of setting that has a picker: the picker's name
// where the agent has no such setting, and its panel's title and line.
// {agent} is the agent's name.
const PANELS: Record<string, { name: string; title: string; description: string }> = {
  model: {
    name: "Model",
    title: "Model",
    description:
      "The model {agent} answers with in this session. A change takes effect with your next message.",
  },
  thought_level: {
    name: "Effort",
    title: "Effort",
    description:
      "How long {agent} thinks before it answers and acts. More effort is slower and uses more of your plan.",
  },
  mode: {
    name: "Mode",
    title: "What {agent} may do without asking",
    description:
      "PMT refuses a change to the game's files and to an external mod whenever it is asked, and asks before a " +
      "file outside the workspace changes.",
  },
};
// PMT's line for each effort level, for an agent that sends none of its own.
const EFFORTS: Record<string, string> = {
  default: "The level the model picks for itself.",
  low: "Answers fastest and thinks least. For a small, clear change.",
  medium: "Thinks a little before it acts. For everyday work.",
  high: "Thinks longer and checks more. For a change across several files.",
  xhigh: "Thinks much longer. Slow, for a hard problem.",
  max: "Thinks as long as it can. The slowest, and the most of your plan.",
};
// A choice's value that means plan first: Claude's and Codex's "plan", and
// GitHub Copilot's, which ends in "#plan".
const PLAN = /(^|#)plan$/;
// A panel is as wide as the usage one and scrolls inside the room it has.
const PANEL_CLASS =
  "flex max-h-(--reka-popover-content-available-height) w-90 flex-col overflow-y-auto";
// Where the list of commands puts each: the agent's own, the user's, a plugin.
const YOURS = "Yours";

const agent = useAgentStore();
const commandBus = useEventBus(COMMAND_BUS);
const editor = useEditorStore();
const toast = useToast();
const settings = useSettingsStore();
const toolView = useToolViewStore();
const workspace = useWorkspaceStore();
const box = useTemplateRef("box");
const { data: agentFiles } = useQuery(() => ({ ...agentFilesQuery, enabled: workspace.isOpen() }));
// The files the session's agent follows, its own in the home folder only once made.
const followed = computed(() =>
  (agentFiles.value ?? []).filter((file) => file.states?.[session.agent.id] && !file.place.missing),
);
// The user's own mods that joined the workspace after the session's agent started, whose files it misses.
const joined = computed(() =>
  session.id ? workspace.listOwnMods().filter((mod) => !session.folders.includes(mod.dir)) : [],
);
// The line over what the session's agent follows shows once the agent runs, unless the user turned it off.
const isFollowingShown = computed(
  () =>
    settings.isOn("agents.following") &&
    (session.state === "idle" || session.state === "running") &&
    (followed.value.length > 0 || joined.value.length > 0),
);
// The prompt box's text is the session's, so it outlives the box.
const text = computed({ get: () => session.draft, set: (draft) => agent.setDraft(session, draft) });
const pickedChips = shallowRef<Chip[]>([]);
const images = shallowRef<Image[]>([]);
const picking = shallowRef(false);
const pickingCommand = shallowRef(false);
// Which list the tray of what runs shows, "" while it is closed.
const tray = shallowRef<"" | "checklist" | "subagents" | "background">("");
const term = shallowRef("");
// What the list of commands is searched for, which also names what New makes.
const commandTerm = shallowRef("");
const search = refDebounced(term, 150);
const { data: places } = useQuery(() => ({
  ...fileSearchQuery({ query: search.value, limit: 30 }),
  enabled: picking.value,
}));
const { data: definitions } = useQuery(() => ({
  ...symbolsQuery({ query: search.value, localization: false, limit: 30 }),
  enabled: picking.value && !!search.value,
}));
const now = useTimestamp({ scheduler: (tick) => useIntervalFn(tick, 1000) });
// The prompt box's card takes a file dragged from the explorer and an image
// pasted from the clipboard.
const card = (): HTMLElement | undefined => box.value?.$el as HTMLElement | undefined;
useEventListener(card, "keydown", recall);
useEventListener(card, "dragover", (event: DragEvent) => {
  if (event.dataTransfer?.types.includes(FILE_DRAG)) event.preventDefault();
});
useEventListener(card, "drop", (event: DragEvent) => void dropFile(event));
useEventListener(card, "paste", (event: ClipboardEvent) => void pasteImages(event));
const frame = computed(() => (narrow ? FRAMES.narrow : FRAMES.wide));
const busy = computed(() => session.state === "running");
const waiting = computed(() => agent.isWaiting(session));
const empty = computed(() => session.state === "idle" && !session.parts.length);
// The request to start on a plan, which the prompt box holds: the agent's
// own choices to start, and its own to go on planning.
const planRequest = computed(() =>
  session.parts.find((part) => part.kind === "permission" && !!part.plan),
);
const options = computed(() =>
  planRequest.value?.kind === "permission" ? planRequest.value.options : [],
);
const approvals = computed(() => options.value.filter((option) => option.kind.startsWith("allow")));
const refusals = computed(() => options.value.filter((option) => !option.kind.startsWith("allow")));
const otherApprovals = computed<DropdownMenuItem[]>(() =>
  approvals.value
    .slice(1)
    .map((option) => ({ label: option.name, onSelect: () => answer(option.id) })),
);
// While a turn runs, the box says what a message does: an agent that steers
// takes it into the turn, and for any other it waits in the queue.
const placeholder = computed(() => {
  const { name, steers } = session.agent;
  if (planRequest.value) return `Or tell ${name} what to change`;
  if (busy.value)
    return steers
      ? `Tell ${name} something while it works`
      : "Queue a message for when this turn ends";

  return session.commands.length
    ? `Ask ${name}, type @ to add a file or / for a command`
    : `Ask ${name}, or type @ to add a file`;
});
// How long the running turn has run, "" while none runs.
const duration = computed(() =>
  session.startedAt ? describeDuration(now.value - session.startedAt) : "",
);
// The chips of the next prompt: the page's own, then the ones picked.
const chips = computed(() => [
  ...(toolView.promptChip ? [{ chip: toolView.promptChip, isPage: true }] : []),
  ...pickedChips.value.map((chip) => ({ chip, isPage: false })),
]);
// What @ finds: the workspace's files, and its definitions by title or key,
// each attached as its file at its lines.
const fileGroups = computed(() => [
  {
    id: "files",
    label: "Files",
    items: (places.value ?? []).map((place) => ({
      label: place.relativePath,
      onSelect: () => pick(toChip(place)),
    })),
  },
  {
    id: "definitions",
    label: "Definitions",
    ignoreFilter: true,
    items: (definitions.value ?? []).map(({ name, title, database, label, site }) => ({
      label: title || name,
      suffix: `${name} · ${label || database} · ${site.place.relativePath}:${site.line}`,
      onSelect: () =>
        pick(toChip(site.place, name, site.line, site.range.endLineNumber || site.line)),
    })),
  },
]);
// What the agent offers the session: its commands, its skills where it sends
// them apart, and its subagents, which Claude lists as the choices of its
// Agent setting. Then what PMT can make of each for the agent, under the name
// typed in the box.
const commands = computed(() => {
  const own = `${session.agent.name}'s own`;
  // A plugin's command is named plugin:command, and Claude ends the line of
  // one installed for the user's account with "(user)".
  const rows = session.commands.map((command) => {
    const plugin = command.name.includes(":") ? (command.name.split(":")[0] ?? "") : "";
    const source = plugin || (/\(user\)\s*$/.test(command.description) ? YOURS : own);

    return {
      label: `/${command.name}`,
      suffix: command.description,
      source,
      isPlugin: !!plugin,
      onSelect: () => setText(`/${command.name} `),
    };
  });
  const sourceGroups = groupBy(rows, (row) => row.source);
  // With nothing typed, a plugin is one row, which lists its commands.
  const plugins = Object.entries(
    groupBy(
      rows.filter((row) => row.isPlugin),
      (row) => row.source,
    ),
  ).map(([plugin, pluginRows]) => ({
    label: plugin,
    suffix: plural(pluginRows.length, "command"),
    source: plugin,
    onSelect: () => (commandTerm.value = `${plugin}:`),
  }));
  const subagents = (subagentOption.value ? listChoices(subagentOption.value) : [])
    .filter((choice) => choice.value !== "default")
    .map((choice) => ({
      label: choice.name,
      suffix: choice.description ?? "",
      source: "Subagents",
      onSelect: () => setText(`Use the ${choice.name} subagent to `),
    }));
  const isIdentifier = IDENTIFIER.test(commandTerm.value);
  const name = isIdentifier ? commandTerm.value : "type its name above";
  const layers = [
    { origin: ORIGIN_AGENT_FOLDER, name: "this workspace" },
    ...workspace.listOwnMods().map((mod) => ({ origin: mod.id, name: mod.descriptor.name })),
  ];
  const newRows = (session.agent.skeletons ?? []).flatMap((skeleton) =>
    (skeleton.inMods ? layers : layers.slice(0, 1)).map((layer) => ({
      label: `New ${skeleton.label} in ${layer.name}: ${name}`,
      icon: "i-lucide-plus",
      disabled: !isIdentifier,
      onSelect: () => void createFile(skeleton, commandTerm.value, layer.origin),
    })),
  );

  return [
    { id: "own", label: own, items: sourceGroups[own] ?? [] },
    { id: "yours", label: YOURS, items: sourceGroups[YOURS] ?? [] },
    {
      id: "plugins",
      label: "Plugins",
      items: commandTerm.value ? rows.filter((row) => row.isPlugin) : plugins,
    },
    { id: "subagents", label: "Subagents", items: subagents },
    { id: "new", label: "New", ignoreFilter: true, items: newRows },
  ].filter((group) => group.items.length);
});
// The row of the list the keys or the pointer are on, read whole under it.
const highlight = shallowRef<{ label: string; suffix?: string; source?: string }>();

const selects = computed(() =>
  session.options.filter((option): option is SelectOption => option.type === "select"),
);
// The setting whose choices are the agent's subagents, which is no setting
// of the session's own: the list of commands shows them.
const subagentOption = computed(() =>
  selects.value.find((option) => option.configId === SUBAGENTS),
);
// The mode the session had before Plan was turned on, to go back to.
const lastMode = shallowRef("");
// The category of the picker whose panel is open, "" while none is.
const openPicker = shallowRef("");
// Plan as its own switch: the setting that holds it, the value that turns it
// on and the one that turns it off. Where Plan is one of the agent's modes,
// it goes back to the mode the session had before; where it is a setting of
// its own, to its other choice. It is undefined for an agent with no plan
// mode.
const plan = computed(() => {
  const option = selects.value.find((row) =>
    listChoices(row).some((choice) => PLAN.test(choice.value)),
  );
  if (!option) return undefined;

  const others = listChoices(option).filter((choice) => !PLAN.test(choice.value));
  const planValue = listChoices(option).find((choice) => PLAN.test(choice.value))?.value ?? "";
  const previousValue =
    (others.find((choice) => choice.value === lastMode.value) ?? others[0])?.value ?? "";

  return { option, planValue, previousValue, isOn: option.currentValue === planValue };
});
watch(
  () => plan.value?.option.currentValue,
  (value) => {
    if (typeof value === "string" && !PLAN.test(value)) lastMode.value = value;
  },
  { immediate: true },
);
// The box's pickers, one for each kind of setting that has a picker. A kind
// the agent has no setting of keeps its picker, off. While Plan is on, the
// picker of the setting that holds it shows the choice the session goes back
// to.
const pickers = computed(() =>
  CATEGORIES.map((category) => {
    const option = selects.value.find((row) => row.category === category);
    const panel = PANELS[category] ?? { name: category, title: "", description: "" };
    const holdsPlan = !!option && plan.value?.option.configId === option.configId;
    const currentValue =
      holdsPlan && plan.value?.isOn ? plan.value.previousValue : option?.currentValue;
    const quick = option
      ? agent.resolveKeptChoices(session.agent.id, true)[option.configId]
      : undefined;

    return {
      category,
      name: panel.name,
      option,
      title: panel.title.replace("{agent}", session.agent.name),
      description: panel.description.replace("{agent}", session.agent.name),
      label:
        (option && listChoices(option).find((choice) => choice.value === currentValue)?.name) ||
        panel.name,
      isPlanned: holdsPlan && !!plan.value?.isOn,
      hiddenChoices: holdsPlan && plan.value ? [plan.value.planValue] : [],
      badges:
        typeof quick === "string" && CHOICE_CATEGORIES.includes(category)
          ? { [quick]: "Quick" }
          : {},
    };
  }),
);
// The agent's settings that have no picker and are not the one Plan's switch
// sets: a switch each where the setting is on or off, else a list.
const others = computed(() =>
  session.options.filter(
    (option) =>
      !pickers.value.some((picker) => picker.option?.configId === option.configId) &&
      option.configId !== plan.value?.option.configId,
  ),
);
const switches = computed(() => [
  {
    key: "follow",
    name: "Follow the files the agent opens",
    description: "The editor shows each file as the agent reads or changes it.",
    isOn: agent.follow,
    isBypass: false,
    set: (isOn: boolean) => (agent.follow = isOn),
  },
  ...others.value.filter(isSwitch).map((option) => ({
    key: option.configId,
    name: option.name,
    description: option.description ?? "",
    isOn: option.currentValue === true || option.currentValue === "on",
    isBypass: isBypassMode(session.agent, option, "on"),
    set: (isOn: boolean) =>
      void agent.configure(
        session,
        option.configId,
        option.type === "boolean" ? isOn : isOn ? "on" : "off",
      ),
  })),
]);
// The model a new session starts on and the one a quick session uses, by
// name, for the model's panel. Each is "" until the user has chosen one.
const keptModels = computed(() => {
  const model = selects.value.find((option) => option.category === "model");
  const find = (isQuick: boolean): string => {
    const keptChoice = model && agent.resolveKeptChoices(session.agent.id, isQuick)[model.configId];

    return (model && listChoices(model).find((choice) => choice.value === keptChoice)?.name) || "";
  };

  return { chat: find(false), quick: find(true) };
});

// Typing @ picks a file, and typing / in an empty box picks a command.
watch(text, (next, previous) => {
  if (next.length !== previous.length + 1) return;
  if (next.endsWith("@")) {
    text.value = next.slice(0, -1);
    picking.value = true;
  } else if (next === "/" && session.commands.length) {
    text.value = "";
    pickingCommand.value = true;
  }
});

watch(
  [() => agent.isPromptWanted, () => session.state, box],
  ([isWanted, state, field]) => {
    if (!isWanted || !field || (state !== "idle" && state !== "running")) return;
    field.textareaRef?.focus();
    agent.isPromptWanted = false;
  },
  { immediate: true, flush: "post" },
);

/**
 * send empties the prompt box and sends its text with the chips picked.
 * While a turn runs, the store steers the agent with it or queues it.
 *
 * Words sent while the agent asks to start on its plan say what to change in
 * it. The request is refused first, and the words follow once that turn has
 * ended, or after five seconds if it goes on: Claude ends a turn with an
 * error if a prompt reaches it while the refusal is still being taken.
 */
async function send(): Promise<void> {
  const prompt = text.value.trim();
  if (!prompt || (session.state !== "idle" && session.state !== "running")) return;
  const [promptChips, promptImages] = [pickedChips.value, images.value];
  text.value = "";
  pickedChips.value = [];
  images.value = [];
  if (planRequest.value) {
    answer(refusals.value[0]?.id ?? null);
    await until(() => session.state).not.toBe("running", { timeout: 5000 });
  }

  await agent.prompt(session, prompt, promptChips, promptImages);
}

/**
 * answer answers the request to start on a plan with one of the agent's
 * options, or cancels it for null.
 */
function answer(optionId: string | null): void {
  if (planRequest.value) agent.reply(session, planRequest.value.id, optionId);
}

/**
 * toChip returns a file as a chip: the whole file under its path in its
 * root, or the given lines of it under the given label.
 */
function toChip(
  place: Place,
  label = place.relativePath || place.name,
  startLine = 0,
  endLine = 0,
): Chip {
  return { label, path: place.path, startLine, endLine, text: "" };
}

/** dropFile adds a file dragged from the explorer to the next prompt. */
async function dropFile(event: DragEvent): Promise<void> {
  const path = event.dataTransfer?.getData(FILE_DRAG);
  if (!path) return;
  event.preventDefault();
  const place = await loadQuery(placeQuery(path));
  if (place) pick(toChip(place));
}

/**
 * pasteImages adds the images on the clipboard to the next prompt. For an
 * agent that takes no images it adds none and says so.
 */
async function pasteImages(event: ClipboardEvent): Promise<void> {
  const files = [...(event.clipboardData?.files ?? [])].filter((file) =>
    file.type.startsWith("image/"),
  );
  if (!files.length) return;
  event.preventDefault();
  if (!session.takesImages) {
    toast.add({ title: `${session.agent.name} takes no images in a prompt` });

    return;
  }

  const newImages = await Promise.all(
    files.map(async (file): Promise<Image> => {
      const base64 = new Uint8Array(await file.arrayBuffer()).toBase64();

      return { type: "image", mimeType: file.type, data: base64 };
    }),
  );
  images.value = [...images.value, ...newImages];
}

/** pick adds a chip to the next prompt, once. */
function pick(chip: Chip): void {
  const isPicked = pickedChips.value.some(
    (other) => other.path === chip.path && other.startLine === chip.startLine,
  );
  if (!isPicked) pickedChips.value = [...pickedChips.value, chip];
  picking.value = false;
  term.value = "";
}

/** removeChip takes a chip off the next prompt. */
function removeChip(chip: Chip, isPage: boolean): void {
  if (isPage) toolView.chipLeftOut = true;
  else pickedChips.value = pickedChips.value.filter((other) => other !== chip);
}

/**
 * stop stops the running turn when Esc is pressed in the prompt box. The key
 * then does nothing more, so the view over the whole window stays open.
 */
function stop(event: Event): void {
  if (!busy.value) return;
  event.preventDefault();
  agent.cancel(session);
}

/**
 * recall puts the session's last prompt back in the prompt box when the Up
 * key is pressed in an empty box.
 */
function recall(event: KeyboardEvent): void {
  const last = session.parts.findLast((part) => part.kind === "user");
  if (event.key !== "ArrowUp" || text.value || last?.kind !== "user") return;
  event.preventDefault();
  text.value = splitChips(last.text).text;
}

/** setText puts a text in the prompt box and closes the list of commands. */
function setText(draft: string): void {
  text.value = draft;
  pickingCommand.value = false;
}

/** describeFollowed returns the folded line over the files the session's agent follows. */
function describeFollowed(): string {
  const files = followed.value.filter((file) => !file.place.isDir).length;
  const skills = followed.value.flatMap((file) => file.skills ?? []).length;
  const phrases = [plural(files, "instruction file"), skills ? plural(skills, "skill") : ""];

  return `${session.agent.name} follows ${phrases.filter(Boolean).join(" and ")}`;
}

/** lookupChip returns the chip of what the session's agent does with a file. */
function lookupChip(file: File) {
  return FILE_STATES[file.states?.[session.agent.id] ?? FileState.StateUnseen];
}

/** createFile makes a skill, a command or a subagent in the folder of an origin, and opens it in the editor. */
async function createFile(skeleton: Skeleton, name: string, origin: string): Promise<void> {
  pickingCommand.value = false;
  try {
    editor.show(await createAgentFile(skeleton, name, origin));
  } catch (error) {
    reportError(error, "agent");
  }
}

/** focusBox puts the caret back in the prompt box when the command list closes. */
function focusBox(event: Event): void {
  event.preventDefault();
  box.value?.textareaRef?.focus();
}

/**
 * setHighlight keeps the row of the list of commands that the keys or the
 * pointer are on. The list hands out a new object for the same row each time
 * it is drawn, so a row with the label already kept changes nothing.
 */
function setHighlight(row: typeof highlight.value): void {
  if (row?.label !== highlight.value?.label) highlight.value = row;
}

/**
 * isSwitch reports whether one of the agent's settings is on or off: a
 * switch of the protocol's, or a list whose two choices are "on" and "off".
 */
function isSwitch(option: SessionConfigOption): boolean {
  const values = listChoices(option).map((choice) => choice.value);

  return (
    option.type === "boolean" ||
    (values.length === 2 && values.includes("on") && values.includes("off"))
  );
}

/**
 * describeSource returns what the list of commands says of where a row comes
 * from: the user's own account, a plugin, or nothing for the agent's own.
 */
function describeSource(source = ""): string {
  if (source === YOURS)
    return `Installed for your user account, so every session of ${session.agent.name} has it.`;
  if (source === "Subagents") return `One of ${session.agent.name}'s subagents.`;

  return !source || source.endsWith("'s own") ? "" : `From the plugin ${source}.`;
}
</script>

<template>
  <AgentPlan :session="session" />
  <UChatPalette :ui="frame">
    <div class="flex flex-col" :class="frame.column">
      <UCollapsible
        v-if="isFollowingShown"
        class="mb-3 rounded-md border border-default bg-muted text-12"
      >
        <template #default="{ open }">
          <button
            type="button"
            class="flex w-full items-center gap-1.5 px-2.5 py-1.5 text-toned hover:text-highlighted"
          >
            <UIcon name="i-lucide-sparkles" class="size-3.5 shrink-0 text-dimmed" />
            <span class="grow truncate text-start">{{ describeFollowed() }}</span>
            <UIcon
              :name="open ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
              class="size-3.5 text-dimmed"
            />
          </button>
        </template>
        <template #content>
          <div class="flex flex-col gap-0.5 px-2.5 pb-2">
            <button
              v-for="file in followed"
              :key="file.place.path"
              type="button"
              class="flex items-center gap-2 text-start hover:underline"
              @click="file.place.isDir ? ShowFolder(file.place.path) : editor.show(file.place)"
            >
              <span class="font-mono">{{ file.place.relativePath || file.place.name }}</span>
              <span class="min-w-0 grow truncate text-dimmed">
                {{
                  file.place.origin ? workspace.originName(file.place.origin) : "Your home folder"
                }}
              </span>
              <UBadge
                :label="lookupChip(file).label"
                :color="lookupChip(file).color"
                variant="subtle"
                size="sm"
              />
            </button>
            <div
              v-if="joined.length"
              class="mt-1 flex items-center gap-2 rounded-md bg-warning/10 px-2 py-1"
            >
              <span class="grow">
                {{ list(joined.map((mod) => mod.descriptor.name)) }} joined the workspace after this
                session started. A new session reads its files.
              </span>
              <UButton label="New session" size="xs" @click="agent.start(session.agent.id)" />
            </div>
            <div class="mt-1 flex items-center gap-2 text-11 text-dimmed">
              <span class="min-w-0 grow truncate"
                >Started in {{ workspace.active()?.agentFolder }}</span
              >
              <UButton
                label="Edit in Settings"
                variant="link"
                size="xs"
                @click="commandBus.emit('settings.open', ORIGIN_AGENT_FOLDER)"
              />
            </div>
          </div>
        </template>
      </UCollapsible>
      <div v-if="session.state === 'starting'" class="flex items-center gap-2 text-12 text-dimmed">
        <UIcon name="i-lucide-loader-circle" class="size-4 animate-spin" />{{ session.agent.name }}
        is starting…
      </div>
      <div v-else-if="session.state === 'sign-in'" class="flex max-w-180 flex-col gap-2.5">
        <span class="text-13 font-medium">Sign in to {{ session.agent.name }}</span>
        <span class="text-12 text-toned">
          {{ session.agent.name }} signs in to its own account, and PMT never sees it. A sign-in in
          PMT's Terminal comes back here once it is done.
        </span>
        <AgentSignIn
          :methods="session.methods"
          @choose="(method) => agent.signIn(session, method)"
          @done="agent.restart(session)"
        />
      </div>
      <div v-else-if="session.state === 'ended'" class="flex max-w-180 flex-col gap-2.5">
        <span class="text-13 font-medium">The session ended</span>
        <span v-if="session.error" class="text-12 whitespace-pre-wrap text-error">{{
          session.error
        }}</span>
        <UButton
          label="Start it again"
          icon="i-lucide-refresh-cw"
          class="self-start"
          @click="agent.restart(session)"
        />
      </div>
      <div v-else-if="empty" class="flex flex-col gap-2">
        <span class="text-12 text-dimmed"
          >Ask {{ session.agent.name }} anything, or start with a task.</span
        >
        <UButton
          v-for="toolPrompt in toolView.toolPrompts"
          :key="toolPrompt.name"
          :label="toolPrompt.title"
          icon="i-lucide-sparkles"
          variant="outline"
          class="self-start"
          @click="agent.prompt(session, toolPrompt.text, [])"
        />
      </div>

      <AgentTranscript
        v-if="session.parts.length"
        :session="session"
        :thread="session"
        @subagents="tray = 'subagents'"
      />
    </div>

    <template #prompt>
      <div>
        <AgentWork v-model:open-tab="tray" :session="session" />
        <UChatPrompt
          ref="box"
          v-model="text"
          :placeholder="placeholder"
          :disabled="session.state !== 'idle' && session.state !== 'running'"
          variant="subtle"
          :rows="2"
          :maxrows="12"
          :class="[PROMPT_CARD, { 'ring-primary': planRequest }]"
          :ui="{ footer: 'flex-wrap', header: 'flex-col items-stretch' }"
          @submit="send"
          @close="stop"
        >
          <template #header>
            <!-- The plan's own text is never here: the pinned row opens it. -->
            <div v-if="planRequest" class="flex flex-col gap-2 border-b border-default pb-2">
              <span class="flex items-center gap-2 text-13 font-medium">
                <UIcon name="i-lucide-file-text" class="size-3.5 shrink-0 text-primary" />
                {{ session.agent.name }} finished its plan. Start on it?
              </span>
              <div class="flex flex-wrap items-center gap-1.5">
                <UFieldGroup v-if="approvals[0]" size="sm">
                  <UButton :label="approvals[0].name" @click="answer(approvals[0].id)" />
                  <UDropdownMenu
                    v-if="otherApprovals.length"
                    :items="otherApprovals"
                    :content="{ align: 'start', side: 'top' }"
                  >
                    <UButton
                      icon="i-lucide-chevron-up"
                      square
                      :aria-label="`${session.agent.name}'s other choices`"
                    />
                  </UDropdownMenu>
                </UFieldGroup>
                <UButton
                  v-for="option in refusals"
                  :key="option.id"
                  :label="option.name"
                  variant="ghost"
                  color="neutral"
                  size="sm"
                  @click="answer(option.id)"
                />
              </div>
            </div>
            <div v-if="session.queue.length" class="flex flex-col gap-1">
              <div
                v-for="prompt in session.queue"
                :key="prompt.id"
                class="flex h-6.5 items-center gap-1.5 rounded-sm bg-elevated ps-2 pe-1 text-12"
              >
                <UIcon name="i-lucide-clock" class="size-3 shrink-0 text-dimmed" />
                <span class="shrink-0 text-dimmed">Queued</span>
                <span class="min-w-0 grow truncate" :title="prompt.text">{{ prompt.text }}</span>
                <UButton
                  :label="busy ? 'Stop and send' : 'Send'"
                  variant="ghost"
                  size="xs"
                  @click="agent.sendNow(session, prompt.id)"
                />
                <UButton
                  icon="i-lucide-x"
                  color="error"
                  variant="ghost"
                  size="xs"
                  square
                  aria-label="Remove"
                  @click="agent.unqueue(session, prompt.id)"
                />
              </div>
            </div>
            <div v-if="chips.length || images.length" class="flex flex-wrap gap-1.5">
              <span
                v-for="{ chip, isPage } in chips"
                :key="`${isPage}${chip.path}${chip.startLine}`"
                class="flex h-5.5 items-center gap-1.5 rounded-sm bg-accented ps-1.75 pe-1 text-11"
              >
                <UIcon
                  :name="chip.path ? 'i-lucide-file' : 'i-lucide-scan-text'"
                  class="size-3 text-dimmed"
                />
                <span :class="chip.path && 'font-mono'">{{ chip.label }}</span>
                <span v-if="chip.startLine" class="text-dimmed">
                  {{
                    chip.endLine > chip.startLine
                      ? `${chip.startLine}–${chip.endLine}`
                      : chip.startLine
                  }}
                </span>
                <UButton
                  icon="i-lucide-x"
                  variant="ghost"
                  size="xs"
                  square
                  aria-label="Leave it out"
                  @click="removeChip(chip, isPage)"
                />
              </span>
              <span
                v-for="image in images"
                :key="image.data"
                class="flex h-5.5 items-center gap-1.5 rounded-sm bg-accented ps-1 pe-1 text-11"
              >
                <img
                  :src="`data:${image.mimeType};base64,${image.data}`"
                  alt="A pasted image"
                  class="size-4 rounded-xs object-cover"
                />
                Image
                <UButton
                  icon="i-lucide-x"
                  variant="ghost"
                  size="xs"
                  square
                  aria-label="Leave it out"
                  @click="images = images.filter((other) => other !== image)"
                />
              </span>
            </div>
          </template>
          <template #footer>
            <UPopover v-model:open="picking" :content="{ align: 'start', side: 'top' }">
              <UTooltip text="Add a file (@)">
                <UButton
                  icon="i-lucide-at-sign"
                  variant="ghost"
                  size="sm"
                  square
                  aria-label="Add a file"
                />
              </UTooltip>
              <template #content>
                <UCommandPalette
                  v-model:search-term="term"
                  :groups="fileGroups"
                  placeholder="Find a file or a definition of the workspace"
                  class="h-72 w-96"
                />
              </template>
            </UPopover>
            <UPopover
              v-if="commands.length"
              v-model:open="pickingCommand"
              :content="{ align: 'start', side: 'top', onCloseAutoFocus: focusBox }"
            >
              <UTooltip text="Commands, skills and subagents (/)">
                <UButton
                  icon="i-lucide-square-slash"
                  variant="ghost"
                  size="sm"
                  square
                  aria-label="Commands, skills and subagents"
                />
              </UTooltip>
              <template #content>
                <!-- The palette would list only the first 12 commands. The
                     row the keys are on is read whole under the list. -->
                <UCommandPalette
                  v-model:search-term="commandTerm"
                  :groups="commands"
                  :fuse="{ resultLimit: session.commands.length + 50 }"
                  placeholder="Find a command, a skill or a subagent, or name a new one"
                  class="h-96 w-112"
                  @highlight="(payload) => setHighlight(payload?.value as typeof highlight)"
                >
                  <!-- The slot is always there: one that came and went
                       would draw the list again and move its highlight. -->
                  <template #footer>
                    <div
                      v-if="highlight?.suffix"
                      class="flex max-h-36 flex-col gap-1 overflow-y-auto bg-muted px-3 py-2.5"
                    >
                      <span class="font-mono text-12 font-medium">{{ highlight.label }}</span>
                      <p class="text-12 leading-4.5 text-toned">{{ highlight.suffix }}</p>
                      <p v-if="describeSource(highlight.source)" class="text-11 text-dimmed">
                        {{ describeSource(highlight.source) }}
                      </p>
                    </div>
                  </template>
                </UCommandPalette>
              </template>
            </UPopover>
            <template v-for="picker in pickers" :key="picker.category">
              <!-- A setting the agent lacks keeps its picker, off. -->
              <UTooltip
                v-if="!picker.option"
                :text="`${session.agent.name} has no ${picker.name.toLowerCase()} setting`"
              >
                <UButton :label="picker.name" variant="ghost" color="neutral" size="sm" disabled />
              </UTooltip>
              <UPopover
                v-else
                :open="openPicker === picker.category"
                :content="{ align: 'start', side: 'top' }"
                @update:open="(isOpen) => (openPicker = isOpen ? picker.category : '')"
              >
                <UButton
                  :label="picker.label"
                  trailing-icon="i-lucide-chevron-down"
                  variant="ghost"
                  color="neutral"
                  size="sm"
                  :disabled="picker.isPlanned"
                  :aria-label="picker.option.name"
                  :ui="{ trailingIcon: 'text-dimmed' }"
                />
                <template #content>
                  <div :class="PANEL_CLASS">
                    <AgentSetting
                      :session="session"
                      :option="picker.option"
                      :title="picker.title"
                      :description="picker.description"
                      :hidden-choices="picker.hiddenChoices"
                      :descriptions="EFFORTS"
                      :badges="picker.badges"
                      @chosen="openPicker = ''"
                    >
                      <div
                        v-if="picker.category === 'model'"
                        class="flex flex-col items-start gap-1.5 border-t border-default px-3 py-2.5"
                      >
                        <span class="text-13 font-semibold">This session</span>
                        <p v-if="session.usage?.cost" class="text-12 text-toned tabular-nums">
                          {{ describeCost(session.usage.cost) }} at API prices so far
                        </p>
                        <p
                          v-if="keptModels.chat || keptModels.quick"
                          class="text-11 leading-4 text-dimmed"
                        >
                          <template v-if="keptModels.chat"
                            >New sessions start on {{ keptModels.chat }}.
                          </template>
                          <template v-if="keptModels.quick">
                            Quick sessions, the inline ask and a drafted commit message use
                            {{ keptModels.quick }}.
                          </template>
                        </p>
                        <UButton
                          label="Change in Settings"
                          variant="outline"
                          color="neutral"
                          size="xs"
                          @click="commandBus.emit('settings.open', 'agents')"
                        />
                      </div>
                      <p
                        v-else-if="picker.category === 'mode' && session.agent.bypasses?.length"
                        class="border-t border-default px-3 py-2.5 text-11 leading-4 text-dimmed"
                      >
                        A red choice lets {{ session.agent.name }} work without asking PMT. It asks
                        you first and lasts for this session only.
                      </p>
                    </AgentSetting>
                  </div>
                </template>
              </UPopover>
            </template>
            <!-- Plan is its own switch, whichever setting the agent keeps
                 it in. An agent with no plan mode keeps the switch, off. -->
            <UTooltip v-if="!plan" :text="`${session.agent.name} has no plan mode`">
              <USwitch label="Plan" size="xs" disabled />
            </UTooltip>
            <USwitch
              v-else
              :model-value="plan.isOn"
              label="Plan"
              size="xs"
              @update:model-value="
                (isOn) =>
                  plan &&
                  agent.configure(
                    session,
                    plan.option.configId,
                    isOn ? plan.planValue : plan.previousValue,
                    false,
                  )
              "
            />
            <UPopover :content="{ align: 'start', side: 'top' }">
              <UButton
                icon="i-lucide-sliders-horizontal"
                variant="ghost"
                size="sm"
                square
                aria-label="More settings"
              />
              <template #content>
                <div :class="PANEL_CLASS">
                  <label
                    v-for="row in switches"
                    :key="row.key"
                    class="flex items-center gap-3 border-b border-default px-3 py-2.5"
                  >
                    <span class="flex min-w-0 grow flex-col gap-0.5">
                      <span class="text-13 font-semibold" :class="row.isBypass && 'text-error'">{{
                        row.name
                      }}</span>
                      <span v-if="row.description" class="text-12 leading-4.5 text-toned">{{
                        row.description
                      }}</span>
                    </span>
                    <USwitch
                      :model-value="row.isOn"
                      size="sm"
                      :aria-label="row.name"
                      @update:model-value="row.set"
                    />
                  </label>
                  <AgentSetting
                    v-for="option in others.filter((row) => !isSwitch(row))"
                    :key="option.configId"
                    :session="session"
                    :option="option"
                  />
                </div>
              </template>
            </UPopover>
            <AgentUsage :session="session" />
            <span class="grow" />
            <span v-if="waiting" class="text-11 text-dimmed">Waiting for you</span>
            <span
              v-else-if="busy"
              class="text-11 text-dimmed tabular-nums"
              :aria-label="`${session.agent.name} has worked for ${duration}`"
              >{{ duration }}</span
            >
            <UButton
              v-if="busy"
              label="Stop"
              icon="i-lucide-square"
              color="error"
              variant="soft"
              size="sm"
              @click="agent.cancel(session)"
            />
            <UTooltip
              v-if="!busy || text.trim()"
              :text="busy && !session.agent.steers ? 'Queue it for when this turn ends' : 'Send'"
            >
              <UChatPromptSubmit
                :disabled="(session.state !== 'idle' && !busy) || !text.trim()"
                size="sm"
                square
              />
            </UTooltip>
          </template>
        </UChatPrompt>
      </div>
    </template>
  </UChatPalette>
</template>
