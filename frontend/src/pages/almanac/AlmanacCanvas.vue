<script setup lang="ts">
import {
  BaseEdge,
  MarkerType,
  useVueFlow,
  VueFlow,
  type Edge as FlowEdge,
  type Node as Box,
} from "@vue-flow/core";
import { MiniMap } from "@vue-flow/minimap";
import { computed, markRaw, nextTick, shallowRef, watch } from "vue";
import "@vue-flow/core/dist/style.css";
import "@vue-flow/minimap/dist/style.css";

import { useSettingsStore } from "@/stores/settings";
import { RelationKind } from "@internal/engine/index/models";
import {
  NodeRole,
  type Canvas,
  type Condition,
  type Node,
  type Wire,
} from "@services/almanac/models";

import AlmanacNode, { GOODS, shapeOf, type CanvasKind, type Shape } from "./AlmanacNode.vue";
import { describeConditions } from "./ConditionPhrase.vue";
import {
  drawRoute,
  placeLayers,
  placeOver,
  placeTree,
  scaleLayout,
  type Point,
  type Region,
  type Tie,
} from "./layout";

const {
  canvas,
  kind,
  selected = "",
  level = "",
  opened = [],
  direction = "",
  full = false,
} = defineProps<{
  canvas: Canvas;
  kind: CanvasKind;
  /** The selected node's id, "" for none. */
  selected?: string;
  /** The id of the level of the subject building that the canvas draws, "" for all its levels. */
  level?: string;
  /** The ids of the folds and groups the filter opens. */
  opened?: readonly string[];
  /** "right" reads a tree left to right. Without it a tree reads top to bottom. */
  direction?: string;
  /** Whether the canvas fills the screen. */
  full?: boolean;
}>();
const emit = defineEmits<{
  /** A node was selected, or the selection cleared with "". */
  select: [id: string];
  /** A node was asked for as the subject. */
  ask: [id: string];
  /** The subject, or a node with no canvas of its own, was asked for, to show its detail. */
  detail: [];
  /** A fold, a group or a node the depth stopped at was clicked, to open or close. */
  open: [id: string];
  /** A production method was clicked, to run in its group. */
  pick: [id: string];
}>();

/** A Drawn is what a flow node hands AlmanacNode. */
interface Drawn {
  node: Node;
  shape: Shape;
  amount: string;
  audience: string;
  mark: string;
  isOpen: boolean;
  conditions: Condition[];
}
/** A Heading is the words over a column of a good's or a building's canvas, wrapped to the room its column leaves. */
interface Heading {
  title: string;
  summary: string;
  width: number;
}

/** The smallest zoom a canvas opens fitted at. One that needs less opens at full size on its subject. */
const READABLE_ZOOM = 0.8;
const ZOOM_LIMITS = { min: 0.3, max: 2 };
/** The share of the pane left free round a fitted canvas. */
const FIT_PADDING = 0.05;
/** The zoom percent under which full screen says the wires are faded. */
const FADED_BELOW = 70;
const MINIMAP = { width: 150, height: 96 };
const ARROW = { type: MarkerType.ArrowClosed, width: 9, height: 9 };
/** The room between the layers of each canvas. */
const LAYER_GAPS: Record<CanvasKind, number> = { event: 120, good: 130, building: 130, tree: 0 };
/**
 * In rem: how far over the top node of its column a heading's last line stands, the room it leaves before the next
 * column, and the most it takes where no column follows.
 */
