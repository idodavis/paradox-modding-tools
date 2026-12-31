<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { createReusableTemplate } from "@vueuse/core";
import { computed, shallowRef, watch } from "vue";

import { compare } from "@/app/commands";
import OriginChip from "@/components/OriginChip.vue";
import ScriptSnippet from "@/components/ScriptSnippet.vue";
import SourceLink from "@/components/SourceLink.vue";
import { copyText } from "@/lib/feedback";
import { fileUrl, PICTURE_SIDES } from "@/lib/file";
import { describeCount, describeError, plural, toSentence } from "@/lib/format";
import { detailQuery } from "@/queries/almanac";
import { useEditorStore } from "@/stores/editor";
import { useWorkspaceStore } from "@/stores/workspace";
import { Markup } from "@internal/engine/loc/models";
import {
  Tone,
  type BuildingRow,
  type BuildingTable,
  type Fact,
  type GoodAmount,
  type Node,
  type TextVariant,
  type Wire,
} from "@services/almanac/models";
import type { Site } from "@services/workspace/models";

import { colorOf, GOODS } from "./AlmanacNode.vue";
import { describeGate } from "./ConditionPhrase.vue";
import ConditionPill from "./ConditionPill.vue";
import DefinitionPill, { CANVAS } from "./DefinitionPill.vue";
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
  /** A subject building's table as the canvas draws it, with what its picked production methods come to. */
  drawn?: BuildingTable | null;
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

/** A Related is a wire with the node at its other end, and how many wires of one node it stands for. */
interface Related {
  node?: Node;
  wire: Wire;
  count: number;
}
/** A Kind is the definitions of one kind among those a section lists. */
interface Kind {
  what: string;
  family?: string;
  nodes: Node[];
}
/** What a row of a relation says at its end: the wire's amount, how the firing is made, or what the node is. */
type Ending = "amount" | "firing" | "what";

const OVERVIEW = "overview";
const REFERENCES = "references";
const SCRIPT = "script";
/** The most rows and the most pills a list shows before "Show all". */
const MOST_ROWS = 8;
const MOST_PILLS = 6;
const LETTERS = "ABCDEFGHIJKL";
const TONES: Record<string, string> = {
  [Tone.ToneGain]: "text-(--green-text)",
  [Tone.ToneLoss]: "text-(--red-text)",
};
const STRONG = "font-semibold text-highlighted";
const MADE = "font-semibold text-(--blue-text)";
/** ROLES holds what a wire of each relation is called: at the end it runs from, then at the end it runs to. */
const ROLES: Record<string, [own: string, other: string]> = {
  part: ["Part of", "Holds"],
  era: ["Era", "In it"],
  level: ["Replaced by", "Replaces"],
  requires: ["Requires", "Leads to"],
  unlock: ["Unlocks", "Unlocked by"],
  consumes: ["Consumes", "Consumed by"],
  produces: ["Produces", "Produced by"],
  boost: ["Boosts", "Boosted by"],
  gives: ["Gives", "Given by"],
  employment: ["Employs", "Employed by"],
  resource: ["Found in", "Found here"],
  access: ["Requires access to", "Access required by"],
};
/** The relations no row of the facts makes: who names the node, and what its own script names. */
const NAMED = "checks";
const NAMES = "names";
/** What a good's canvas draws of it, with the color of each one's amounts. Its own pane leaves them out. */
const GOOD_RELATIONS: [label: string, tone: string][] = [
  ["Produced by", MADE],
  ["Boosted by", "font-semibold text-(--purple-text)"],
  ["Given by", "font-semibold text-(--purple-text)"],
  ["Consumed by", STRONG],
];
/** The relations About says in pills, for a production method and for a building selected on another canvas. */
const ABOUT_RELATIONS = {
  method: ["Unlocked by", "Requires access to", "Unlocks", "Part of"],
  building: ["Unlocked by", "Replaced by"],
};
const SECTION = "border-t border-default px-4 pt-3 pb-3.5 first:border-t-0";
const PAIRS =
  "grid grid-cols-[minmax(0,17rem)_auto] justify-start gap-x-5 text-12 leading-6 text-toned";
