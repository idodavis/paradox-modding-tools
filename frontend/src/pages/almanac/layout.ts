import type { ElkExtendedEdge } from "elkjs/lib/elk-api";
import ELK from "elkjs/lib/elk.bundled.js";

import { describeCount, plural } from "@/lib/format";
import { NodeRole, type Canvas, type Node, type Wire } from "@services/almanac/models";

/** A Size is a node's measured width and height. */
export interface Size {
  width: number;
  height: number;
}
/** A Point is a place on the canvas. A node's is its top left corner. */
export interface Point {
  x: number;
  y: number;
}
/** A Tie is one wire the layered layout places, from one node to another. */
export interface Tie {
  from: string;
  to: string;
}
/** A Region is a named part of a tree, drawn as a panel behind its cards: a root's tree, an era or a block. */
export type Region = Point & Size & { id: string; title: string; summary: string };
/** A Placed is a layout: where each node stands, and the points each wire runs through, in its ties' order. */
interface Placed {
  points: Map<string, Point>;
  routes: (Point[] | undefined)[];
}
/**
 * A Layering is how one layered layout runs: the room between its layers, whether it reads top to bottom, the node
 * whose wires turn halfway to the nodes beside it, and each node's partition, whose layers keep to the partitions'
 * order.
 */
interface Layering {
  gap: number;
  isDown?: boolean;
  hub?: string;
  partitions?: ReadonlyMap<string, number>;
}

/** LAYERED is the layered layout's settings: 14 between the nodes of a layer and 10 between wires. */
const LAYERED = {
  "elk.algorithm": "layered",
  "elk.edgeRouting": "ORTHOGONAL",
  "elk.layered.nodePlacement.bk.fixedAlignment": "BALANCED",
  "elk.layered.considerModelOrder.strategy": "NODES_AND_EDGES",
  "elk.layered.mergeEdges": "true",
  "elk.spacing.nodeNode": "14",
  "elk.spacing.edgeEdge": "10",
  "elk.spacing.edgeNode": "10",
  "elk.padding": "[top=40,left=20,bottom=40,right=20]",
};
/** PARTITIONED keeps the partitions in order across the whole canvas, which ELK otherwise lays out a part at a time. */
const PARTITIONED = {
  "elk.partitioning.activate": "true",
  "elk.separateConnectedComponents": "false",
};
/**
 * TREE is a tree's spacing in pixels: between its layers, between the cards of a block, the strip a region's title
 * takes, the gutter an era's title takes beside its band, the room inside a region's edge, the gap between regions
 * and the room round the tree. A block's advances stand five to a row.
 */
const TREE = { main: 56, cross: 10, header: 34, gutter: 96, pad: 14, gap: 28, margin: 24, row: 5 };
/** How round a wire's corners are. */
const CORNER = 5;
/** The room between a node and the row of nodes over it, and between the nodes of that row. */
const OVER = { rise: 44, between: 14 };

const elk = new ELK();

/**
 * placeLayers hands ELK's layered layout the nodes with their sizes and the ties between them, left to right or top
 * to bottom. It returns where each node stands, and the points each tie's wire runs through, in the ties' order. A
 * tie that names a node with no size has no wire, and a tie of a node to itself is a small loop at its corner.
 */
export async function placeLayers(
  sizes: ReadonlyMap<string, Size>,
  ties: readonly Tie[],
  { gap, isDown = false, hub = "", partitions }: Layering,
): Promise<Placed> {
  const layout = await elk.layout({
    id: "canvas",
    layoutOptions: {
      ...LAYERED,
      ...(partitions && PARTITIONED),
      "elk.direction": isDown ? "DOWN" : "RIGHT",
      "elk.layered.spacing.nodeNodeBetweenLayers": String(gap),
    },
    children: [...sizes].map(([id, size]) => ({
      id,
      ...size,
      ...(partitions && {
        layoutOptions: { "elk.partitioning.partition": String(partitions.get(id) ?? 0) },
      }),
    })),
    edges: ties.flatMap((tie, position) =>
      sizes.has(tie.from) && sizes.has(tie.to) && tie.from !== tie.to
        ? { id: String(position), sources: [tie.from], targets: [tie.to] }
        : [],
    ),
  });
  const points = new Map(
    (layout.children ?? []).map((child) => [child.id, { x: child.x ?? 0, y: child.y ?? 0 }]),
  );
  const routes = ties.map((tie) => {
    const [point, size] = [points.get(tie.from), sizes.get(tie.from)];

    return tie.from === tie.to && point && size ? routeLoop(point, size) : undefined;
  });
  for (const edge of (layout.edges ?? []) as ElkExtendedEdge[]) {
    const section = edge.sections?.[0];
    if (section)
      routes[Number(edge.id)] = [
        section.startPoint,
        ...(section.bendPoints ?? []),
        section.endPoint,
      ];
  }

  if (hub) centerTurns(routes, ties, hub);

  return { points, routes };
}