const HEADING_REM = { rise: 0.5, gap: 1, most: 20 };
/** The starts of the ids of the words the canvas adds: a column's heading and a line over pills. */
const COLUMN = "column:";
const LINE = "line:";
const SUBJECT = { label: "Subject", sample: "h-2.5 w-5 rounded-full border border-secondary" };
const SELECTED = { label: "Selected", sample: "h-2.5 w-5 rounded-full border border-primary" };
const GOOD_LEGEND = [
  SUBJECT,
  SELECTED,
  { label: "Produces", sample: "h-0.5 w-3.5 bg-(--blue)", mark: RelationKind.RelationProduces },
  {
    label: "Boosts or gives",
    sample: "h-0.5 w-3.5 bg-(--purple)",
    mark: RelationKind.RelationBoost,
  },
  { label: "Consumes", sample: "h-0.5 w-3.5 bg-(--line-2)", mark: RelationKind.RelationConsumes },
  {
    label: "Under a condition",
    sample: "h-3 w-5.5 rounded-sm border border-dashed border-(--line-2)",
    mark: "conditions",
  },
];
/** LEGENDS holds a row for each mark of a canvas, with a sample. A row with a mark shows where that mark is drawn. */
const LEGENDS: Record<CanvasKind, { label: string; sample: string; mark?: string }[]> = {
  event: [
    {
      label: "Event",
      sample: "h-3 w-5.5 rounded-xs border border-inverted/40 bg-(--bg-3)",
      mark: "window",
    },
    {
      label: "Hidden event",
      sample:
        "h-3 w-5.5 rounded-xs border border-inverted/40 bg-[repeating-linear-gradient(135deg,var(--bg-3)_0_3px,var(--bg-0)_3px_6px)]",
      mark: "hidden",
    },
    {
      label: "Message",
      sample: "h-3 w-5.5 rounded-[0.1875rem] border border-inverted/40 bg-(--bg-2)",
      mark: "message",
    },
    {
      label: "On action",
      sample: "h-2.5 w-5 rounded-full border border-inverted/40 bg-(--bg-2)",
      mark: "on_action",
    },
    SUBJECT,
    SELECTED,
    { label: "Selected path", sample: "h-0.5 w-3.5 bg-(--link)" },
    {
      label: "Delayed",
      sample: "w-5 border-t-[1.5px] border-dashed border-(--fg-3)",
      mark: "delayed",
    },
    {
      label: "Through a scripted effect",
      sample: "w-5 border-t-2 border-dotted border-(--fg-3)",
      mark: "via",
    },
  ],
  good: GOOD_LEGEND,
  building: [
    ...GOOD_LEGEND,
    { label: "Runs", sample: "h-3 w-5.5 rounded-xs bg-(--bg-4)", mark: "methods" },
    { label: "Employs fewer", sample: "h-0.5 w-3.5 bg-(--red)", mark: "fewer" },
    {
      label: "Unlocked after the era you chose",
      sample: "h-3 w-5.5 rounded-xs bg-(--bg-3) opacity-45",
      mark: "late",
    },
  ],
  tree: [
    SELECTED,
    { label: "Path to it", sample: "h-2.5 w-5 rounded-full border border-secondary" },
    {
      label: "For an audience",
      sample: "h-3 w-5.5 rounded-xs border border-(--line-2) border-s-3 border-s-(--purple)",
      mark: "audience",
    },
  ],
};

const flow = useVueFlow("almanac");
const settings = useSettingsStore();
const isTree = computed(() => kind === "tree");
const isDown = computed(() => isTree.value && direction !== "right");

/** The nodes drawn: every node of the answer but a tree's blocks, which are regions. */
const nodes = computed(() =>
  (canvas.nodes ?? []).filter((node) => node.role !== NodeRole.RoleBlock),
);
const byId = computed(() => new Map(nodes.value.map((node) => [node.id, node])));
const wires = computed(() =>
  (canvas.wires ?? []).filter((wire) => byId.value.has(wire.from) && byId.value.has(wire.to)),
);
const audiences = computed(
  () => new Map((canvas.audiences ?? []).map((audience) => [audience.id, audience.title])),
);
/** How much each node's wires carry, where they all say the same: a pill several lines take differently says none. */
const amounts = computed(() => {
  const said = new Map<string, string>();
  for (const wire of wires.value) {
    for (const end of [wire.from, wire.to]) {
      said.set(end, (said.get(end) ?? wire.amount) === wire.amount ? (wire.amount ?? "") : "");
    }
  }

  return said;
});
/** The selected node where the canvas draws it, "" for none and for a level of the subject building. */
const picked = computed(() =>
  selected !== canvas.root && byId.value.has(selected) ? selected : "",
);
/**
 * The path that is lit. On a tree it runs from the roots to the selection, else to the subject: that technology and
 * what it requires at any distance, never what follows it. On any other canvas it runs from the subject to the
 * selection, by parents.
 */
