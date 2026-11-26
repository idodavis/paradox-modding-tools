<!-- The detail pane: what a node is, says and does, what the rest of the game makes of it, and its script. -->
<script setup lang="ts">
import { computed, shallowRef, watch } from "vue";
import { useQuery } from "@pinia/colada";
import { createReusableTemplate } from "@vueuse/core";

import { Type } from "@internal/lang/models";
import { Markup } from "@internal/loc/models";
import {
  Tone,
  type Amount,
  type Condition,
  type Edge,
  type Fact,
  type Line,
  type Node,
  type Version,
} from "@services/almanac/models";
import type { Site } from "@services/lsp/models";
import { compare } from "../../app/commands";
import { copyText } from "../../lib/feedback";
import { describeCount, plural, toSentence } from "../../lib/format";
import { detailQuery, fileUrl, PICTURE_SIDES } from "../../queries";
import { useEditorStore } from "../../stores/editor";
import { useWorkspaceStore } from "../../stores/workspace";
import OriginChip from "../../ui/OriginChip.vue";
import ScriptSnippet from "../../ui/ScriptSnippet.vue";
import SourceLink from "../../ui/SourceLink.vue";
import { colorOf, GOODS } from "./AlmanacNode.vue";
import ConditionList from "./ConditionList.vue";
import NodePicture, { labelOf, tintOf } from "./NodePicture.vue";

const {
  id = "",
  group = undefined,
  isSelection = false,
  isRoot = false,
  drawn = undefined,
  subject = undefined,
  facts = [],
  audience = "",
} = defineProps<{
  /** The id of the node shown, "" for none. */
  id?: string;
  /** The group selected on the canvas, whose members the pane lists first. */
  group?: Node;
  /** Whether the pane shows the canvas's selection, in gold, and not its subject. */
  isSelection?: boolean;
  /** Whether the node is the one the canvas is about, so the canvas already draws part of it. */
  isRoot?: boolean;
  /** A subject building's line as the canvas draws it, with what its picked production methods come to. */
  drawn?: Line | null;
  /** The canvas's subject, and what the canvas says the selection does to it, as "produces 10–60". */
  subject?: Node;
  facts?: Fact[];
  /** Whom an EU5 advance is for, "" for every country and for any other node. */
  audience?: string;
}>();
const emit = defineEmits<{
  /** A node was selected. */
  select: [id: string];
  /** A node was asked for as the subject. */
  ask: [id: string];
  close: [];
}>();

/** A Tied is a link with the node at its other end, and how many links of one node it stands for. */
type Tied = { node?: Node; edge: Edge; count: number };
/** A Kind is the definitions of one kind among those a section lists. */
type Kind = { what: string; family?: string; nodes: Node[] };
/** What a row of a tie says at its end: the link's amount, how the firing is made, or what the node is. */
type Ending = "amount" | "firing" | "what";

const OVERVIEW = "overview";
const REFERENCES = "references";
const SCRIPT = "script";
/** The most rows and the most pills a list shows before "Show all". */
const MOST_ROWS = 6;
const MOST_PILLS = 6;
/** The most lines a trigger shows before "Show the whole trigger". The cut's height in the styles holds as many. */
const MOST_LINES = 8;
const LETTERS = "ABCDEFGHIJKL";
const TONES: Record<string, string> = { [Tone.ToneGain]: "text-(--green)", [Tone.ToneLoss]: "text-(--red)" };
const STRONG = "font-semibold text-highlighted";
const MADE = "font-semibold text-(--blue)";
/** ROLES holds what a link of each relation is called: at the end it runs from, then at the end it runs to. */
const ROLES: Record<string, [own: string, other: string]> = {
  part: ["Part of", "Holds"],
  era: ["Era", "In it"],
  level: ["Replaced by", "Replaces"],
  requires: ["Needs", "Leads to"],
  unlock: ["Unlocks", "Unlocked by"],
  input: ["Takes", "Taken by"],
  output: ["Makes", "Made by"],
  boost: ["Boosts", "Boosted by"],
  gives: ["Gives when its need is met", "Given by"],
  employment: ["Employs", "Employed by"],
  resource: ["Found in", "Found here"],
  access: ["Needs access to", "Access needed by"],
};
/** The relations no link row makes: who names the node, what its own script names, and who sets a modifier on it. */
const NAMED = "checks";
const NAMES = "names";
const MODIFIES = "modifies";
/** What a good's canvas draws of it, with the color of each one's amounts. Its own pane leaves them out. */
const GOOD_TIES: [label: string, tone: string][] = [
  ["Made by", MADE],
  ["Boosted by", "font-semibold text-(--purple)"],
  ["Given by", "font-semibold text-(--purple)"],
  ["Taken by", STRONG],
];
/** The ties About says in pills, for a production method and for a building selected on another canvas. */
const ABOUT_TIES = {
  method: ["Unlocked by", "Needs access to", "Unlocks", "Part of"],
  building: ["Unlocked by", "Replaced by"],
};
const SECTION = "border-t border-default px-4 pt-3 pb-3.5 first:border-t-0";
const PAIRS = "grid grid-cols-[minmax(0,17rem)_auto] justify-start gap-x-5 leading-6";
const FACTS = "grid grid-cols-[9.5rem_minmax(0,1fr)] gap-x-3 text-12 leading-5.5";
/** The colors of a section's icon: what a node does, what it says, when it happens, and what it is tied to. */
const DOES = "text-(--green)";
const SAYS = "text-(--blue)";
const WHEN = "text-(--orange)";
const TIES = "text-(--purple)";
/** SECTIONS holds every section of the pane, the same for each game: its title, its icon and the icon's color. */
const SECTIONS = {
  group: { title: "", icon: "i-lucide-box", color: TIES },
  firedBy: { title: "Fires when", icon: "i-lucide-timer", color: WHEN },
  texts: { title: "The player reads", icon: "i-lucide-text", color: SAYS },
  gives: { title: "Gives", icon: "i-lucide-circle-plus", color: DOES },
  flows: { title: "Makes and takes", icon: "i-lucide-factory", color: DOES },
  options: { title: "Options", icon: "i-lucide-list-checks", color: SAYS },
  trigger: { title: "Only when", icon: "i-lucide-list-checks", color: WHEN },
  fires: { title: "Fires", icon: "i-lucide-arrow-right-to-line", color: TIES },
  makers: { title: "Made by", icon: "i-lucide-factory", color: DOES },
  takers: { title: "Taken by", icon: "i-lucide-package", color: TIES },
  members: { title: "In it", icon: "i-lucide-box", color: TIES },
  methods: { title: "Production methods", icon: "i-lucide-factory", color: DOES },
  takes: { title: "Takes", icon: "i-lucide-package", color: TIES },
  unlocks: { title: "Unlocks", icon: "i-lucide-lock-open", color: TIES },
  tree: { title: "In the tree", icon: "i-lucide-git-fork", color: TIES },
  about: { title: "About", icon: "i-lucide-info", color: "text-dimmed" },
  conditional: { title: "Gives under a condition", icon: "i-lucide-circle-plus", color: DOES },
  rule: { title: "The game rule it reads", icon: "i-lucide-sliders-horizontal", color: "text-dimmed" },
  copy: { title: "It replaces the game's", icon: "i-lucide-copy", color: "text-dimmed" },
  modified: { title: "Modified by", icon: "i-lucide-sliders-horizontal", color: DOES },
  named: { title: "Referenced by", icon: "i-lucide-box", color: TIES },
  names: { title: "Names in its script", icon: "i-lucide-box", color: TIES },
  others: { title: "Also tied to", icon: "i-lucide-box", color: TIES },
};
/** CANVAS is the button that makes a node the canvas's subject. */
const CANVAS = { icon: "i-lucide-locate-fixed", label: "Open its canvas" };