const FACTS = "grid grid-cols-[9.5rem_minmax(0,1fr)] gap-x-3 text-12 leading-5.5";
/** The colors of a section's icon: what a node does, what it says, when it happens, and what it is tied to. */
const DOES = "text-(--green-text)";
const SAYS = "text-(--blue-text)";
const WHEN = "text-(--orange-text)";
const TIES = "text-(--purple-text)";
/** SECTIONS holds every section of the pane, the same for each game: its title, its icon and the icon's color. */
const SECTIONS = {
  group: { title: "", icon: "i-lucide-box", color: TIES },
  firedBy: { title: "Fires when", icon: "i-lucide-timer", color: WHEN },
  texts: { title: "The player reads", icon: "i-lucide-text", color: SAYS },
  gives: { title: "Gives", icon: "i-lucide-circle-plus", color: DOES },
  flows: { title: "Consumes and produces", icon: "i-lucide-factory", color: DOES },
  options: { title: "Options", icon: "i-lucide-list-checks", color: SAYS },
  trigger: { title: "Only when", icon: "i-lucide-list-checks", color: WHEN },
  fires: { title: "Fires", icon: "i-lucide-arrow-right-to-line", color: TIES },
  makers: { title: "Produced by", icon: "i-lucide-factory", color: DOES },
  takers: { title: "Consumed by", icon: "i-lucide-package", color: TIES },
  members: { title: "In it", icon: "i-lucide-box", color: TIES },
  methods: { title: "Production methods", icon: "i-lucide-factory", color: DOES },
  outputs: { title: "", icon: "i-lucide-factory", color: DOES },
  needs: { title: "Needs", icon: "i-lucide-package", color: TIES },
  unlocks: { title: "Unlocks", icon: "i-lucide-lock-open", color: TIES },
  tree: { title: "In the tree", icon: "i-lucide-git-fork", color: TIES },
  about: { title: "About", icon: "i-lucide-info", color: "text-dimmed" },
  rule: {
    title: "The game rule it reads",
    icon: "i-lucide-sliders-horizontal",
    color: "text-dimmed",
  },
  copy: { title: "It replaces the game's", icon: "i-lucide-copy", color: "text-dimmed" },
  modified: { title: "Modified by", icon: "i-lucide-sliders-horizontal", color: DOES },
  named: { title: "Referenced by", icon: "i-lucide-box", color: TIES },
  names: { title: "Refers to", icon: "i-lucide-box", color: TIES },
  others: { title: "Also tied to", icon: "i-lucide-box", color: TIES },
};
/**
 * What tells apart a title the pane repeats: the node's quiet line, as the buildings a production method group is in,
 * else its key, cut from its start since keys alike differ at their end.
 */
const REPEATED = {
  line: "min-w-0 max-w-1/2 truncate text-11 text-dimmed",
  key: "min-w-0 max-w-1/3 truncate font-mono text-11 text-dimmed [direction:rtl]",
};

const [DefineHead, Head] = createReusableTemplate<{
  section: keyof typeof SECTIONS;
  /** The title, where it is not the section's own. */
  title?: string;
  count?: string | number;
}>();
const [DefineRows, Rows] = createReusableTemplate<{
  name: string;
  rows: Related[];
  most?: number;
  tone?: string;
  ending?: Ending;
}>();
const [DefineRow, Row] = createReusableTemplate<{
  /** The node the row is for, and the name it shows, the node's own where none is given. */
  shown?: Node;
  name?: string;
  ending?: string;
  tone?: string;
  site?: Site;
}>();
const [DefineMore, More] = createReusableTemplate<{ name: string; label: string }>();
const [DefinePill, Pill] = createReusableTemplate<{ shown: Node }>();
const [DefineSorts, Sorts] = createReusableTemplate<{ name: string; kinds: Kind[] }>();
const [DefineSays, Says] = createReusableTemplate<{ text: TextVariant }>();
const [DefineText, Text] = createReusableTemplate<{ text: TextVariant }>();
const [DefineGoods, Goods] = createReusableTemplate<{
  amounts?: GoodAmount[] | null;
  tone: string;
}>();
const [DefinePlaces, Places] = createReusableTemplate<{
  places: [where: string, facts: Fact[]][];
}>();

const editor = useEditorStore();
const workspace = useWorkspaceStore();
const { data: detail, error } = useQuery(() => ({
  ...detailQuery(id),
  enabled: workspace.isOpen() && !!id,
}));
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
  if (GOODS.includes(shown.kind)) return "good";
  if (shown.kind === "building") return "building";
  if (shown.kind === "production_method") return "method";

  return shown.kind === "technology" ? "technology" : "other";
});
const painting = computed(
  () => node.value?.painting || (node.value?.display && node.value.picture) || "",
);
const titles = computed(() =>
  (detail.value?.texts?.find((field) => field.key === "title")?.choices ?? []).flatMap(
    ({ variants }) => variants ?? [],
  ),
);
const choices = computed(() =>
  (detail.value?.texts ?? [])
    .filter((field) => field.key !== "title")
    .flatMap((field) => field.choices ?? []),
);
/** The choices the section shows: the first until it is opened. */
const shownChoices = computed(() => cut("texts", choices.value, 1));
const hiddenTexts = computed(() =>
  choices.value
    .slice(shownChoices.value.length)
    .reduce((sum, { variants }) => sum + (variants?.length ?? 0), 0),
);

/** The node's relations by what each is to it, but those the rest of the game makes: they are References' own. */
const relations = computed(() => {
  const byLabel = new Map<string, Related[]>();
  for (const wire of detail.value?.relations ?? []) {
    const role = ROLES[wire.relation ?? ""];
    if (!role) continue;
    const label = role[wire.from === id ? 0 : 1];
    byLabel.set(label, [...(byLabel.get(label) ?? []), { node: findOther(wire), wire, count: 1 }]);
  }

  return byLabel;
});
/** The definitions whose script names the node, and those its own script names, each by what it is. */
const named = computed(() => sortKinds(NAMED));
const names = computed(() => sortKinds(NAMES));
const modified = computed(() => detail.value?.modified ?? []);
const modifierCount = computed(() =>
  modified.value.reduce((sum, group) => sum + (group.modifiers?.length ?? 0), 0),
);
/** The relations of a good no section draws, each as a kind: what it is part of, and what needs access to it. */
const others = computed<Kind[]>(() =>
  view.value === "good"
    ? [...relations.value]
        .filter(
          ([label]) => label !== "Found in" && !GOOD_RELATIONS.some(([drawn]) => drawn === label),
        )
        .map(([label, related]) => ({
          what: label,
          family: related[0]?.node?.family,
          nodes: related.flatMap((other) => other.node ?? []),
        }))
    : [],
);
const referenceCount = computed(
  () =>
    modifierCount.value +
    [...named.value, ...names.value, ...others.value].reduce(
      (sum, kind) => sum + kind.nodes.length,
      0,
    ),
);
/** The subject's Overview holds its references too, since its canvas draws the rest of it. */
const tabs = computed(() => [
  { label: "Overview", value: OVERVIEW },
  ...(isRoot
    ? []
    : [{ label: "References", value: REFERENCES, badge: referenceCount.value || undefined }]),
  {
    label: "Script",
    value: SCRIPT,
    badge: detail.value?.script
      ? plural(detail.value.script.split("\n").length, "line")
      : undefined,
  },
]);