const path = computed(() => {
  if (!isTree.value) {
    const ids = new Set<string>();
    for (let id = picked.value; id && !ids.has(id); id = byId.value.get(id)?.parent ?? "")
      ids.add(id);

    return ids;
  }

  const ids = new Set([picked.value || canvas.root]);
  for (const id of ids) {
    for (const wire of wires.value) if (wire.to === id) ids.add(wire.from);
  }

  return ids;
});
/** The lines of what meeting a need gives, each over the first of the pills that share it. */
const lines = computed(() => {
  const runs = new Map<string, string>();
  let last = "";
  for (const node of kind === "building" ? nodes.value : []) {
    if (node.distance >= 0 || !node.summary || !GOODS.includes(node.kind)) continue;
    if (node.summary !== last) runs.set(node.id, node.summary);
    last = node.summary;
  }

  return runs;
});
/** The conditions a good's needs are written under, by the good. */
const conditions = computed(
  () =>
    new Map(
      wires.value.flatMap((wire) =>
        wire.conditions?.length ? [[wire.from, wire.conditions] as const] : [],
      ),
    ),
);
/** The marks the canvas draws, which pick the rows of its legend. A wire that gives is drawn as one that boosts. */
const marks = computed(() => {
  const building = byId.value.get(canvas.root)?.building;
  const methods = (building?.groups ?? []).flatMap((group) => group.methods ?? []);

  return new Set<string>([
    ...nodes.value.map((node) => node.display ?? ""),
    ...wires.value.flatMap((wire) => [
      wire.relation === RelationKind.RelationGives
        ? RelationKind.RelationBoost
        : (wire.relation ?? ""),
      wire.delay ? "delayed" : "",
      wire.via?.length ? "via" : "",
    ]),
    conditions.value.size ? "conditions" : "",
    audiences.value.size ? "audience" : "",
    methods.length ? "methods" : "",
    methods.some((method) => method.employs?.some((amount) => amount.text.startsWith("-")))
      ? "fewer"
      : "",
    methods.some((method) => method.late) ? "late" : "",
  ]);
});
const legend = computed(() =>
  LEGENDS[kind].filter((row) => !row.mark || marks.value.has(row.mark)),
);
/** What unlocks the subject. It stands in a row over the subject, outside the layered layout. */
const unlocks = computed(() =>
  isTree.value
    ? []
    : wires.value
        .filter((wire) => wire.relation === RelationKind.RelationUnlock && wire.to === canvas.root)
        .map((wire) => wire.from),
);
/**
 * The ties the layered layout places: the drawn wires first, then one between a fold and its parent, which no wire
 * joins, and one from each line of words to the subject, which keeps the line in its pills' column.
 */
const ties = computed<Tie[]>(() => {
  const drawn = wires.value.map(({ from, to }) => ({ from, to }));
  const joined = new Set(drawn.flatMap(({ from, to }) => [from, to]));
  const folds = nodes.value
    .filter((node) => node.parent && !joined.has(node.id))
    .map((node) =>
      node.distance > 0 ? { from: node.parent, to: node.id } : { from: node.id, to: node.parent },
    );
  const added = [...lines.value.keys()].map((id) => ({ from: LINE + id, to: canvas.root }));

  return [...drawn, ...folds, ...added];
});

const layout = shallowRef<{
  root: string;
  points: Map<string, Point>;
  routes: (Point[] | undefined)[];
  regions: Region[];
}>({ root: "", points: new Map(), routes: [], regions: [] });
/**
 * The headings over the columns of a good's or a building's canvas, each over the top of its distance and as wide as
 * the room up to the next column on its right, the subject's included. A heading wraps in that room and grows upward.
 */
const columns = computed(() => {
  const placed = (distance: number) =>
    nodes.value
      .filter((node) => node.distance === distance)
      .flatMap((node) =>
        [
          layout.value.points.get(node.id) ?? [],
          layout.value.points.get(LINE + node.id) ?? [],
        ].flat(),
      );
  const lefts = [...new Set(nodes.value.map((node) => node.distance))].flatMap((distance) => {
    const points = placed(distance);

    return points.length ? Math.min(...points.map((point) => point.x)) : [];
  });

  return (canvas.columns ?? []).flatMap((column) => {
    const points = placed(column.distance);
    if (!points.length) return [];
    const x = Math.min(...points.map((point) => point.x));
    const next = Math.min(...lefts.filter((left) => left > x));

    return {
      id: COLUMN + column.distance,
      data: {
        title: column.title,
        summary: column.summary ?? "",
        width: Number.isFinite(next)
          ? next - x - settings.toPixels(HEADING_REM.gap)
          : settings.toPixels(HEADING_REM.most),
      },
      position: {
        x,
        y: Math.min(...points.map((point) => point.y)) - settings.toPixels(HEADING_REM.rise),
      },
    };
  });
});