const [DefineHead, Head] = createReusableTemplate<{
  section: keyof typeof SECTIONS;
  /** The title, where it is not the section's own. */
  title?: string;
  count?: string | number;
}>();
const [DefineRows, Rows] = createReusableTemplate<{
  name: string;
  rows: Tied[];
  most?: number;
  tone?: string;
  ending?: Ending;
}>();
const [DefineRow, Row] = createReusableTemplate<{
  /** The node the row is for. A row with none shows the given name. */
  shown?: Node;
  name?: string;
  ending?: string;
  tone?: string;
  site?: Site;
}>();
const [DefineMore, More] = createReusableTemplate<{ name: string; label: string }>();
const [DefinePill, Pill] = createReusableTemplate<{ shown: Node }>();
const [DefineSorts, Sorts] = createReusableTemplate<{ name: string; kinds: Kind[] }>();
const [DefineSays, Says] = createReusableTemplate<{ text: Version }>();
const [DefineGoods, Goods] = createReusableTemplate<{ amounts?: Amount[] | null; tone: string }>();

const editor = useEditorStore();
const workspace = useWorkspaceStore();
const { data: detail, error } = useQuery(() => ({ ...detailQuery(id), enabled: workspace.isOpen() && !!id }));
const tab = shallowRef(OVERVIEW);
const opened = shallowRef(new Set<string>());
/** What the pane has shown on this canvas, each as the selection that shows it, "" for the subject. */
const trail = shallowRef<string[]>([]);
const place = shallowRef(-1);
watch(
  () => group?.id ?? (isRoot ? "" : id),
  (shown) => {
    tab.value = OVERVIEW;
    opened.value = new Set();
    if (trail.value[place.value] === shown) return;
    trail.value = [...trail.value.slice(0, place.value + 1), shown];
    place.value = trail.value.length - 1;
  },
  { immediate: true },
);

const node = computed(() => (id ? detail.value?.node : undefined));
/** Which pane the node takes: whatever fires, a good, a building, a production method, a technology, or any other. */
const view = computed(() => {
  const shown = node.value;
  if (!shown) return "";
  if (shown.display) return "event";
  if (GOODS.includes(shown.type)) return "good";
  if (shown.type === Type.TypeBuilding) return "building";
  if (shown.type === Type.TypeProductionMethod) return "method";
  return shown.type === Type.TypeTechnology ? "technology" : "other";
});
const painting = computed(() => node.value?.painting || (node.value?.display && node.value.picture) || "");
const titles = computed(() => (detail.value?.sections ?? []).find((section) => section.key === "title")?.texts ?? []);
const texts = computed(() =>
  (detail.value?.sections ?? []).filter((section) => section.key !== "title").flatMap((section) => section.texts ?? []),
);

/** The node's links by what each is to it, but those the rest of the game makes: they are References' own. */
const ties = computed(() => {
  const byLabel = new Map<string, Tied[]>();
  for (const edge of detail.value?.links ?? []) {
    const role = ROLES[edge.relation ?? ""];
    if (!role) continue;
    const label = role[edge.from === id ? 0 : 1];
    byLabel.set(label, [...(byLabel.get(label) ?? []), { node: findOther(edge), edge, count: 1 }]);
  }
  return byLabel;
});
/** The definitions whose script names the node, and those its own script names, each by what it is. */
const named = computed(() => sortKinds(NAMED));
const names = computed(() => sortKinds(NAMES));
/** The modifiers built on the node's name or on what it is part of, its own first, each with every place that sets it. */
const modified = computed(() =>
  [...Map.groupBy(pickLinks(MODIFIES), (edge) => edge.title ?? "")]
    .map(([name, edges]) => ({
      name,
      places: edges.map((edge) => ({ node: findOther(edge), edge, count: 1 })),
      via: edges[0]?.via?.[0] ?? "",
      spread: describeSpread(edges),
    }))
    .sort((a, b) => Number(!!a.via) - Number(!!b.via) || b.places.length - a.places.length),
);
/** The ties of a good no section draws, each as a kind: what it is part of, and what needs access to it. */
const others = computed<Kind[]>(() =>
  view.value === "good"
    ? [...ties.value]
        .filter(([label]) => label !== "Found in" && !GOOD_TIES.some(([drawn]) => drawn === label))
        .map(([label, tied]) => ({
          what: label,
          family: tied[0]?.node?.family,
          nodes: tied.flatMap((other) => other.node ?? []),
        }))
    : [],
);
const referenceCount = computed(
  () =>
    modified.value.length +
    [...named.value, ...names.value, ...others.value].reduce((sum, kind) => sum + kind.nodes.length, 0),
);
/** The subject's Overview holds its references too, since its canvas draws the rest of it. */
const tabs = computed(() => [
  { label: "Overview", value: OVERVIEW },
  ...(isRoot ? [] : [{ label: "References", value: REFERENCES, badge: referenceCount.value || undefined }]),
  {
    label: "Script",
    value: SCRIPT,
    badge: detail.value?.source ? plural(detail.value.source.split("\n").length, "line") : undefined,
  },
]);