/**
 * The facts said of the subject, each with what it holds under: the heading of the CK3 need it comes from, in words,
 * and the conditions its pill shows, its heading's among them.
 */
const factLines = computed(() =>
  facts.map((fact) => {
    const conditions = fact.conditions ?? [];

    return {
      fact,
      heads: conditions
        .filter((condition) => condition.class)
        .map(({ text = "" }) => text.charAt(0).toLowerCase() + text.slice(1)),
      gates: conditions.flatMap((condition) =>
        condition.class ? (condition.conditions ?? []) : condition,
      ),
    };
  }),
);
const fires = computed(() => node.value?.fires ?? []);
const firedBy = computed(() => merge(detail.value?.firedBy ?? [], "from"));
const options = computed(() =>
  (detail.value?.options ?? []).map((option, position) => ({
    letter: LETTERS[position] ?? "",
    texts: (option.choices ?? []).flatMap(({ variants }) => variants ?? []),
    conditions: option.conditions ?? [],
    fires: merge(
      fires.value.filter((wire) => isUnder(wire, option.line)),
      "to",
    ),
  })),
);
/** What the node fires outside its options. */
const alsoFires = computed(() =>
  merge(
    fires.value.filter(
      (wire) => !(detail.value?.options ?? []).some((option) => isUnder(wire, option.line)),
    ),
    "to",
  ),
);

const table = computed(() => drawn ?? node.value?.building);
const methodCount = computed(() =>
  (table.value?.groups ?? []).reduce((sum, methods) => sum + (methods.methods?.length ?? 0), 0),
);
/**
 * Whether the subject's card says what its building gives and needs, as it does where it has levels to pick or
 * methods to run. A building of neither, as a CK3 special building, is its one level, so the pane says it all.
 */
const isCard = computed(
  () =>
    isRoot &&
    view.value === "building" &&
    ((table.value?.levels?.length ?? 0) > 1 || methodCount.value > 0),
);
const costs = computed(() => listRows("Costs"));
/** The goods a CK3 building produces and those it boosts, what meeting its needs gives among them. */
const outputs = computed(() =>
  ["Produces", "Boosts"]
    .map((title) => ({ title, rows: listRows(title) }))
    .filter(({ rows }) => rows.length),
);
/** What a building's first production methods come to, as three columns; the subject's card says its picked ones. */
const totals = computed(() => {
  const { consumes, produces, employs } = (!isRoot && table.value?.totals) || {};
  const columns = [
    { label: "Consumes", amounts: consumes ?? [], tone: STRONG },
    { label: "Produces", amounts: produces ?? [], tone: MADE },
    { label: "Employs", amounts: employs ?? [], tone: STRONG },
  ];

  return columns.some((column) => column.amounts.length) ? columns : [];
});
/**
 * What the node gives, under what each fact applies to, and each CK3 need with what meeting it gives; the subject
 * building's card says its own.
 */
const gives = computed(() => {
  const given = isCard.value ? [] : (detail.value?.gives ?? []);
  const byPlace = (facts: Fact[]) => [...Map.groupBy(facts, (fact) => fact.where ?? "")];

  return {
    places: byPlace(given.filter((fact) => !fact.need)),
    needs: given
      .filter((fact) => fact.need)
      .map((need) => ({ need, places: byPlace(need.facts ?? []) })),
  };
});
/**
 * What a building needs: each need that meeting rewards, under the game's heading for it, which names the good and
 * how much, then the other goods it consumes.
 */
const needs = computed(() => {
  const consumed = relations.value.get("Consumes") ?? [];
  const met = gives.value.needs.map((entry) => ({
    ...entry,
    related: consumed.find((related) => related.node?.id === entry.need.need),
  }));

  return {
    met,
    rest: consumed.filter((related) => !met.some((entry) => entry.related === related)),
  };
});
/** The members of a group or an era, for a node that is neither a good nor anything else with a pane of its own. */
const members = computed(() =>
  view.value === "other"
    ? (relations.value.get("Holds") ?? relations.value.get("In it") ?? [])
    : [],
);
/** What a technology requires and what it leads to, each where it has any. */
const tree = computed<Kind[]>(() =>
  ["Requires", "Leads to"].flatMap((label) => {
    const nodes = (relations.value.get(label) ?? []).flatMap((related) => related.node ?? []);

    return nodes.length ? [{ what: label, nodes }] : [];
  }),
);

/** The titles two nodes of the pane share, as EU5's two Epic Tradition policies; beside one, a row shows its key. */
const repeatedTitles = computed(() => {
  const shown = [...Object.values(detail.value?.related ?? {}), ...(group?.members ?? [])].flatMap(
    (other) => other ?? [],
  );
  const byTitle = Map.groupBy(new Map(shown.map((other) => [other.id, other])).values(), labelOf);

  return new Set([...byTitle].flatMap(([title, alike]) => (alike.length > 1 ? [title] : [])));
});