/** The flow's nodes. They do not change with the selection, which each node is told apart from its data. */
const boxes = computed<Box[]>(() => {
  const place = (id: string) => layout.value.points.get(id) ?? { x: 0, y: 0 };
  const drawn: Box[] = layout.value.regions.map((region) => ({
    id: region.id,
    type: "region",
    position: region,
    data: region,
    zIndex: -1,
    selectable: false,
  }));
  for (const node of nodes.value) {
    const line = lines.value.get(node.id);
    if (line)
      drawn.push({ id: LINE + node.id, type: "line", position: place(LINE + node.id), data: line });
    const data: Drawn = {
      node,
      shape: shapeOf(node, kind, canvas.root),
      amount: amounts.value.get(node.id) ?? "",
      audience: audiences.value.get(node.audience ?? "") ?? "",
      mark: describeMark(node),
      isOpen: opened.includes(node.id),
      conditions: conditions.value.get(node.id) ?? [],
    };
    drawn.push({
      id: node.id,
      type: "almanac",
      position: place(node.id),
      data: markRaw(data),
      class: layout.value.points.has(node.id) ? "" : "unplaced",
    });
  }

  return [
    ...drawn,
    ...columns.value.map((heading) => ({ ...heading, type: "words", selectable: false })),
  ];
});

/** The wires as Vue Flow draws them. */
const drawnWires = computed<FlowEdge[]>(() => {
  const seen = new Set<string>();

  return wires.value.map((wire, position) => {
    const isSecond = isTree.value && seen.has(wire.to);
    seen.add(wire.to);
    const lit = path.value.has(wire.from) && path.value.has(wire.to);

    return {
      id: `${wire.from}>${wire.to}#${position}`,
      source: wire.from,
      target: wire.to,
      type: "wire",
      markerEnd: ARROW,
      data: {
        conditions: describeBlocks(wire),
        path: drawRoute(layout.value.routes[position] ?? []),
      },
      class: [
        lit ? "lit" : (isTree.value || picked.value) && "dim",
        wire.delay && "delayed",
        wire.via?.length && "via",
        isSecond && "second",
        wire.relation === RelationKind.RelationProduces && "produces",
        (wire.relation === RelationKind.RelationBoost ||
          wire.relation === RelationKind.RelationGives) &&
          "boosts",
      ]
        .filter(Boolean)
        .join(" "),
    };
  });
});

/** The boxes the layout places: the nodes, and the lines of words that stand among them. */
const placed = computed(() =>
  flow.getNodes.value.filter((box) => ["almanac", "line"].includes(box.type)),
);
const isMeasured = computed(
  () => placed.value.length > 0 && placed.value.every((box) => box.dimensions.width > 0),
);
/**
 * Holds what a layout is made from, as one text: the eras of the nodes, the measured sizes of the boxes, the ties and
 * the direction. A layout is made again only when it changes, so a node that grows is placed again and a click
 * places nothing.
 */
const plan = computed(() =>
  [
    ...nodes.value.map((node) => `${node.id} ${node.era ?? ""}`),
    ...placed.value.map((box) => `${box.id} ${box.dimensions.width}x${box.dimensions.height}`),
    ...ties.value.map((tie) => `${tie.from}>${tie.to}`),
    isDown.value,
  ].join("\n"),
);
const zoom = computed(() => (full ? Math.round(flow.viewport.value.zoom * 100) : 100));

/** Whether the canvas stays fitted while its pane is resized. The user's first move ends it. */
let isFollowing = true;
/** The node that keeps its place on screen through the next layout: the one that was clicked. */
let held = "";
/** The plan the layout on screen was made from. */
let arranged = "";

watch([isMeasured, plan], () => void arrange(), { flush: "post" });
watch(
  () => `${flow.dimensions.value.width}x${flow.dimensions.value.height}`,
  () => isFollowing && frame(),
);

/**
 * arrange places every node from its measured size. The layout runs at the base text size and is grown by the app's
 * scale, so its gaps grow with the text. A new subject is framed. The same subject keeps a node where it was on
 * screen: the one clicked, else the selection, else the subject.
 */