/** Whether the trigger is longer than the pane shows of it and has not been opened. */
const isTriggerCut = computed(() => !opened.value.has("trigger") && countLines(node.value?.trigger) > MOST_LINES);
const fires = computed(() => node.value?.fires ?? []);
const firedBy = computed(() => merge(detail.value?.firedBy ?? [], "from"));
const options = computed(() =>
  (detail.value?.options ?? []).map((option, position) => ({
    letter: LETTERS[position] ?? "",
    texts: option.texts ?? [],
    when: option.when ?? [],
    fires: merge(
      fires.value.filter((edge) => isUnder(edge, option.line)),
      "to",
    ),
  })),
);
/** What the node fires outside its options. */
const alsoFires = computed(() =>
  merge(
    fires.value.filter((edge) => !(detail.value?.options ?? []).some((option) => isUnder(edge, option.line))),
    "to",
  ),
);

const line = computed(() => drawn ?? node.value?.line);
const methodCount = computed(() =>
  (line.value?.groups ?? []).reduce((sum, methods) => sum + (methods.methods?.length ?? 0), 0),
);
const costs = computed(() =>
  (line.value?.bands ?? []).filter((band) => band.title === "Costs").flatMap((band) => band.rows ?? []),
);
/** What a building's production methods come to, as three columns: the picked ones of a subject, else the first. */
const totals = computed(() => {
  const { takes, makes, employs } = line.value?.totals ?? {};
  const columns = [
    { label: "Takes", amounts: takes ?? [], tone: STRONG },
    { label: "Makes", amounts: makes ?? [], tone: MADE },
    { label: "Employs", amounts: employs ?? [], tone: STRONG },
  ];
  return columns.some((column) => column.amounts.length) ? columns : [];
});
/** What a building gives under a condition, by the condition, the one with the most effects first. */
const conditional = computed(() =>
  view.value === "building"
    ? [...Map.groupBy(detail.value?.gives ?? [], (fact) => fact.when ?? "")].sort((a, b) => b[1].length - a[1].length)
    : [],
);
/** What any other node gives, under what each fact applies to. */
const gives = computed(() =>
  view.value === "building" ? [] : [...Map.groupBy(detail.value?.gives ?? [], (fact) => fact.where ?? "")],
);
/** The members of a group or an era, for a node that is neither a good nor anything else with a pane of its own. */
const members = computed(() =>
  view.value === "other" ? (ties.value.get("Holds") ?? ties.value.get("In it") ?? []) : [],
);

function findOther(edge: Edge): Node | undefined {
  return detail.value?.linked?.[edge.from === id ? edge.to : edge.from];
}

function pickLinks(relation: string): Edge[] {
  return (detail.value?.links ?? []).filter((edge) => String(edge.relation) === relation);
}

/** sortKinds returns the nodes at the other end of the links of one relation, by what each is, the most first. */
function sortKinds(relation: string): Kind[] {
  const nodes = pickLinks(relation).flatMap((edge) => findOther(edge) ?? []);
  return [...Map.groupBy(nodes, (other) => other.what)]
    .map(([what, alike]) => ({ what, family: alike[0]?.family, nodes: alike }))
    .sort((a, b) => b.nodes.length - a.nodes.length);
}

/** merge returns the firings as one for each node at the given end, with how many firings it stands for. */
function merge(edges: Edge[], end: "from" | "to"): Tied[] {
  const byId = new Map<string, Tied>();
  for (const edge of edges) {
    const merged = byId.get(edge[end]);
    if (merged) merged.count++;
    else byId.set(edge[end], { node: detail.value?.linked?.[edge[end]], edge, count: 1 });
  }
  return [...byId.values()];
}

function isUnder(edge: Edge, optionLine: number): boolean {
  return (edge.steps ?? []).some((step) => step.block === "option" && step.line === optionLine);
}