/** LOOP is how far a node's wire to itself rises over its top and reaches out past its right side. */
const LOOP = { rise: 8, reach: 14 };

/**
 * routeLoop returns the wire of a node to itself: up from its top near the right corner, over the corner and back
 * into its right side, high enough to miss the wires that leave from the side's middle.
 */
function routeLoop(point: Point, size: Size): Point[] {
  const [right, top] = [point.x + size.width, point.y];
  const enter = top + Math.min(LOOP.reach, size.height / 4);

  return [
    { x: right - LOOP.reach, y: top },
    { x: right - LOOP.reach, y: top - LOOP.rise },
    { x: right + LOOP.reach, y: top - LOOP.rise },
    { x: right + LOOP.reach, y: enter },
    { x: right, y: enter },
  ];
}

/**
 * centerTurns moves the turn of each wire of the hub that runs across, down and across to the middle of the room
 * between the hub and the nodes beside it. ELK turns a wire right after the node it leaves, which puts the turns
 * close to the hub on one side and far from it on the other.
 */
function centerTurns(routes: (Point[] | undefined)[], ties: readonly Tie[], hub: string): void {
  const turning = routes.flatMap((route, position) => {
    const tie = ties[position];
    const [start, down, up, end] = route ?? [];
    const turns = route?.length === 4 && start && down && up && end && down.x === up.x;

    return turns && (tie?.from === hub || tie?.to === hub) ? { tie, start, down, up, end } : [];
  });
  for (const wire of turning) {
    const starts = turning
      .filter((other) => other.tie.to === wire.tie.to)
      .map((other) => other.start.x);
    const ends = turning
      .filter((other) => other.tie.from === wire.tie.from)
      .map((other) => other.end.x);
    const [near, far] = [Math.max(...starts), Math.min(...ends)];
    if (near < far) wire.down.x = wire.up.x = (near + far) / 2;
  }
}

/**
 * scaleLayout returns a layout made at the base text size grown by the app's scale: every point, every wire's points
 * and every region. A canvas's gaps then grow with its text. Points land on whole pixels: ELK gives one height of a
 * wire as values a hair apart, which a corner would take for a turn.
 */
export function scaleLayout(
  placed: Placed & { regions: Region[] },
  scale: number,
): Placed & { regions: Region[] } {
  const grow = (point: Point): Point => ({
    x: Math.round(point.x * scale),
    y: Math.round(point.y * scale),
  });

  return {
    points: new Map([...placed.points].map(([id, point]) => [id, grow(point)])),
    routes: placed.routes.map((route) => route?.map(grow)),
    regions: placed.regions.map((region) => ({
      ...region,
      ...grow(region),
      width: region.width * scale,
      height: region.height * scale,
    })),
  };
}

/**
 * placeOver puts the given nodes in a row over a target, centered on it, and returns each one's wire straight down
 * into the target's top. It places nothing where the target has no place.
 */
export function placeOver(
  points: Map<string, Point>,
  sizes: ReadonlyMap<string, Size>,
  target: string,
  ids: readonly string[],
): Map<string, Point[]> {
  const routes = new Map<string, Point[]>();
  const [under, base] = [points.get(target), sizes.get(target)];
  if (!under || !base) return routes;
  const widths = ids.map((id) => sizes.get(id)?.width ?? 0);
  const row = widths.reduce((sum, width) => sum + width, 0) + OVER.between * (ids.length - 1);
  let x = under.x + (base.width - row) / 2;
  for (const [position, id] of ids.entries()) {
    const height = sizes.get(id)?.height ?? 0;
    const width = widths[position] ?? 0;
    points.set(id, { x, y: under.y - OVER.rise - height });
    routes.set(id, [
      { x: x + width / 2, y: under.y - OVER.rise },
      { x: x + width / 2, y: under.y },
    ]);
    x += width + OVER.between;
  }

  return routes;
}

/** drawRoute returns the path of a wire through the given points, its corners rounded. */
export function drawRoute(points: readonly Point[]): string {
  const [first, ...rest] = points;
  if (!first) return "";
  let path = `M${first.x},${first.y}`;
  for (const [position, point] of rest.entries()) {
    const before = points[position] ?? point;
    const after = rest[position + 1];
    const length = Math.abs(point.x - before.x) + Math.abs(point.y - before.y);
    if (!after) {
      path += `L${point.x},${point.y}`;
      continue;
    }

    const reach = Math.abs(after.x - point.x) + Math.abs(after.y - point.y);
    const radius = Math.min(CORNER, length / 2, reach / 2);
    const enter = {
      x: point.x + Math.sign(before.x - point.x) * radius,
      y: point.y + Math.sign(before.y - point.y) * radius,
    };
    const leave = {
      x: point.x + Math.sign(after.x - point.x) * radius,
      y: point.y + Math.sign(after.y - point.y) * radius,
    };
    path += `L${enter.x},${enter.y}Q${point.x},${point.y} ${leave.x},${leave.y}`;
  }

  return path;
}