async function arrange(): Promise<void> {
  const wanted = plan.value;
  if (!isMeasured.value || wanted === arranged) return;
  arranged = wanted;
  const root = canvas.root;
  const textScale = settings.scale();
  const sizes = new Map(
    placed.value.map((box) => [
      box.id,
      { width: box.dimensions.width / textScale, height: box.dimensions.height / textScale },
    ]),
  );
  const card = sizes.get(nodes.value[0]?.id ?? "");
  const blocks = (canvas.nodes ?? []).filter((node) => node.role === NodeRole.RoleBlock);
  const layered = new Map([...sizes].filter(([id]) => !unlocks.value.includes(id)));
  const next =
    isTree.value && card
      ? await placeTree(
          { ...canvas, nodes: [...nodes.value, ...blocks], wires: wires.value },
          card,
          isDown.value,
        )
      : {
          ...(await placeLayers(layered, ties.value, { gap: LAYER_GAPS[kind], hub: root })),
          regions: [],
        };
  if (root !== canvas.root) return;
  const over = placeOver(next.points, sizes, root, unlocks.value);
  for (const [position, wire] of wires.value.entries())
    next.routes[position] = over.get(wire.from) ?? next.routes[position];
  const grown = scaleLayout(next, textScale);
  const before = layout.value;
  layout.value = { root, ...grown };
  await nextTick();
  if (before.root !== root) {
    isFollowing = true;
    frame();

    return;
  }

  const anchor = [held, selected, root].find((id) => before.points.has(id) && grown.points.has(id));
  const [from, to] = [before.points.get(anchor ?? ""), grown.points.get(anchor ?? "")];
  const { x, y, zoom: scale } = flow.viewport.value;
  if (from && to)
    void flow.setViewport({
      x: x + (from.x - to.x) * scale,
      y: y + (from.y - to.y) * scale,
      zoom: scale,
    });
  held = "";
}

/**
 * frame shows the whole canvas where that stays readable, else the subject with the nodes tied to it directly, else
 * those at full size from their top, the subject across the middle, so a root stands over what it leads to.
 */
function frame(): void {
  const drawn = flow.getNodes.value.filter((box) => box.type === "almanac");
  if (!drawn.length) return;
  const root = canvas.root;
  const tied = new Set([
    root,
    ...wires.value.flatMap(({ from, to }) => (from === root ? [to] : to === root ? [from] : [])),
  ]);
  const near = drawn.filter((box) => tied.has(box.id));
  const room = 1 - 2 * FIT_PADDING;
  const { width, height } = flow.dimensions.value;
  for (const boxes of [drawn, near]) {
    const { left, top, right, bottom } = boundsOf(boxes);
    if (
      Math.min((width * room) / (right - left), (height * room) / (bottom - top)) >= READABLE_ZOOM
    ) {
      void flow.fitView({ nodes: boxes.map((box) => box.id), padding: FIT_PADDING, maxZoom: 1 });

      return;
    }
  }

  const subject = near.find((box) => box.id === root) ?? drawn[0];
  const { top } = boundsOf(near.length ? near : drawn);
  void flow.setCenter(
    subject.position.x + subject.dimensions.width / 2,
    top + height / 2 - height * FIT_PADDING,
    {
      zoom: 1,
    },
  );
}

/** boundsOf returns the edges of the box round the given nodes, on the canvas. */
function boundsOf(boxes: typeof flow.getNodes.value): {
  left: number;
  top: number;
  right: number;
  bottom: number;
} {
  return {
    left: Math.min(...boxes.map((box) => box.position.x)),
    top: Math.min(...boxes.map((box) => box.position.y)),
    right: Math.max(...boxes.map((box) => box.position.x + box.dimensions.width)),
    bottom: Math.max(...boxes.map((box) => box.position.y + box.dimensions.height)),
  };
}

/** fit shows the whole canvas, and keeps it fitted while the pane is resized. */
function fit(): void {
  isFollowing = true;
  void flow.fitView({ padding: FIT_PADDING, maxZoom: 1 });
}

/**
 * describeMark returns a technology's mark in its tree: the selection (the subject while nothing is selected), one on
 * the path to it, or a root.
 */