function findOther(wire: Wire): Node | undefined {
  return detail.value?.related?.[wire.from === id ? wire.to : wire.from];
}

/** describeSetter returns the strongest of a modifier's definitions by name, as Go lists it first. */
function describeSetter(definitions: Wire[] | null): string {
  const setter = definitions?.[0] && findOther(definitions[0]);

  return setter ? labelOf(setter) : "";
}

/** sortKinds returns the nodes at the other end of the wires of one relation, by what each is, the most first. */
function sortKinds(relation: string): Kind[] {
  const nodes = (detail.value?.relations ?? [])
    .filter((wire) => String(wire.relation) === relation)
    .flatMap((wire) => findOther(wire) ?? []);

  return [...Map.groupBy(nodes, (other) => other.what)]
    .map(([what, alike]) => ({ what, family: alike[0]?.family, nodes: alike }))
    .sort((a, b) => b.nodes.length - a.nodes.length);
}

/** merge returns the firings as one for each node at the given end, with how many firings it stands for. */
function merge(firings: Wire[], end: "from" | "to"): Related[] {
  const byId = new Map<string, Related>();
  for (const wire of firings) {
    const merged = byId.get(wire[end]);
    if (merged) merged.count++;
    else byId.set(wire[end], { node: detail.value?.related?.[wire[end]], wire, count: 1 });
  }

  return [...byId.values()];
}

function isUnder(wire: Wire, optionLine: number): boolean {
  return (wire.blocks ?? []).some((block) => block.kind === "option" && block.line === optionLine);
}