/** describeEnding returns what a row of a tie says at its end. */
function describeEnding(tied: Tied, ending: Ending): string | undefined {
  if (ending === "amount") return tied.edge.amount;
  if (ending === "what") return tied.node?.what;
  const block = tied.edge.steps?.at(-1)?.conditions?.[0];
  return [
    tied.count > 1 && `${describeCount(tied.count)} times`,
    [block?.text, block?.value].filter(Boolean).join(" "),
    tied.edge.delay && `after ${tied.edge.delay}`,
    tied.edge.via?.length && `through ${tied.edge.via.join(", ")}`,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** describeSpread returns the least and the most a modifier is set to, as the game writes them. */
function describeSpread(edges: Edge[]): string {
  const amounts = edges
    .flatMap((edge) => edge.amount ?? [])
    .map((amount) => ({ amount, number: Number.parseFloat(amount.replace("−", "-").replace(/[%,]/g, "")) }))
    .filter(({ number }) => !Number.isNaN(number))
    .sort((a, b) => a.number - b.number);
  const [least, most] = [amounts[0]?.amount ?? "", amounts.at(-1)?.amount ?? ""];
  return least === most ? least : `${least} to ${most}`;
}

/** cut returns the first of a list, or all of it once it is opened or one over the most. */
function cut<T>(name: string, rows: readonly T[], most: number): readonly T[] {
  return opened.value.has(name) || rows.length <= most + 1 ? rows : rows.slice(0, most);
}

function open(name: string): void {
  opened.value = new Set([...opened.value, name]);
}

/** countLines returns how many lines a list of conditions takes, each with those under it. */
function countLines(conditions: Condition[] | null | undefined): number {
  return (conditions ?? []).reduce((sum, condition) => sum + 1 + countLines(condition.conditions), 0);
}

/** step shows what the pane showed before, for -1, or after, for 1. */
function step(steps: number): void {
  place.value += steps;
  emit("select", trail.value[place.value] ?? "");
}

function show(site: Site): void {
  editor.show(site.place, { lineNumber: site.line, column: 1 });
}

/** showText opens a text's line in its localization file, or the line that names a key with no text. */
function showText(version: Version): void {
  if (version.message.place.path) show(version.message);
  else if (node.value) editor.show(node.value.site.place, { lineNumber: version.line, column: 1 });
}
</script>

<template>
  <aside class="@container flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-muted">
    <DefineHead v-slot="{ section, title, count }">
      <h3 class="mb-1.5 flex items-center gap-2 text-12 leading-4.5 font-semibold">
        <UIcon :name="SECTIONS[section].icon" class="size-3.5" :class="SECTIONS[section].color" />
        {{ title ?? SECTIONS[section].title }}
        <small v-if="count" class="font-normal text-dimmed tabular-nums">{{ count }}</small>
      </h3>
    </DefineHead>
    <DefineMore v-slot="{ name, label }">
      <UButton
        :label="label"
        trailing-icon="i-lucide-chevron-right"
        variant="link"
        color="neutral"
        size="xs"
        class="p-0 pt-1"
        @click="open(name)"
      />
    </DefineMore>
    <DefineRow v-slot="{ shown, name, ending, tone, site }">
      <div
        class="group -mx-1.5 flex min-h-7 cursor-pointer items-center gap-2 rounded-sm px-1.5 py-0.5 hover:bg-elevated"
        @click="shown && emit('select', shown.id)"
      >
        <NodePicture v-if="shown" :node="shown" class="size-5" />
        <span class="min-w-0 flex-1 truncate" :class="!shown?.title && 'font-mono text-12'">
          {{ shown ? labelOf(shown) : name }}
        </span>
        <span class="max-w-[45%] truncate text-11.5" :class="tone ?? 'text-dimmed'" :title="ending">{{ ending }}</span>
        <UTooltip v-if="shown?.canvas" :text="CANVAS.label">
          <UButton
            :icon="CANVAS.icon"
            color="neutral"
            variant="ghost"
            size="xs"
            square
            :aria-label="CANVAS.label"
            class="text-dimmed hover:text-highlighted"
            @click.stop="emit('ask', shown.id)"
          />
        </UTooltip>
        <UButton
          v-else-if="site?.place.path"
          icon="i-lucide-external-link"
          color="neutral"
          variant="ghost"
          size="xs"
          square
          aria-label="Open it in the IDE"
          class="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
          @click.stop="show(site)"
        />
      </div>
    </DefineRow>
    <DefineRows v-slot="{ name, rows, most = MOST_ROWS, tone, ending = 'amount' }">
      <Row
        v-for="tied in cut(name, rows, most)"
        :key="tied.edge.from + tied.edge.to"
        :shown="tied.node"
        :name="tied.edge.from === id ? tied.edge.to : tied.edge.from"
        :ending="describeEnding(tied, ending)"
        :tone="tone ?? (tied.edge.tone ? `font-semibold ${TONES[tied.edge.tone]}` : undefined)"
        :site="tied.edge.site"
      />
      <More
        v-if="cut(name, rows, most).length < rows.length"
        :name="name"
        :label="`Show all ${describeCount(rows.length)}`"
      />
    </DefineRows>
    <DefinePill v-slot="{ shown }">
      <span class="inline-flex h-6 max-w-full items-stretch overflow-hidden rounded-chip bg-elevated text-12 leading-4">
        <button
          type="button"
          class="inline-flex min-w-0 cursor-pointer items-center gap-1.5 ps-1 pe-2 hover:bg-accented"
          :title="shown.name"
          @click="emit('select', shown.id)"
        >
          <NodePicture :node="shown" class="size-4" />
          <span class="truncate">{{ labelOf(shown) }}</span>
        </button>
        <button
          v-if="shown.canvas"
          type="button"
          class="grid w-5.5 shrink-0 cursor-pointer place-items-center text-dimmed hover:bg-accented hover:text-highlighted"
          :title="CANVAS.label"
          :aria-label="CANVAS.label"
          @click="emit('ask', shown.id)"
        >
          <UIcon :name="CANVAS.icon" class="size-3" />
        </button>
      </span>
    </DefinePill>
    <DefineSorts v-slot="{ name, kinds }">
      <div v-for="kind in kinds" :key="kind.what" class="kind grid grid-cols-[11rem_minmax(0,1fr)] gap-x-3 py-1.5">
        <span
          class="flex min-w-0 items-baseline gap-1.5 text-12 leading-6 font-medium text-toned"
          :style="{ color: tintOf(kind.family) }"
        >
          <span class="truncate" :title="toSentence(kind.what)">{{ toSentence(kind.what) }}</span>
          <small class="font-normal text-dimmed tabular-nums">{{ describeCount(kind.nodes.length) }}</small>
        </span>
        <div class="flex flex-wrap gap-1.5">
          <Pill v-for="other in cut(name + kind.what, kind.nodes, MOST_PILLS)" :key="other.id" :shown="other" />
          <UButton
            v-if="cut(name + kind.what, kind.nodes, MOST_PILLS).length < kind.nodes.length"
            :label="`+${describeCount(kind.nodes.length - MOST_PILLS)}`"
            color="neutral"
            variant="soft"
            size="xs"
            @click="open(name + kind.what)"
          />
        </div>
      </div>
    </DefineSorts>
    <DefineSays v-slot="{ text }">
      <template v-for="(segment, position) in text.segments ?? []" :key="position">
        <br v-if="segment.markup === Markup.MarkupBreak" />
        <code v-else-if="segment.markup === Markup.MarkupKey" class="font-mono text-12 text-(--syn-macro)">{{
          segment.text
        }}</code>
        <template v-else-if="segment.markup === Markup.MarkupText">{{ segment.text }}</template>
        <UTooltip v-else-if="segment.markup === Markup.MarkupCall">
          <span class="fill rounded-t-sm bg-accented px-1 text-[0.94em] whitespace-nowrap text-(--syn-call)">{{
            segment.meaning || "…"
          }}</span>
          <template #content>
            <code class="font-mono text-12 text-(--syn-call)">[{{ segment.text }}]</code>
          </template>
        </UTooltip>
      </template>
    </DefineSays>
    <DefineGoods v-slot="{ amounts, tone }">
      <span v-if="amounts?.length" class="flex min-w-0 flex-wrap gap-x-2 gap-y-0.5">
        <span
          v-for="amount in amounts"
          :key="amount.good.id"
          class="inline-flex items-center gap-1 whitespace-nowrap"
          :title="labelOf(amount.good)"
        >
          <NodePicture :node="amount.good" class="size-4" />
          <b :class="/^[-−]/.test(amount.text) ? 'font-semibold text-(--red)' : tone">{{ amount.text }}</b>
        </span>
      </span>
      <span v-else class="text-dimmed">–</span>
    </DefineGoods>

    <UAlert v-if="error" color="error" variant="subtle" :description="error.message" class="m-3" />
    <p v-else-if="!id && !group" class="grid flex-1 place-items-center px-6 text-center text-13 text-dimmed">
      Pick something on the left to see what it is, what it says and what it links to.
    </p>
    <template v-else>
      <header v-if="detail && node" class="relative shrink-0">
        <div
          class="band bg-cover bg-[center_28%]"
          :class="painting ? 'h-33' : 'h-16'"
          :style="painting ? { backgroundImage: `url('${fileUrl(painting, PICTURE_SIDES.painting)}')` } : undefined"
        />
        <div class="relative -mt-14.5 flex flex-col items-start gap-3.5 px-4 pb-2.5 @xs:flex-row @xs:items-end">
          <span
            class="grid size-21 shrink-0 place-items-center overflow-hidden rounded-[0.875rem] border-2 bg-default shadow-lg"
            :class="isSelection ? 'border-primary' : 'border-secondary'"
          >
            <NodePicture
              :node="node"
              :side="PICTURE_SIDES.picture"
              :class="node.display && node.picture ? 'size-full' : 'size-16'"
            />
          </span>
          <div class="min-w-0 flex-1">
            <h2 class="line-clamp-2 text-20 leading-6.5 font-semibold wrap-anywhere text-highlighted">
              <Says v-if="titles[0]" :text="titles[0]" />
              <template v-else-if="node.title">{{ node.title }}</template>
              <span v-else class="font-mono text-15">{{ node.name }}</span>
            </h2>
            <p class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-12 leading-4.5 text-dimmed">
              <UBadge
                :label="isSelection ? 'Selected' : 'Subject'"
                :color="isSelection ? 'primary' : 'secondary'"
                variant="subtle"
                size="sm"
              />
              <UBadge v-if="node.display === 'hidden'" label="Hidden" variant="subtle" size="sm" />
              <UBadge v-if="node.hardcoded" label="The game fires it" variant="subtle" size="sm" />
              <UBadge v-if="audience" :label="`For ${audience}`" variant="subtle" size="sm" />
              {{ node.summary }}
            </p>
          </div>
        </div>
        <div class="flex min-h-6.5 flex-wrap items-center gap-x-2.5 gap-y-1 px-4">
          <span v-if="node.title" class="font-mono text-12 break-all text-toned">{{ node.name }}</span>
          <UButton
            icon="i-lucide-copy"
            color="neutral"
            variant="ghost"
            size="xs"
            square
            aria-label="Copy the name"
            @click="copyText(node.name, 'The name')"
          />
          <SourceLink :place="node.site.place" :line="node.site.line" short plain />
          <OriginChip :origin="node.origin" />
        </div>
        <div class="mt-1.5 flex items-end gap-2 border-b border-default px-4">
          <UTabs
            :model-value="tab"
            :items="tabs"
            :content="false"
            variant="link"
            size="sm"
            :ui="{ list: 'border-0' }"
            @update:model-value="tab = String($event)"
          />
          <span class="grow" />
          <UTooltip v-if="!isRoot && node.canvas" :text="CANVAS.label">
            <UButton
              :icon="CANVAS.icon"
              color="neutral"
              variant="outline"
              size="xs"
              square
              :aria-label="CANVAS.label"
              class="mb-1.5 shrink-0"
              @click="emit('ask', node.id)"
            />
          </UTooltip>
          <UTooltip text="Open in IDE">
            <UButton
              icon="i-lucide-external-link"
              color="neutral"
              variant="outline"
              size="xs"
              square
              aria-label="Open in IDE"
              class="mb-1.5 shrink-0"
              @click="show(node.site)"
            />
          </UTooltip>
        </div>
      </header>
      <UFieldGroup size="xs" class="absolute end-10 top-2">
        <UButton
          icon="i-lucide-arrow-left"
          color="neutral"
          variant="soft"
          square
          aria-label="Back to what the pane showed before"
          :disabled="place <= 0"
          @click="step(-1)"
        />
        <UButton
          icon="i-lucide-arrow-right"
          color="neutral"
          variant="soft"
          square
          aria-label="Forward to what the pane showed after"
          :disabled="place >= trail.length - 1"
          @click="step(1)"
        />
      </UFieldGroup>
      <UButton
        icon="i-lucide-x"
        color="neutral"
        variant="soft"
        size="xs"
        square
        aria-label="Close the detail"
        class="absolute end-2 top-2"
        @click="emit('close')"
      />

      <div class="min-h-0 flex-1 overflow-auto text-13 leading-5">
        <section v-if="group?.members?.length && tab === OVERVIEW" :class="SECTION">
          <Head section="group" :title="labelOf(group)" :count="describeCount(group.members.length)" />
          <Row
            v-for="member in group.members"
            :key="member.id"
            :shown="member"
            :ending="member.facts?.map((fact) => `${fact.label} ${fact.text}`).join(', ')"
            :tone="member.facts?.[0] && `font-semibold ${colorOf(member.facts[0]) || 'text-highlighted'}`"
          />
        </section>

        <template v-if="detail && node && tab === OVERVIEW">
          <template v-if="subject && !isRoot">
            <p
              v-for="fact in facts"
              :key="`${fact.label}|${fact.text}`"
              class="flex flex-wrap items-center gap-x-1.5 border-b border-default px-4 py-2.5"
            >
              <template v-if="view !== 'good'">{{ toSentence(fact.label) }}</template>
              <b v-if="view !== 'good'" class="tabular-nums" :class="colorOf(fact)">{{ fact.text }}</b>
              <NodePicture :node="subject" class="size-4.5" />
              <b class="font-semibold text-highlighted">{{ labelOf(subject) }}</b>
              <template v-if="view === 'good'">{{ fact.label }}</template>
              <b v-if="view === 'good'" class="tabular-nums" :class="colorOf(fact)">{{ fact.text }}</b>
              <small v-if="fact.when" class="text-11.5 text-dimmed">{{ fact.when }}</small>
            </p>
          </template>
          <p v-if="node.comment" class="border-b border-default px-4 py-2.5 text-12 text-dimmed">
            # {{ node.comment }}
          </p>
          <section v-if="view === 'event' && (firedBy.length || node.type === Type.TypeEvent)" :class="SECTION">
            <Head section="firedBy" :count="firedBy.length || undefined" />
            <Rows name="firedBy" :rows="firedBy" ending="firing" />
            <p v-if="!firedBy.length" class="text-12 leading-4.5 text-dimmed">
              Nothing fires it. An event runs when an on_action, a decision, an interaction or another event fires it.
            </p>
          </section>
          <section v-if="texts.length || titles.length > 1" :class="SECTION">
            <Head section="texts" />
            <template v-for="(text, position) in cut('texts', texts, 0)" :key="text.key">
              <p class="whitespace-pre-line text-toned" :class="position > 0 && 'mt-2'">
                <Says :text="text" />
                <UTooltip :text="`Open ${text.key}`">
                  <UButton
                    icon="i-lucide-external-link"
                    color="neutral"
                    variant="ghost"
                    size="xs"
                    square
                    :aria-label="`Open ${text.key}`"
                    class="ms-1 -my-1 align-middle text-dimmed"
                    @click="showText(text)"
                  />
                </UTooltip>
              </p>
              <ConditionList
                v-if="text.when?.length && opened.has('texts')"
                :conditions="[{ text: 'when', joins: true, conditions: text.when, line: text.line }]"
              />
            </template>
            <More
              v-if="texts.length > 1 && !opened.has('texts')"
              name="texts"
              :label="`${plural(texts.length - 1, 'more text')}, by condition`"
            />
            <More
              v-if="titles.length > 1 && !opened.has('titles')"
              name="titles"
              :label="`${plural(titles.length - 1, 'more title')}, by condition`"
            />
            <template v-if="opened.has('titles')">
              <p v-for="title in titles.slice(1)" :key="title.key" class="mt-1 text-toned"><Says :text="title" /></p>
            </template>
          </section>
          <section v-if="totals.length" :class="SECTION">
            <Head
              section="flows"
              :title="isRoot ? 'With these methods' : undefined"
              :count="isRoot ? line?.totals?.jobs : 'with the first method of each group'"
            />
            <div class="grid gap-x-4 gap-y-1.5 @md:grid-cols-3">
              <div v-for="column in totals" :key="column.label">
                <p class="text-11.5 leading-4.5 text-dimmed">{{ column.label }}</p>
                <div
                  v-for="amount in column.amounts"
                  :key="amount.good.id"
                  class="flex min-h-6.5 flex-wrap items-center gap-x-2"
                  :title="labelOf(amount.good)"
                >
                  <NodePicture :node="amount.good" class="size-5" />
                  <span class="min-w-0 flex-1 truncate">{{ labelOf(amount.good) }}</span>
                  <b class="tabular-nums" :class="column.tone">{{ amount.text }}</b>
                  <small v-if="isRoot && amount.before" class="w-full ps-7 text-11 leading-3.5 text-dimmed">
                    {{ amount.before }}
                  </small>
                </div>
                <p v-if="!column.amounts.length" class="text-12 text-dimmed">nothing</p>
              </div>
            </div>
            <p class="mt-1.5 text-12 text-dimmed">
              {{ isRoot ? "For one level at full employment." : line?.totals?.jobs }}
            </p>
          </section>
          <section v-if="view !== 'building' && gives.length" :class="SECTION">
            <Head section="gives" />
            <template v-for="[where, given] in gives" :key="where">
              <p v-if="where" class="mt-2 mb-0.5 text-11.5 leading-4.5 text-dimmed">{{ where }}</p>
              <div :class="PAIRS">
                <template v-for="fact in given" :key="fact.label">
                  <span>{{ fact.label }}</span>
                  <b class="font-semibold tabular-nums" :class="TONES[fact.tone ?? '']">
                    <template v-if="fact.text && fact.text !== '…'">{{ fact.text }}</template>
                    <span v-else class="font-normal text-dimmed">yes</span>
                  </b>
                </template>
              </div>
            </template>
          </section>
          <section v-if="view === 'method'" :class="SECTION">
            <Head section="flows" />
            <div class="grid gap-x-4 gap-y-1.5 @md:grid-cols-3">
              <div v-for="label in ['Takes', 'Makes', 'Employs']" :key="label">
                <p class="text-11.5 leading-4.5 text-dimmed">{{ label }}</p>
                <Rows
                  :name="label"
                  :rows="ties.get(label) ?? []"
                  :most="99"
                  :tone="label === 'Makes' ? MADE : STRONG"
                />
                <p v-if="!ties.has(label)" class="text-12 text-dimmed">nothing</p>
              </div>
            </div>
          </section>

          <template v-if="view === 'event'">
            <section v-if="options.length" :class="SECTION">
              <Head section="options" :count="options.length" />
              <div
                v-for="option in options"
                :key="option.letter"
                class="grid grid-cols-[1.375rem_minmax(0,1fr)] gap-x-2.5 gap-y-0.5 border-t border-default py-1.5 first-of-type:border-t-0"
              >
                <span class="grid size-5.5 place-items-center rounded-chip bg-accented text-11 font-semibold">{{
                  option.letter
                }}</span>
                <p class="text-highlighted">
                  <Says v-if="option.texts[0]" :text="option.texts[0]" />
                  <span v-else class="text-dimmed">It has no name.</span>
                </p>
                <div
                  v-if="option.fires.length || option.texts.length > 1 || option.when.length"
                  class="col-start-2 flex flex-wrap items-center gap-1.5 text-12 text-dimmed"
                >
                  <template v-if="option.fires.length">
                    fires
                    <template v-for="tied in option.fires" :key="tied.edge.to">
                      <Pill v-if="tied.node" :shown="tied.node" />
                    </template>
                  </template>
                  <UBadge
                    v-if="option.texts.length > 1"
                    :label="`${option.texts.length} texts, by condition`"
                    variant="subtle"
                    size="sm"
                  />
                  <details v-if="option.when.length" class="w-full">
                    <summary class="cursor-pointer select-none">only when</summary>
                    <ConditionList :conditions="option.when" class="pt-1" />
                  </details>
                </div>
              </div>
            </section>
            <section v-if="node.trigger?.length" :class="SECTION">
              <Head section="trigger" />
              <div class="trigger" :class="isTriggerCut && 'cut'">
                <ConditionList :conditions="node.trigger" />
              </div>
              <More v-if="isTriggerCut" name="trigger" label="Show the whole trigger" />
            </section>
          </template>
          <section v-if="alsoFires.length" :class="SECTION">
            <Head
              section="fires"
              :title="options.length ? 'Also fires' : undefined"
              :count="
                fires.length > alsoFires.length
                  ? `${plural(alsoFires.length, 'thing')}, ${describeCount(fires.length)} firings`
                  : plural(alsoFires.length, 'thing')
              "
            />
            <Rows name="fires" :rows="alsoFires" ending="firing" />
          </section>

          <template v-if="(view === 'good' || view === 'other') && !isRoot">
            <template v-for="[label, tone] in GOOD_TIES" :key="label">
              <section v-if="ties.has(label)" :class="SECTION">
                <Head
                  :section="label === 'Taken by' ? 'takers' : 'makers'"
                  :title="label"
                  :count="ties.get(label)?.length"
                />
                <Rows :name="label" :rows="ties.get(label) ?? []" :tone="tone" />
              </section>
            </template>
          </template>
          <section v-if="members.length" :class="SECTION">
            <Head section="members" :count="members.length" />
            <Rows name="members" :rows="members" :most="MOST_ROWS + 2" ending="what" />
          </section>

          <template v-if="view === 'building' && !isRoot && line">
            <section v-if="methodCount" :class="SECTION">
              <Head section="methods" :count="plural(methodCount, 'method')" />
              <div class="methods text-11.5 leading-4.5 text-dimmed">
                <span /><span>Method</span><span>Takes</span><span>Makes</span><span>Employs</span>
              </div>
              <template v-for="methods in line.groups ?? []" :key="methods.group.id">
                <div
                  v-if="methods.group.id"
                  class="-mx-1.5 mt-2 flex h-6.5 items-center gap-2 rounded-sm bg-elevated px-1.5 text-12 font-semibold"
                >
                  <NodePicture :node="methods.group" class="size-4" />
                  {{ labelOf(methods.group) }}
                  <small class="font-normal text-dimmed">{{ plural(methods.methods?.length ?? 0, "method") }}</small>
                </div>
                <div class="grid auto-rows-fr">
                  <div
                    v-for="method in methods.methods ?? []"
                    :key="method.method.id"
                    class="methods method min-h-10.5 items-center py-1 text-12 leading-4.5 text-toned"
                  >
                    <NodePicture :node="method.method" class="size-5" />
                    <span class="min-w-0">
                      <span class="block text-highlighted">{{ labelOf(method.method) }}</span>
                      <span class="block text-11.5 leading-4 text-dimmed">
                        {{
                          method.unlocks?.length ? `needs ${method.unlocks.map(labelOf).join(", ")}` : "from the start"
                        }}
                      </span>
                    </span>
                    <Goods :amounts="method.takes" :tone="STRONG" />
                    <Goods :amounts="method.makes" :tone="MADE" />
                    <Goods :amounts="method.employs" :tone="STRONG" />
                  </div>
                </div>
              </template>
            </section>
            <template v-for="band in line.bands ?? []" :key="band.title">
              <section v-if="band.title !== 'Costs'" :class="SECTION">
                <Head section="gives" :title="band.title" :count="band.rows?.length" />
                <div :class="PAIRS">
                  <template v-for="given in band.rows" :key="`${given.subject?.id}|${given.label}`">
                    <span>{{ given.subject ? labelOf(given.subject) : given.label }}</span>
                    <b class="font-semibold tabular-nums" :class="TONES[given.tone ?? '']">{{ given.cells?.[0] }}</b>
                  </template>
                </div>
              </section>
            </template>
            <section v-if="ties.has('Takes')" :class="SECTION">
              <Head section="takes" :count="ties.get('Takes')?.length" />
              <Rows name="takes" :rows="ties.get('Takes') ?? []" :tone="STRONG" />
            </section>
          </template>

          <section v-if="view === 'technology' && ties.has('Unlocks')" :class="SECTION">
            <Head section="unlocks" :count="ties.get('Unlocks')?.length" />
            <Rows name="unlocks" :rows="ties.get('Unlocks') ?? []" ending="what" />
          </section>
          <section
            v-if="view === 'technology' && !isRoot && (ties.has('Needs') || ties.has('Leads to'))"
            :class="SECTION"
          >
            <Head section="tree" />
            <Sorts
              name="tree"
              :kinds="
                ['Needs', 'Leads to'].map((label) => ({
                  what: label,
                  nodes: (ties.get(label) ?? []).flatMap((tied) => tied.node ?? []),
                }))
              "
            />
          </section>

          <section
            v-if="detail.about?.length || (view === 'method' && ties.size) || (!isRoot && costs.length)"
            :class="SECTION"
          >
            <Head section="about" />
            <dl :class="FACTS">
              <template v-if="view === 'building' && !isRoot">
                <template v-for="cost in costs" :key="cost.label">
                  <dt class="text-dimmed">{{ cost.label }}</dt>
                  <dd class="font-semibold tabular-nums">{{ cost.cells?.[0] }}</dd>
                </template>
              </template>
              <template
                v-for="label in view === 'method'
                  ? ABOUT_TIES.method
                  : view === 'building' && !isRoot
                    ? ABOUT_TIES.building
                    : []"
                :key="label"
              >
                <template v-if="ties.has(label)">
                  <dt class="leading-6 text-dimmed">
                    {{ label === "Unlocked by" && view === "method" ? "Needs" : label }}
                  </dt>
                  <dd class="flex flex-wrap gap-1.5 py-0.5">
                    <template v-for="tied in ties.get(label)" :key="tied.edge.from + tied.edge.to">
                      <Pill v-if="tied.node" :shown="tied.node" />
                    </template>
                  </dd>
                </template>
              </template>
              <template v-for="fact in detail.about" :key="`${fact.label}|${fact.text}`">
                <dt class="text-dimmed">{{ toSentence(fact.label) }}</dt>
                <dd class="min-w-0 wrap-anywhere">
                  {{ fact.text }} <small v-if="fact.when" class="text-11.5 text-dimmed">{{ fact.when }}</small>
                </dd>
              </template>
            </dl>
          </section>

          <section v-if="conditional.length" :class="SECTION">
            <Head section="conditional" :count="plural(conditional.length, 'condition')" />
            <details v-for="[when, given] in cut('conditional', conditional, MOST_ROWS + 1)" :key="when" class="fold">
              <summary class="grid h-7.5 cursor-pointer grid-cols-[minmax(0,1fr)_auto] items-center gap-3 select-none">
                <span class="truncate" :title="when">{{ when || "Always" }}</span>
                <span class="text-11.5 text-dimmed">{{ plural(given.length, "effect") }}</span>
              </summary>
              <div
                v-for="fact in given"
                :key="`${fact.where}|${fact.label}`"
                class="grid min-h-6.5 grid-cols-[minmax(0,1fr)_auto_3.5rem] items-center gap-3 ps-4 text-12"
              >
                <span class="truncate">{{ fact.label }}</span>
                <span class="text-11.5 text-dimmed lowercase">{{ fact.where }}</span>
                <b class="text-end font-semibold tabular-nums" :class="TONES[fact.tone ?? '']">{{ fact.text }}</b>
              </div>
            </details>
            <More
              v-if="cut('conditional', conditional, MOST_ROWS + 1).length < conditional.length"
              name="conditional"
              :label="`Show all ${plural(conditional.length, 'condition')}`"
            />
          </section>

          <section v-for="rule in detail.rules" :key="rule.id" :class="SECTION">
            <Head section="rule" :count="rule.id" />
            <div v-for="option in rule.options" :key="option.key" class="flex items-baseline gap-2.5 py-0.5 text-11.5">
              <UBadge
                :label="option.text || option.key"
                :color="option.default ? 'success' : 'neutral'"
                variant="subtle"
                size="sm"
                class="min-w-18 shrink-0 justify-center"
              />
              <span class="min-w-0 flex-1 text-toned">{{ option.description }}</span>
              <span v-if="option.default" class="text-dimmed">default</span>
            </div>
          </section>
          <section v-if="detail.copy" :class="SECTION">
            <Head section="copy" />
            <div class="flex items-center gap-2">
              <SourceLink :place="detail.copy.site.place" :line="detail.copy.site.line" />
              <span class="grow" />
              <UButton
                label="Compare"
                icon="i-lucide-git-compare"
                variant="ghost"
                size="xs"
                @click="compare(detail.copy.site.place, node.site.place)"
              />
            </div>
          </section>
        </template>

        <template v-if="detail && node && (tab === REFERENCES || (isRoot && tab === OVERVIEW))">
          <section v-if="modified.length" :class="SECTION">
            <Head section="modified" :count="plural(modified.length, 'modifier')" />
            <details v-for="(modifier, position) in modified" :key="modifier.name" :open="position === 0" class="fold">
              <summary
                class="grid h-7.5 cursor-pointer grid-cols-[minmax(0,1fr)_auto_5.5rem] items-center gap-3 select-none"
              >
                <span class="truncate" :title="modifier.name">
                  {{ modifier.name }}
                  <small v-if="modifier.via" class="ms-1.5 text-11.5 text-dimmed">through {{ modifier.via }}</small>
                </span>
                <b class="font-semibold tabular-nums">{{ modifier.spread }}</b>
                <span class="text-end text-11.5 text-dimmed">{{ plural(modifier.places.length, "place") }}</span>
              </summary>
              <div class="ps-4 pb-1.5">
                <Rows :name="modifier.name" :rows="modifier.places" />
              </div>
            </details>
          </section>
          <section v-if="named.length" :class="SECTION">
            <Head section="named" />
            <Sorts name="named" :kinds="named" />
          </section>
          <section v-if="names.length" :class="SECTION">
            <Head section="names" />
            <Sorts name="names" :kinds="names" />
          </section>
          <section v-if="others.length" :class="SECTION">
            <Head section="others" />
            <Sorts name="others" :kinds="others" />
          </section>
          <p v-if="!referenceCount && tab === REFERENCES" class="px-4 py-3 text-12 text-dimmed">
            No modifier is built on its name, and no other script names it.
          </p>
        </template>

        <div v-if="detail && node && tab === SCRIPT" class="m-4 overflow-x-auto rounded-lg border border-default">
          <div class="flex h-8 items-center gap-2 border-b border-default bg-elevated px-2.5 text-12 whitespace-nowrap">
            <SourceLink :place="node.site.place" :line="node.site.line" />
            <span class="grow" />
            <UButton
              icon="i-lucide-copy"
              variant="ghost"
              size="xs"
              square
              aria-label="Copy the definition"
              @click="copyText(detail.source, 'The definition')"
            />
          </div>
          <ScriptSnippet
            :text="detail.source"
            :line="detail.sourceLine"
            :path="node.site.place.path"
            class="px-3 pb-1.5"
          />
        </div>
      </div>
    </template>
  </aside>
</template>

<style scoped>
aside {
  position: relative;
}
.band {
  position: relative;
  background-color: var(--bg-1);
  background-image: linear-gradient(120deg, color-mix(in srgb, var(--blue) 16%, var(--bg-1)), var(--bg-1) 70%);
}
.band::after {
  content: "";
  position: absolute;
  inset: 0;
  background: linear-gradient(transparent 20%, color-mix(in srgb, var(--bg-2) 82%, transparent) 78%, var(--bg-2));
}
.fill {
  border-bottom: 1px dashed var(--fg-3);
  cursor: help;
}
.kind + .kind,
.fold + .fold,
.method + .method {
  border-top: 1px solid var(--line-1);
}
.methods {
  display: grid;
  grid-template-columns: 1.25rem minmax(8rem, 2fr) minmax(0, 1fr) minmax(0, 1.2fr) minmax(0, 1.6fr);
  column-gap: 0.5rem;
}
/* A trigger shows its first eight lines until it is opened. */
.trigger.cut {
  max-height: 12rem;
  overflow: hidden;
  mask-image: linear-gradient(#000 70%, transparent);
}
</style>