function describeMark(node: Node): string {
  if (!isTree.value) return "";
  if (node.id === (picked.value || canvas.root)) return "selected";
  if (path.value.has(node.id)) return "path";

  return node.count > 0 ? "root" : "";
}

/** describeBlocks returns the blocks a firing sits in as lines of words, for the wire's hover text. */
function describeBlocks(wire: Wire): string {
  return (wire.blocks ?? []).flatMap((block) => describeConditions(block.conditions)).join("\n");
}

function hasLevels(node: Node): boolean {
  return (node.building?.levels?.length ?? 0) > 1;
}

/** isSelected reports whether a node is the selection, or a building one of whose levels is. */
function isSelected(node: Node): boolean {
  return (
    node.id === selected ||
    !!node.building?.levels?.some(({ building }) => building.id === selected)
  );
}

/**
 * click selects a node, opens a fold, a group or a node the depth stopped at, or follows a marker. A click on the
 * subject clears the selection, and the detail shows it again. A building with levels keeps its selected level,
 * or takes its first.
 */
function click(id: string): void {
  const node = byId.value.get(id);
  if (!node) return;
  const shape = shapeOf(node, kind, canvas.root);
  if (id === canvas.root) emit("select", hasLevels(node) ? level || id : "");
  else if (shape === "fold" || shape === "loop") open(id, node.parent);
  else if (shape === "rest") emit("select", node.parent);
  else if (shape === "marker") emit("select", `${node.database}:${node.key}`);
  else if (shape === "group" || node.deep) open(id, id);
  else emit("select", id);
}

/** open opens a fold, a group or a node, and holds the given node where it is on screen through the new layout. */
function open(id: string, anchor: string): void {
  held = anchor;
  emit("open", id);
}

/** ask makes a node the subject, where Almanac draws a canvas of it, and otherwise asks for its detail. */
function ask(id: string): void {
  const node = byId.value.get(id);
  if (node?.canvas && id !== canvas.root) emit("ask", `${node.database}:${node.key}`);
  else emit("detail");
}

defineExpose({ fit });
</script>