/** describeEnding returns what a row of a relation says at its end. */
function describeEnding({ node, wire, count }: Related, ending: Ending): string | undefined {
  if (ending === "amount") return wire.amount;
  if (ending === "what") return node?.what;

  const condition = wire.blocks?.at(-1)?.conditions?.[0];

  return [
    count > 1 && `${describeCount(count)} times`,
    [condition?.text, condition?.value].filter(Boolean).join(" "),
    wire.delay && `after ${wire.delay}`,
    wire.via?.length && `through ${wire.via.join(", ")}`,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** listRows returns the rows the building's table holds under a heading, none where it has no such heading. */
function listRows(heading: string): BuildingRow[] {
  return (table.value?.bands ?? [])
    .filter((band) => band.heading === heading)
    .flatMap((band) => band.rows ?? []);
}

/** cut returns the first of a list, or all of it once it is opened or one over the most. */
function cut<T>(name: string, rows: readonly T[], most: number): readonly T[] {
  return opened.value.has(name) || rows.length <= most + 1 ? rows : rows.slice(0, most);
}

function open(name: string): void {
  opened.value = new Set([...opened.value, name]);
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
function showText({ localization, line }: TextVariant): void {
  if (localization.place.path) show(localization);
  else if (node.value) editor.show(node.value.site.place, { lineNumber: line, column: 1 });
}
</script>

<template>
  <aside class="@container flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-muted">
    <DefineHead v-slot="{ section, title, count }">
      <h3 class="mb-1.5 flex items-center gap-2 text-13 leading-5 font-semibold text-highlighted">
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
        class="group -mx-1.5 flex min-h-7 cursor-pointer items-center gap-2 rounded-sm px-1.5 py-0.5 text-12 text-toned hover:bg-elevated"
        @click="shown && emit('select', shown.id)"
      >
        <NodePicture v-if="shown" :node="shown" class="size-5" />
        <span class="min-w-0 flex-1 truncate">
          {{ name || (shown && labelOf(shown)) }}
        </span>
        <small
          v-if="shown?.title && repeatedTitles.has(shown.title)"
          :class="shown.summary ? REPEATED.line : REPEATED.key"
        >
          <bdi>{{ shown.summary || shown.key }}</bdi>
        </small>
        <span
          class="max-w-[45%] truncate"
          :class="tone ?? 'text-11.5 text-dimmed'"
          :title="ending"
          >{{ ending }}</span
        >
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
          aria-label="Open in Code"
          class="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
          @click.stop="show(site)"
        />
      </div>
    </DefineRow>
    <DefineRows v-slot="{ name, rows, most = MOST_ROWS, tone, ending = 'amount' }">
      <Row
        v-for="related in cut(name, rows, most)"
        :key="related.wire.from + related.wire.to"
        :shown="related.node"
        :name="
          related.node ? undefined : related.wire.from === id ? related.wire.to : related.wire.from
        "
        :ending="describeEnding(related, ending)"
        :tone="
          tone ?? (related.wire.tone ? `font-semibold ${TONES[related.wire.tone]}` : undefined)
        "
        :site="related.wire.site"
      />
      <More
        v-if="cut(name, rows, most).length < rows.length"
        :name="name"
        :label="`Show all ${describeCount(rows.length)}`"
      />
    </DefineRows>
    <DefinePill v-slot="{ shown }">
      <DefinitionPill :shown="shown">
        <small
          v-if="shown.title && repeatedTitles.has(shown.title)"
          :class="shown.summary ? REPEATED.line : REPEATED.key"
        >
          <bdi>{{ shown.summary || shown.key }}</bdi>
        </small>
      </DefinitionPill>
    </DefinePill>
    <DefineSorts v-slot="{ name, kinds }">
      <div
        v-for="kind in kinds"
        :key="kind.what"
        class="kind grid grid-cols-[11rem_minmax(0,1fr)] gap-x-3 py-1.5"
      >
        <span
          class="flex min-w-0 items-baseline gap-1.5 text-12 leading-6 font-medium text-toned"
          :style="{ color: tintOf(kind.family) }"
        >
          <span class="truncate" :title="toSentence(kind.what)">{{ toSentence(kind.what) }}</span>
          <small class="font-normal text-dimmed tabular-nums">{{
            describeCount(kind.nodes.length)
          }}</small>
        </span>
        <div class="flex flex-wrap gap-1.5">
          <Pill
            v-for="other in cut(name + kind.what, kind.nodes, MOST_PILLS)"
            :key="other.id"
            :shown="other"
          />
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
        <code
          v-else-if="segment.markup === Markup.MarkupKey"
          class="font-mono text-12 text-(--syn-macro)"
          >{{ segment.text }}</code
        >
        <template v-else-if="segment.markup === Markup.MarkupText">{{ segment.text }}</template>
        <UTooltip v-else-if="segment.markup === Markup.MarkupCall">
          <span
            class="fill rounded-t-sm bg-accented box-decoration-clone px-1 text-[0.94em] text-(--syn-call)"
            >{{ segment.meaning || "…" }}</span
          >
          <template #content>
            <code class="font-mono text-12 text-(--syn-call)">[{{ segment.text }}]</code>
          </template>
        </UTooltip>
      </template>
    </DefineSays>
    <DefineText v-slot="{ text }">
      <p class="whitespace-pre-line text-toned">
        <Says :text="text" />
        <UTooltip :text="`Open ${text.key}`">
          <UButton
            icon="i-lucide-external-link"
            color="neutral"
            variant="ghost"
            size="xs"
            square
            :aria-label="`Open ${text.key}`"
            class="-my-1 ms-1 align-middle text-dimmed"
            @click="showText(text)"
          />
        </UTooltip>
        <ConditionPill
          v-if="text.conditions?.length"
          word="only when"
          :conditions="text.conditions"
          class="ms-1 align-middle"
        />
      </p>
    </DefineText>
    <DefineGoods v-slot="{ amounts, tone }">
      <span v-if="amounts?.length" class="flex min-w-0 flex-wrap gap-x-2 gap-y-0.5">
        <span
          v-for="amount in amounts"
          :key="amount.good.id"
          class="inline-flex items-center gap-1 whitespace-nowrap"
          :title="labelOf(amount.good)"
        >
          <NodePicture :node="amount.good" class="size-4" />
          <b :class="/^[-−]/.test(amount.text) ? 'font-semibold text-(--red-text)' : tone">{{
            amount.text
          }}</b>
        </span>
      </span>
      <span v-else class="text-dimmed">–</span>
    </DefineGoods>
    <DefinePlaces v-slot="{ places }">
      <template v-for="[where, given] in places" :key="where">
        <p
          v-if="where"
          class="mt-2.5 mb-1 border-b border-default pb-1 text-12 font-medium text-highlighted"
        >
          {{ where }}
        </p>
        <div :class="PAIRS">
          <template v-for="(fact, row) in given" :key="`${fact.label}|${row}`">
            <span class="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span class="wrap-anywhere">{{ fact.label }}</span>
              <ConditionPill
                v-if="fact.conditions?.length"
                :word="describeGate(fact.conditions)"
                :negated="fact.conditions[0]?.negated"
                :conditions="fact.conditions"
              />
            </span>
            <b
              class="font-semibold tabular-nums"
              :class="TONES[fact.tone ?? ''] ?? 'text-highlighted'"
              >{{ fact.text }}</b
            >
          </template>
        </div>
      </template>
    </DefinePlaces>

    <UAlert
      v-if="error"
      color="error"
      variant="subtle"
      :description="describeError(error)"
      class="m-3"
    />
    <p
      v-else-if="!id && !group"
      class="grid flex-1 place-items-center px-6 text-center text-13 text-dimmed"
    >
      Pick a subject on the left to see what it is, what it says and what it links to.
    </p>
    <template v-else>
      <header v-if="detail && node" class="relative shrink-0">
        <div
          class="band bg-cover bg-[center_28%]"
          :class="painting ? 'h-33' : 'h-16'"
          :style="
            painting
              ? { backgroundImage: `url('${fileUrl(painting, PICTURE_SIDES.painting)}')` }
              : undefined
          "
        />
        <div
          class="relative -mt-14.5 flex flex-col items-start gap-3.5 px-4 pb-2.5 @xs:flex-row @xs:items-end"
        >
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
            <h2
              class="line-clamp-2 text-20 leading-6.5 font-semibold wrap-anywhere text-highlighted"
            >
              <Says v-if="titles[0]" :text="titles[0]" />
              <template v-else>{{ labelOf(node) }}</template>
            </h2>
            <p
              class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-12 leading-4.5 text-dimmed"
            >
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
          <span v-if="node.title" class="font-mono text-12 break-all text-toned">{{
            node.key
          }}</span>
          <UButton
            icon="i-lucide-copy"
            color="neutral"
            variant="ghost"
            size="xs"
            square
            aria-label="Copy the key"
            @click="copyText(node.key, 'The key')"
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
          <UTooltip text="Open in Code">
            <UButton
              icon="i-lucide-external-link"
              color="neutral"
              variant="outline"
              size="xs"
              square
              aria-label="Open in Code"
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
          <Head
            section="group"
            :title="labelOf(group)"
            :count="describeCount(group.members.length)"
          />
          <Row
            v-for="member in group.members"
            :key="member.id"
            :shown="member"
            :ending="member.facts?.map((fact) => `${fact.label} ${fact.text}`).join(', ')"
            :tone="
              member.facts?.[0] && `font-semibold ${colorOf(member.facts[0]) || 'text-highlighted'}`
            "
          />
        </section>

        <template v-if="detail && node && tab === OVERVIEW">
          <template v-if="subject && !isRoot">
            <p
              v-for="{ fact, heads, gates } in factLines"
              :key="`${fact.label}|${fact.text}`"
              class="flex flex-wrap items-center gap-x-1.5 border-b border-default px-4 py-2.5"
            >
              <template v-if="view !== 'good'">{{ toSentence(fact.label) }}</template>
              <b v-if="view !== 'good'" class="tabular-nums" :class="colorOf(fact)">{{
                fact.text
              }}</b>
              <NodePicture :node="subject" class="size-4.5" />
              <b class="font-semibold text-highlighted">{{ labelOf(subject) }}</b>
              <template v-if="view === 'good'">{{ fact.label }}</template>
              <b v-if="view === 'good'" class="tabular-nums" :class="colorOf(fact)">{{
                fact.text
              }}</b>
              <span v-for="head in heads" :key="head">{{ head }}</span>
              <ConditionPill
                v-if="gates.length"
                :word="describeGate(gates)"
                :negated="gates[0]?.negated"
                :conditions="gates"
              />
            </p>
          </template>
          <section v-if="view === 'event' && firedBy.length" :class="SECTION">
            <Head section="firedBy" :count="firedBy.length" />
            <Rows name="firedBy" :rows="firedBy" ending="firing" />
          </section>
          <section v-if="choices.length || titles.length > 1" :class="SECTION">
            <Head section="texts" />
            <div class="space-y-2">
              <template v-for="(choice, position) in shownChoices" :key="position">
                <div
                  v-if="choice.description"
                  class="space-y-2 rounded-md border border-default px-3 py-2"
                >
                  <p class="text-11 text-dimmed">{{ choice.description }}</p>
                  <template
                    v-for="(text, row) in choice.variants ?? []"
                    :key="`${text.key}|${text.line}`"
                  >
                    <USeparator
                      v-if="row"
                      :label="choice.conjunction"
                      :ui="{ label: 'text-11 text-(--syn-keyword)' }"
                    />
                    <Text :text="text" />
                  </template>
                </div>
                <template v-else>
                  <Text
                    v-for="text in choice.variants ?? []"
                    :key="`${text.key}|${text.line}`"
                    :text="text"
                  />
                </template>
              </template>
            </div>
            <More
              v-if="hiddenTexts"
              name="texts"
              :label="`${plural(hiddenTexts, 'more text')}, by condition`"
            />
            <More
              v-if="titles.length > 1 && !opened.has('titles')"
              name="titles"
              :label="`${plural(titles.length - 1, 'more title')}, by condition`"
            />
            <template v-if="opened.has('titles')">
              <p v-for="title in titles.slice(1)" :key="title.key" class="mt-1 text-toned">
                <Says :text="title" />
              </p>
            </template>
          </section>
          <section v-if="totals.length" :class="SECTION">
            <Head section="flows" count="with the first method of each group" />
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
                </div>
                <p v-if="!column.amounts.length" class="text-12 text-dimmed">nothing</p>
              </div>
            </div>
            <p class="mt-1.5 text-12 text-dimmed">{{ table?.totals?.employed }}</p>
          </section>
          <section v-if="gives.places.length" :class="SECTION">
            <Head section="gives" />
            <Places :places="gives.places" />
          </section>
          <section v-if="view === 'method'" :class="SECTION">
            <Head section="flows" />
            <div class="grid gap-x-4 gap-y-1.5 @md:grid-cols-3">
              <div v-for="label in ['Consumes', 'Produces', 'Employs']" :key="label">
                <p class="text-11.5 leading-4.5 text-dimmed">{{ label }}</p>
                <Rows
                  :name="label"
                  :rows="relations.get(label) ?? []"
                  :most="99"
                  :tone="label === 'Produces' ? MADE : STRONG"
                />
                <p v-if="!relations.has(label)" class="text-12 text-dimmed">nothing</p>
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
                <span
                  class="grid size-5.5 place-items-center rounded-chip bg-accented text-11 font-semibold"
                  >{{ option.letter }}</span
                >
                <p class="text-highlighted">
                  <Says v-if="option.texts[0]" :text="option.texts[0]" />
                  <span v-else class="text-dimmed">It has no name.</span>
                </p>
                <div
                  v-if="option.fires.length || option.texts.length > 1 || option.conditions.length"
                  class="col-start-2 flex flex-wrap items-center gap-1.5 text-12 text-dimmed"
                >
                  <template v-if="option.fires.length">
                    fires
                    <template v-for="fired in option.fires" :key="fired.wire.to">
                      <Pill v-if="fired.node" :shown="fired.node" />
                    </template>
                  </template>
                  <UBadge
                    v-if="option.texts.length > 1"
                    :label="`${option.texts.length} texts, by condition`"
                    variant="subtle"
                    size="sm"
                  />
                  <ConditionPill
                    v-if="option.conditions.length"
                    word="only when"
                    :conditions="option.conditions"
                  />
                </div>
              </div>
            </section>
            <section v-if="node.trigger?.length" :class="SECTION">
              <Head section="trigger" />
              <div class="flex flex-wrap gap-2">
                <ConditionPill
                  v-for="half in node.trigger"
                  :key="half.text"
                  :word="half.text ?? ''"
                  :negated="half.negated"
                  :refused="half.negated"
                  :count="half.conditions?.length"
                  :conditions="half.conditions ?? []"
                />
              </div>
            </section>
          </template>
          <section v-if="alsoFires.length" :class="SECTION">
            <Head
              section="fires"
              :title="options.length ? 'Also fires' : undefined"
              :count="alsoFires.length"
            />
            <Rows name="fires" :rows="alsoFires" ending="firing" />
          </section>

          <template v-if="(view === 'good' || view === 'other') && !isRoot">
            <template v-for="[label, tone] in GOOD_RELATIONS" :key="label">
              <section v-if="relations.has(label)" :class="SECTION">
                <Head
                  :section="label === 'Consumed by' ? 'takers' : 'makers'"
                  :title="label"
                  :count="relations.get(label)?.length"
                />
                <Rows :name="label" :rows="relations.get(label) ?? []" :tone="tone" />
              </section>
            </template>
          </template>
          <section v-if="members.length" :class="SECTION">
            <Head section="members" :count="members.length" />
            <Rows name="members" :rows="members" :most="MOST_ROWS + 2" ending="what" />
          </section>

          <template v-if="view === 'building' && !isCard && table">
            <section v-if="methodCount" :class="SECTION">
              <Head section="methods" :count="plural(methodCount, 'method')" />
              <div class="methods text-11.5 leading-4.5 text-dimmed">
                <span /><span>Method</span><span>Consumes</span><span>Produces</span>
                <span v-if="table.employing">Employs</span>
              </div>
              <template v-for="methods in table.groups ?? []" :key="methods.group.id">
                <div
                  v-if="methods.group.id"
                  class="-mx-1.5 mt-2 flex h-6.5 items-center gap-2 rounded-sm bg-elevated px-1.5 text-12 font-semibold"
                >
                  <NodePicture :node="methods.group" class="size-4" />
                  {{ labelOf(methods.group) }}
                  <small class="font-normal text-dimmed">{{
                    plural(methods.methods?.length ?? 0, "method")
                  }}</small>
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
                          method.unlocks?.length
                            ? `requires ${method.unlocks.map(labelOf).join(", ")}`
                            : "from the start"
                        }}
                      </span>
                    </span>
                    <Goods :amounts="method.consumes" :tone="STRONG" />
                    <Goods :amounts="method.produces" :tone="MADE" />
                    <Goods v-if="table.employing" :amounts="method.employs" :tone="STRONG" />
                  </div>
                </div>
              </template>
            </section>
            <section v-for="{ title, rows } in outputs" :key="title" :class="SECTION">
              <Head section="outputs" :title="title" />
              <template v-for="(row, position) in rows" :key="`${row.subject?.id}|${position}`">
                <Row :shown="row.subject ?? undefined" :ending="row.cells?.[0]" :tone="MADE" />
                <ConditionPill
                  v-if="row.conditions?.length"
                  :word="describeGate(row.conditions)"
                  :negated="row.conditions[0]?.negated"
                  :conditions="row.conditions"
                  class="ms-7"
                />
              </template>
            </section>
            <section v-if="needs.met.length || needs.rest.length" :class="SECTION">
              <Head section="needs" :count="needs.met.length + needs.rest.length" />
              <template v-for="({ need, places, related }, position) in needs.met" :key="position">
                <Row :shown="related?.node" :name="need.label" :site="related?.wire.site" />
                <ConditionPill
                  v-if="need.conditions?.length"
                  :word="describeGate(need.conditions)"
                  :negated="need.conditions[0]?.negated"
                  :conditions="need.conditions"
                  class="ms-7"
                />
                <div class="ms-7 mb-2">
                  <Places :places="places" />
                </div>
              </template>
              <Rows name="needs" :rows="needs.rest" :tone="STRONG" />
            </section>
          </template>

          <section v-if="view === 'technology' && relations.has('Unlocks')" :class="SECTION">
            <Head section="unlocks" :count="relations.get('Unlocks')?.length" />
            <Rows name="unlocks" :rows="relations.get('Unlocks') ?? []" ending="what" />
          </section>
          <section v-if="view === 'technology' && !isRoot && tree.length" :class="SECTION">
            <Head section="tree" />
            <Sorts name="tree" :kinds="tree" />
          </section>

          <section
            v-if="
              detail.about?.length ||
              (view === 'method' && relations.size) ||
              (!isCard && costs.length)
            "
            :class="SECTION"
          >
            <Head section="about" />
            <dl :class="FACTS">
              <template v-if="view === 'building' && !isCard">
                <template v-for="cost in costs" :key="cost.label">
                  <dt class="text-dimmed">{{ cost.label }}</dt>
                  <dd class="font-semibold tabular-nums">{{ cost.cells?.[0] }}</dd>
                </template>
              </template>
              <template
                v-for="label in view === 'method'
                  ? ABOUT_RELATIONS.method
                  : view === 'building' && !isCard
                    ? ABOUT_RELATIONS.building
                    : []"
                :key="label"
              >
                <template v-if="relations.has(label)">
                  <dt class="leading-6 text-dimmed">
                    {{ label === "Unlocked by" && view === "method" ? "Requires" : label }}
                  </dt>
                  <dd class="flex flex-wrap gap-1.5 py-0.5">
                    <template
                      v-for="{ node: other, wire } in relations.get(label)"
                      :key="wire.from + wire.to"
                    >
                      <Pill v-if="other" :shown="other" />
                    </template>
                  </dd>
                </template>
              </template>
              <template v-for="fact in detail.about" :key="`${fact.label}|${fact.text}`">
                <dt v-if="!fact.text" class="col-span-2 font-mono text-11.5 text-dimmed">
                  {{ fact.label }}
                </dt>
                <dt v-else class="text-dimmed">{{ toSentence(fact.label) }}</dt>
                <dd
                  v-if="fact.text"
                  class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 wrap-anywhere"
                >
                  <span>{{ fact.text }}</span>
                  <ConditionPill
                    v-if="fact.conditions?.length"
                    :word="describeGate(fact.conditions)"
                    :negated="fact.conditions[0]?.negated"
                    :conditions="fact.conditions"
                  />
                </dd>
              </template>
            </dl>
          </section>

          <section v-for="rule in detail.gameRules" :key="rule.id" :class="SECTION">
            <Head section="rule" :count="rule.id" />
            <div
              v-for="option in rule.options"
              :key="option.key"
              class="flex items-baseline gap-2.5 py-0.5 text-11.5"
            >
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
            <Head section="modified" :count="plural(modifierCount, 'modifier')" />
            <p class="text-11.5 leading-4.5 text-dimmed">
              The modifiers set on it, or on a group it is part of.
            </p>
            <template v-for="owner in modified" :key="owner.title">
              <p class="mt-2.5 border-b border-default pb-1 text-12 font-medium text-highlighted">
                {{ owner.title }}
              </p>
              <div
                v-for="modifier in owner.modifiers ?? []"
                :key="modifier.label"
                class="py-1 text-12 leading-5"
              >
                <div class="flex items-baseline gap-3">
                  <span class="min-w-0 flex-1 text-toned">{{ modifier.label }}</span>
                  <b v-if="modifier.least.text" class="shrink-0 font-semibold tabular-nums">
                    <span :class="TONES[modifier.least.tone ?? '']">{{ modifier.least.text }}</span>
                    <template v-if="modifier.most.text !== modifier.least.text">
                      to
                      <span :class="TONES[modifier.most.tone ?? '']">{{ modifier.most.text }}</span>
                    </template>
                  </b>
                </div>
                <p class="text-11.5 leading-4.5 text-dimmed">
                  set by {{ describeSetter(modifier.definitions) }}
                  <button
                    v-if="(modifier.definitions?.length ?? 0) > 1 && !opened.has(modifier.label)"
                    type="button"
                    class="cursor-pointer text-(--blue-text)"
                    @click="open(modifier.label)"
                  >
                    ▸ {{ describeCount((modifier.definitions?.length ?? 1) - 1) }} more
                  </button>
                </p>
                <Rows
                  v-if="opened.has(modifier.label)"
                  :name="modifier.label"
                  :rows="
                    (modifier.definitions ?? []).map((wire) => ({
                      node: findOther(wire),
                      wire,
                      count: 1,
                    }))
                  "
                  :most="99"
                  ending="amount"
                />
              </div>
            </template>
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
            No modifier is built on its key, and no other script names it.
          </p>
        </template>

        <pre
          v-if="detail && node?.comment && tab === SCRIPT"
          class="mx-4 mt-4 -mb-2 font-mono text-11.5 leading-4.5 whitespace-pre-wrap text-dimmed"
          >{{ node.comment }}</pre>
        <div
          v-if="detail && node && tab === SCRIPT"
          class="m-4 overflow-x-auto rounded-lg border border-default"
        >
          <div
            class="flex h-8 items-center gap-2 border-b border-default bg-elevated px-2.5 text-12 whitespace-nowrap"
          >
            <SourceLink :place="node.site.place" :line="node.site.line" />
            <span class="grow" />
            <UButton
              icon="i-lucide-copy"
              variant="ghost"
              size="xs"
              square
              aria-label="Copy the definition"
              @click="copyText(detail.script, 'The definition')"
            />
          </div>
          <ScriptSnippet
            :text="detail.script"
            :line="detail.scriptLine"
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
  background-image: linear-gradient(
    120deg,
    color-mix(in srgb, var(--blue) 16%, var(--bg-1)),
    var(--bg-1) 70%
  );
}
.band::after {
  content: "";
  position: absolute;
  inset: 0;
  background: linear-gradient(
    transparent 20%,
    color-mix(in srgb, var(--bg-2) 82%, transparent) 78%,
    var(--bg-2)
  );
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
/* Employs is a column only where a row has a fifth cell. A goods column is never narrower than its header:
   Consumes, the longest, takes 3.5rem in Geist. */
.methods {
  --goods-floor: 3.5rem;
  display: grid;
  grid-template-columns: 1.25rem minmax(8rem, 2fr) minmax(var(--goods-floor), 1fr) minmax(
      var(--goods-floor),
      1.2fr
    );
  grid-auto-columns: minmax(var(--goods-floor), 1.6fr);
  grid-auto-flow: column;
  column-gap: 0.5rem;
}
</style>