/**
 * placeTree places a technology tree of cards of one size as the games lay theirs out, in layers with what each card
 * requires before it. A game whose trees start from roots, as EU5, has each tree a region of its own, one under the
 * other, then its blocks. Any other, as Vic3, has its whole tree in one layout, each era a band of layers of its own,
 * in order. It returns where each card stands, the regions and the points of each wire, in the wires' order.
 */
export async function placeTree(
  canvas: Canvas,
  card: Size,
  isDown: boolean,
): Promise<Placed & { regions: Region[] }> {
  const all = canvas.nodes ?? [];
  const nodes = all.filter((node) => node.role !== NodeRole.RoleBlock);
  const blocks = all.filter((node) => node.role === NodeRole.RoleBlock);
  const wires = canvas.wires ?? [];
  const placed =
    blocks.length || nodes.some((node) => node.root)
      ? await placeRoots(nodes, blocks, wires, card, isDown)
      : await placeEras(canvas, nodes, wires, card, isDown);
  const routes = wires.map((wire, position) => {
    const [source, target] = [placed.points.get(wire.from), placed.points.get(wire.to)];

    return (
      placed.routes[position] ??
      (source && target ? routeWire(source, target, card, isDown) : undefined)
    );
  });

  return { ...placed, routes };
}

/**
 * routeWire returns the points of a wire between two cards that no one layout placed, as from an advance of one
 * tree to an advance of another. It leaves the middle of the first card's far edge, turns half a layer before the
 * second card and enters the middle of its near edge.
 */
function routeWire(source: Point, target: Point, card: Size, isDown: boolean): Point[] {
  const turn = TREE.main / 2;
  if (isDown) {
    const start = { x: source.x + card.width / 2, y: source.y + card.height };
    const end = { x: target.x + card.width / 2, y: target.y };

    return [start, { x: start.x, y: end.y - turn }, { x: end.x, y: end.y - turn }, end];
  }

  const start = { x: source.x + card.width, y: source.y + card.height / 2 };
  const end = { x: target.x, y: target.y + card.height / 2 };

  return [start, { x: end.x - turn, y: start.y }, { x: end.x - turn, y: end.y }, end];
}

/** measure returns the box round cards of one size at the given places. */
function measure(points: readonly Point[], card: Size): Point & Size {
  const [x, y] = [
    Math.min(...points.map((point) => point.x)),
    Math.min(...points.map((point) => point.y)),
  ];
  const right = Math.max(...points.map((point) => point.x)) + card.width;
  const bottom = Math.max(...points.map((point) => point.y)) + card.height;

  return { x, y, width: right - x, height: bottom - y };
}

/**
 * placeEras lays a tree whose technologies stand in eras out in one layout, each era's technologies in layers of
 * their own after the eras before it, as Vic3 draws its eras as bands down its tree. Each era's band runs round its
 * layers, its title in a gutter beside them, or in a strip over them where the tree reads left to right. A
 * technology of no era the game lists stands in a last band with no title.
 */
async function placeEras(
  canvas: Canvas,
  nodes: readonly Node[],
  wires: readonly Wire[],
  card: Size,
  isDown: boolean,
): Promise<Placed & { regions: Region[] }> {
  const eras = canvas.eras ?? [];
  const eraOf = (node: Node) => {
    const position = eras.findIndex((era) => era.id === node.era);

    return position < 0 ? eras.length : position;
  };

  const placed = await placeLayers(new Map(nodes.map((node) => [node.id, card])), wires, {
    gap: TREE.main,
    isDown,
    partitions: new Map(nodes.map((node) => [node.id, eraOf(node)])),
  });
  const bounds = measure([...placed.points.values()], card);
  const room = isDown ? { x: TREE.gutter, y: 0 } : { x: 0, y: TREE.header };
  const shift = (point: Point): Point => ({
    x: point.x - bounds.x + TREE.margin + room.x + TREE.pad,
    y: point.y - bounds.y + TREE.margin + room.y + TREE.pad,
  });
  const points = new Map([...placed.points].map(([id, point]) => [id, shift(point)]));
  const regions = [...eras, undefined].flatMap((era, position) => {
    const members = nodes.flatMap((node) =>
      eraOf(node) === position ? (points.get(node.id) ?? []) : [],
    );
    if (!members.length) return [];
    const band = measure(members, card);
    const box = isDown
      ? {
          x: TREE.margin,
          y: band.y - TREE.pad,
          width: room.x + bounds.width + 2 * TREE.pad,
          height: band.height + 2 * TREE.pad,
        }
      : {
          x: band.x - TREE.pad,
          y: TREE.margin,
          width: band.width + 2 * TREE.pad,
          height: room.y + bounds.height + 2 * TREE.pad,
        };

    return {
      id: `era:${era?.id ?? ""}`,
      title: era ? era.title || era.key : "",
      summary: era ? describeCount(era.count) : "",
      ...box,
    };
  });

  return { points, routes: placed.routes.map((route) => route?.map(shift)), regions };
}