<template>
  <div class="canvas relative h-full w-full bg-(--bg-0)">
    <VueFlow
      id="almanac"
      :nodes="boxes"
      :edges="drawnWires"
      :nodes-draggable="false"
      :nodes-connectable="false"
      :elements-selectable="false"
      :nodes-focusable="false"
      :edges-focusable="false"
      :zoom-on-double-click="false"
      :min-zoom="ZOOM_LIMITS.min"
      :max-zoom="ZOOM_LIMITS.max"
      class="h-full w-full"
      @node-click="({ node }) => click(node.id)"
      @node-double-click="({ node }) => ask(node.id)"
      @pane-click="emit('select', '')"
      @move="({ event }) => event?.sourceEvent && (isFollowing = false)"
    >
      <template #edge-wire="edge">
        <BaseEdge :id="edge.id" :path="edge.data.path" :marker-end="edge.markerEnd" />
        <path v-if="edge.data.conditions" :d="edge.data.path" class="hover-area">
          <title>{{ edge.data.conditions }}</title>
        </path>
      </template>
      <template #node-almanac="{ data }: { data: Drawn }">
        <AlmanacNode
          v-bind="data"
          :is-subject="data.node.id === canvas.root && !isTree"
          :is-selected="isSelected(data.node)"
          :selected="level || selected"
          :is-down="isDown"
          @pick="emit('pick', $event)"
          @select="emit('select', $event)"
          @ask="emit('ask', $event)"
        />
      </template>
      <template #node-region="{ data }: { data: Region }">
        <div class="region" :style="{ width: `${data.width}px`, height: `${data.height}px` }">
          <b>{{ data.title }}</b>
          <template v-if="data.title && data.summary"> · </template>{{ data.summary }}
        </div>
      </template>
      <template #node-words="{ data }: { data: Heading }">
        <div
          class="pointer-events-none -translate-y-full text-12 leading-4 text-(--fg-3)"
          :style="{ width: `${data.width}px` }"
        >
          <b class="font-semibold text-(--fg-2)">{{ data.title }}</b>
          <template v-if="data.summary"> · {{ data.summary }}</template>
        </div>
      </template>
      <template #node-line="{ data }: { data: string }">
        <div class="pointer-events-none w-41 ps-1 text-11 leading-4 text-(--fg-3)">{{ data }}</div>
      </template>
      <MiniMap
        :width="MINIMAP.width"
        :height="MINIMAP.height"
        :node-color="
          (box) =>
            box.type !== 'almanac'
              ? 'transparent'
              : box.id === canvas.root
                ? 'var(--link)'
                : 'var(--line-2)'
        "
        node-stroke-color="transparent"
        mask-color="color-mix(in srgb, var(--bg-0) 55%, transparent)"
        :node-border-radius="2"
        pannable
        zoomable
      />
    </VueFlow>
    <div
      v-if="full && zoom < FADED_BELOW"
      class="absolute start-4 bottom-3.5 flex items-center gap-2 rounded-lg border border-default bg-muted px-2.5 py-1.5 text-11 text-dimmed"
    >
      <UIcon name="i-lucide-info" class="size-3.5" />
      Zoomed out to {{ zoom }}%. Wires off the selected path are faded.
    </div>
    <div
      v-else
      class="absolute start-3 bottom-3 flex max-w-[calc(100%-15rem)] flex-wrap items-center gap-x-3.5 gap-y-1 rounded-lg border border-default bg-muted px-2.5 py-1.5 text-11 text-dimmed"
    >
      <span
        v-for="row in legend"
        :key="row.label"
        class="flex items-center gap-1.5 whitespace-nowrap"
      >
        <span :class="row.sample" />{{ row.label }}
      </span>
    </div>
    <div class="absolute end-43 bottom-3 flex items-end gap-1.5">
      <UBadge v-if="full" :label="`${zoom}%`" />
      <div class="flex flex-col gap-1">
        <UButton
          icon="i-lucide-plus"
          size="sm"
          square
          aria-label="Zoom in"
          @click="flow.zoomIn()"
        />
        <UButton
          icon="i-lucide-minus"
          size="sm"
          square
          aria-label="Zoom out"
          @click="flow.zoomOut()"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.canvas {
  background-image: radial-gradient(var(--line-1) 1px, transparent 1px);
  background-size: 20px 20px;
}
.canvas :deep(.vue-flow__node) {
  cursor: pointer;
}
.canvas :deep(.vue-flow__node.unplaced) {
  visibility: hidden;
}
.canvas :deep(.vue-flow__node-words),
.canvas :deep(.vue-flow__node-line),
.canvas :deep(.vue-flow__node-region) {
  cursor: default;
  pointer-events: none;
}
.region {
  padding: 0.5625rem 0.875rem;
  border: 1px solid var(--line-1);
  border-radius: 0.75rem;
  background: color-mix(in srgb, var(--fg-1) 2.5%, transparent);
  color: var(--fg-3);
  font-size: var(--text-12);
  line-height: var(--text-12--line-height);
  white-space: nowrap;
}
.region b {
  color: var(--fg-1);
  font-size: var(--text-13);
  font-weight: 600;
}
.canvas :deep(.vue-flow__handle) {
  opacity: 0;
}
.canvas :deep(.vue-flow__edge-path) {
  stroke: var(--line-2);
  stroke-width: 1.5;
}
.canvas :deep(.vue-flow__edge.produces .vue-flow__edge-path) {
  stroke: var(--blue);
}
.canvas :deep(.vue-flow__edge.boosts .vue-flow__edge-path) {
  stroke: var(--purple);
}
.canvas :deep(.vue-flow__edge.lit .vue-flow__edge-path) {
  stroke: var(--link);
  stroke-width: 2;
}
.hover-area {
  fill: none;
  stroke: transparent;
  stroke-width: 12;
}
.canvas :deep(.vue-flow__edge.delayed .vue-flow__edge-path),
.canvas :deep(.vue-flow__edge.second .vue-flow__edge-path) {
  stroke-dasharray: 6 4;
}
.canvas :deep(.vue-flow__edge.via .vue-flow__edge-path) {
  stroke-dasharray: 1.5 3.5;
  stroke-linecap: round;
}
.canvas :deep(.vue-flow__edge.dim) {
  opacity: 0.35;
}
.canvas :deep(.vue-flow__minimap) {
  inset: auto 0.75rem 0.75rem auto;
  margin: 0;
  overflow: hidden;
  border: 1px solid var(--line-1);
  border-radius: 0.5rem;
  background: var(--bg-2);
}
</style>