/**
 * placeRoots lays out each tree that starts from a root in a layout of its own, as EU5 does each tree of an age, and
 * stands the trees one under the other, each a region, then the blocks, each a grid five to a row. A technology
 * stands in its root's tree where the root is drawn, and heads a tree of its own where it is not. One that nothing
 * in its tree leads to, as an EU5 advance that joins a tree by in_tree_of, which always names a root, hangs one layer
 * under the root with no wire, since the game writes no requirement.
 */
async function placeRoots(
  nodes: readonly Node[],
  blocks: readonly Node[],
  wires: readonly Wire[],
  card: Size,
  isDown: boolean,
): Promise<Placed & { regions: Region[] }> {
  const ids = new Set(nodes.map((node) => node.id));
  const loose = new Set(blocks.map((block) => block.id));
  const treeOf = (node: Node) => (node.root && ids.has(node.root) ? node.root : node.id);
  const rooted = nodes.filter((node) => !loose.has(node.parent));
  const trees = await Promise.all(
    rooted
      .filter((node) => treeOf(node) === node.id)
      .map(async (head) => {
        const members = rooted.filter((node) => treeOf(node) === head.id);
        const sizes = new Map(members.map((member) => [member.id, card]));
        const led = new Set(wires.flatMap((wire) => (sizes.has(wire.from) ? wire.to : [])));
        const hung = members.flatMap((member) =>
          member === head || led.has(member.id) ? [] : { from: head.id, to: member.id },
        );
        const { points, routes } = await placeLayers(sizes, [...wires, ...hung], {
          gap: TREE.main,
          isDown,
        });
        const placed = { points, routes: routes.slice(0, wires.length) };

        return { head, members, placed, bounds: measure([...points.values()], card) };
      }),
  );
  const grids = blocks.flatMap((block) => {
    const members = nodes.filter((node) => node.parent === block.id);
    const width = Math.min(members.length, TREE.row) * (card.width + TREE.cross) - TREE.cross;
    const height = Math.ceil(members.length / TREE.row) * (card.height + TREE.cross) - TREE.cross;

    return members.length ? { block, members, width, height } : [];
  });
  const inner = Math.max(
    0,
    ...trees.map((tree) => tree.bounds.width),
    ...grids.map((grid) => grid.width),
  );
  const points = new Map<string, Point>();
  const routes: (Point[] | undefined)[] = wires.map(() => undefined);
  const regions: Region[] = [];
  let top = TREE.margin;
  const frame = (id: string, title: string, summary: string, height: number): Point => {
    regions.push({
      id,
      title,
      summary,
      x: TREE.margin,
      y: top,
      width: inner + 2 * TREE.pad,
      height: TREE.header + height + TREE.pad,
    });
    const corner = { x: TREE.margin + TREE.pad, y: top + TREE.header };
    top += TREE.header + height + TREE.pad + TREE.gap;

    return corner;
  };

  for (const { head, members, placed, bounds } of trees) {
    const corner = frame(
      `band:${head.id}`,
      head.title || head.key,
      plural(members.length, head.what),
      bounds.height,
    );
    const left = corner.x + (isDown ? (inner - bounds.width) / 2 : 0);
    const shift = (point: Point): Point => ({
      x: point.x - bounds.x + left,
      y: point.y - bounds.y + corner.y,
    });
    for (const [id, point] of placed.points) points.set(id, shift(point));
    for (const [position, route] of placed.routes.entries())
      if (route) routes[position] = route.map(shift);
  }

  for (const { block, members, height } of grids) {
    const corner = frame(block.id, block.title, describeCount(members.length), height);
    for (const [position, member] of members.entries()) {
      points.set(member.id, {
        x: corner.x + (position % TREE.row) * (card.width + TREE.cross),
        y: corner.y + Math.floor(position / TREE.row) * (card.height + TREE.cross),
      });
    }
  }

  return { points, routes, regions };
}
