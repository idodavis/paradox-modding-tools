<script setup lang="ts">
import type { TableColumn, TableRow } from "@nuxt/ui";
import { useInfiniteQuery, useQuery } from "@pinia/colada";
import { refDebounced, useInfiniteScroll, useScroll } from "@vueuse/core";
import { Clipboard } from "@wailsio/runtime";
import { computed, nextTick, ref, shallowRef, useTemplateRef } from "vue";

import { describeShortcut, toShortcut } from "@/app/commands";
import FindingSentence from "@/components/FindingSentence.vue";
import SeverityIcon from "@/components/SeverityIcon.vue";
import { startsInRange } from "@/lib/file";
import { formatCount, formatError, formatNumber } from "@/lib/format";
import { findDatabaseIcon } from "@/lib/game";
import { TYPING_REST } from "@/lib/match";
import { joinPath, splitPath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { findCategoryColor } from "@/lib/syntax";
import {
  definitionScriptQuery,
  sheetBlockQuery,
  sheetDefinitionsQuery,
  sheetQuery,
  sheetRowsQuery,
  useDeleteDefinitions,
  useMoveDefinitions,
  usePasteDefinitions,
  useWriteValues,
} from "@/queries/editor";
import { toFileAddress, useApplyEdit } from "@/queries/workspace";
import type { Occurrence, Site } from "@internal/document";
import type { Range } from "@internal/jomini";
import type { FieldValue, FileEdit } from "@internal/loadorder";
import type {
  SheetCell,
  SheetColumn,
  SheetFilter,
  SheetHeading,
  SheetOptions,
  SheetRow,
} from "@services/editor";

import WorkbenchEditorGroupSheetCell from "./WorkbenchEditorGroupSheetCell.vue";

const { options, controlsTarget } = defineProps<{
  /** The file, or the database and the origin, whose definitions it lists. */
  options: SheetOptions;
  /** The selector of the element in the row of breadcrumbs that takes its Columns and its find. */
  controlsTarget: string;
}>();

const emit = defineEmits<{
  /** The user asked for the script that writes a site. */
  showScript: [site: Site];
}>();

/** How high a definition's line of the table is, in pixels. */
const ROW_HEIGHT = 35;

// The Sheet's columns, headings and counts.
const { data: sheet, error: sheetError } = useQuery(() => ({
  ...sheetQuery(options),
  placeholderData: (previous) => previous,
}));
const canEdit = computed(() => sheet.value?.canEdit ?? false);
const singularLabel = computed(() => sheet.value?.database.singularLabel || "definition");
const findPlaceholder = computed(
  () => `Find ${/^[aeiou]/i.test(singularLabel.value) ? "an" : "a"} ${singularLabel.value}`,
);

/** Returns a count of the Sheet's definitions in their database's word, as "199 buildings". */
function countRows(count: number) {
  const noun = count === 1 ? singularLabel.value : (sheet.value?.database.label ?? "definitions");

  return `${formatNumber(count)} ${noun}`;
}

function findLabel(field: string) {
  return sheet.value?.columns.find((column) => column.field === field)?.label ?? field;
}

function toId(defining: Occurrence) {
  return `${defining.site.path}\n${defining.key}`;
}

function toRowId(sheetRow: SheetRow) {
  return toId(sheetRow.defining);
}

function nameRow(row: SheetRow | undefined) {
  return row?.title || row?.defining.key || "";
}

// What Go is asked for the rows by: the words found, the filters, the order and the findings. The
// rows selected were of other rows, so they go with each change.
interface Narrowing {
  search: string;
  filters: Record<string, SheetFilter>;
  sortField: string;
  isDescending: boolean;
  isFoundOnly: boolean;
}

const narrowing = ref<Narrowing>({
  search: "",
  filters: {},
  sortField: "",
  isDescending: false,
  isFoundOnly: false,
});
const settledSearch = refDebounced(
  computed(() => narrowing.value.search),
  TYPING_REST,
);
const query = computed(() => ({
  ...options,
  ...narrowing.value,
  search: settledSearch.value,
  first: 0,
  count: 0,
}));

function narrow(narrowed: Partial<Narrowing>) {
  narrowing.value = { ...narrowing.value, ...narrowed };
  selected.value = new Map();
}

function setFilter(field: string, change: Partial<SheetFilter>) {
  const filter = {
    ...(narrowing.value.filters[field] ?? { value: "", isSetOnly: false }),
    ...change,
  };

  narrow({ filters: { ...narrowing.value.filters, [field]: filter } });
}

function isFiltered(field: string) {
  const filter = narrowing.value.filters[field];

  return filter !== undefined && (filter.value !== "" || filter.isSetOnly);
}

function isSorted(field: string, isDescending: boolean) {
  return narrowing.value.sortField === field && narrowing.value.isDescending === isDescending;
}

function showAll() {
  narrow({ search: "", filters: {}, isFoundOnly: false });
}

/** What narrows or orders the rows, each as the words of its badge and what takes it off. */
const badges = computed(() => {
  const { sortField, isDescending, filters, isFoundOnly } = narrowing.value;

  return [
    ...(sortField === ""
      ? []
      : [
          {
            icon: findSortIcon(isDescending),
            label: `${findLabel(sortField)}, ${isDescending ? "highest" : "lowest"} first`,
            clear: () => narrow({ sortField: "" }),
          },
        ]),
    ...Object.keys(filters)
      .filter(isFiltered)
      .map((field) => ({
        icon: "i-lucide-filter",
        label: filters[field].value
          ? `${findLabel(field)} holds ${filters[field].value}`
          : `${findLabel(field)} is set`,
        clear: () => setFilter(field, { value: "", isSetOnly: false }),
      })),
    ...(isFoundOnly
      ? [
          {
            icon: "i-lucide-triangle-alert",
            label: "With findings",
            clear: () => narrow({ isFoundOnly: false }),
          },
        ]
      : []),
  ];
});

function findSortIcon(isDescending: boolean) {
  return isDescending ? "i-lucide-arrow-down-wide-narrow" : "i-lucide-arrow-up-narrow-wide";
}

const emptyWords = computed(() =>
  narrowing.value.search
    ? `No ${singularLabel.value} has "${narrowing.value.search}" in its name or key.`
    : `No ${singularLabel.value} fits.`,
);

// The rows, a page at a time as the table is scrolled to them.
const sheetTable = useTemplateRef("sheetTable");
const tableElement = computed(() => sheetTable.value?.$el as HTMLElement | undefined);
const {
  data: pages,
  error: rowsError,
  asyncStatus,
  hasNextPage,
  loadNextPage,
} = useInfiniteQuery(() => sheetRowsQuery(query.value));
const rows = computed(() => pages.value?.pages.flatMap((page) => page.rows) ?? []);
const rowCount = computed(() => pages.value?.pages[0]?.count ?? 0);
const rowsById = computed(() => new Map(rows.value.map((row) => [toRowId(row), row])));
const error = computed(() => sheetError.value ?? rowsError.value);

useInfiniteScroll(tableElement, async () => void (await loadNextPage()), {
  distance: ROW_HEIGHT * 20,
  canLoadMore: () => hasNextPage.value,
});

/** Loads pages of rows until what is waited for is loaded, or no row is left. */
async function loadRowsUntil(isLoaded: () => boolean) {
  let loaded = -1;
  while (!isLoaded() && hasNextPage.value && rows.value.length > loaded) {
    loaded = rows.value.length;
    await loadNextPage();
  }
}

function listFindings(row: SheetRow, range: Range) {
  return (row.findings ?? []).filter((finding) => startsInRange(finding.sites?.[0], range));
}

// A heading of the file shows the first definition written under it. Every definition is as high
// as the next, so the table scrolls to it by its position, and the heading lit is the one over the
// first line in view.
const { y: scrolledTo } = useScroll(tableElement);
const shownHeadingLine = computed(() => {
  const firstRow = rows.value[Math.floor(scrolledTo.value / ROW_HEIGHT)];

  return sheet.value?.headings.findLast(
    (heading) => heading.line < (firstRow?.site.range.startLineNumber ?? 0),
  )?.line;
});

async function showHeading(heading: SheetHeading) {
  function isUnder(sheetRow: SheetRow) {
    return sheetRow.site.range.startLineNumber > heading.line;
  }

  await loadRowsUntil(() => rows.value.some(isUnder));
  tableElement.value?.scrollTo({ top: Math.max(rows.value.findIndex(isUnder), 0) * ROW_HEIGHT });
}

// The columns: the tick's and the name's, then the fields that show, each as wide as the others
// but the last, which takes what is left.
const hiddenFields = ref<string[]>([]);
const shownColumns = computed(() =>
  (sheet.value?.columns ?? []).filter((column) => !hiddenFields.value.includes(column.field)),
);
const openedHeading = ref("");

/** Where the fields' columns begin among the table's, after the tick's and the name's. */
const FIRST_FIELD = 2;

const tableColumns = computed<TableColumn<SheetRow>[]>(() => {
  const ids = ["tick", "name", ...shownColumns.value.map((column) => column.field)];

  return ids.map((id, column) => ({
    id,
    meta: {
      class: {
        th: ["w-10", "w-66"][column] ?? (column < ids.length - 1 ? "w-44" : ""),
        td: (cell) => listCellClasses(cell.row.index, column),
      },
    },
  }));
});

const tableMeta = {
  class: {
    tr: (tableRow: TableRow<SheetRow>) => (selected.value.has(tableRow.id) ? "bg-primary/15" : ""),
  },
};

const columnItems = computed(() =>
  (sheet.value?.columns ?? []).map((column) => ({
    label: column.label,
    type: "checkbox" as const,
    checked: !hiddenFields.value.includes(column.field),
    onUpdateChecked: (isShown: boolean) => showColumn(column.field, isShown),
    onSelect: (selectEvent: Event) => selectEvent.preventDefault(),
  })),
);

function showColumn(field: string, isShown: boolean) {
  hiddenFields.value = isShown
    ? hiddenFields.value.filter((hidden) => hidden !== field)
    : [...hiddenFields.value, field];
  openedHeading.value = "";
}

function describeColumn(column: SheetColumn) {
  return column.description ? `${column.field}: ${column.description}` : column.field;
}

function findHeadingIcon(field: string) {
  if (narrowing.value.sortField === field) {
    return findSortIcon(narrowing.value.isDescending);
  }

  return isFiltered(field) ? "i-lucide-filter" : undefined;
}

function openHeading(field: string, isOpen: boolean) {
  openedHeading.value = isOpen ? field : "";
}

const SORT_ORDERS = [
  { label: "Lowest first", isDescending: false },
  { label: "Highest first", isDescending: true },
];

// What the last act did, with the file edit that undoes it and what its cells held before.
interface Said {
  done: string;
  from?: string;
  undo?: FileEdit;
  oldValues?: Map<string, string>;
}

const said = ref<Said>();
const { mutateAsync: applyEdit } = useApplyEdit();
const { mutateAsync: writeValues } = useWriteValues();

function toCellId(defining: Occurrence, field: string) {
  return `${toId(defining)}\n${field}`;
}

function describeCell(cell: SheetCell | undefined) {
  return cell?.valueTitle || cell?.value || "";
}

/** Returns what a row's field holds as written, and undefined where the row is not loaded. */
function readField(defining: Occurrence, field: string) {
  const row = rowsById.value.get(toId(defining));

  return row && (row.cells?.[field]?.value ?? "");
}

/** Writes values as one edit, those alone that change, and says what was done. */
async function write(
  label: string,
  values: FieldValue[],
  describe: (changed: number) => string,
  from = "",
) {
  const changed = values.filter((value) => readField(value.defining, value.field) !== value.value);
  if (!canEdit.value || changed.length === 0) {
    return;
  }

  const oldValues = new Map(
    changed.map(({ defining, field }) => [
      toCellId(defining, field),
      describeCell(rowsById.value.get(toId(defining))?.cells?.[field]),
    ]),
  );
  const undo = await writeValues({ label, values: changed }).catch(() => undefined);
  if (undo !== undefined) {
    said.value = { done: describe(changed.length), from, undo, oldValues };
  }
}

async function undo() {
  const edit = said.value?.undo;
  if (edit !== undefined) {
    said.value = undefined;
    await applyEdit(edit).catch(() => undefined);
  }
}

function findOldValue(row: SheetRow, field: string) {
  return said.value?.oldValues?.get(toCellId(row.defining, field));
}

// The rows selected by their ticks, and the acts on them.
const selected = ref(new Map<string, Occurrence>());
const allTicked = computed(() => {
  if (selected.value.size === 0) {
    return false;
  }

  return selected.value.size >= rowCount.value || "indeterminate";
});

function select(row: SheetRow, isSelected: boolean) {
  const others = new Map(selected.value);
  if (isSelected) {
    others.set(toRowId(row), row.defining);
  } else {
    others.delete(toRowId(row));
  }
  selected.value = others;
  blockStart.value = undefined;
}

async function selectAll(isSelected: boolean) {
  const defining = isSelected ? await readQuery(sheetDefinitionsQuery(query.value)) : [];

  selected.value = new Map((defining ?? []).map((occurrence) => [toId(occurrence), occurrence]));
}

const isSetOpen = ref(false);
const setField = ref("");
const setValue = ref("");
const plainFields = computed(() =>
  (sheet.value?.columns ?? [])
    .filter((column) => !column.isBlock)
    .map((column) => ({ label: column.label, value: column.field })),
);
const pickedField = computed(() => setField.value || plainFields.value[0]?.value || "");

async function setOnSelected() {
  const field = pickedField.value;
  const value = setValue.value;
  const defining = [...selected.value.values()];

  isSetOpen.value = false;
  await write(
    `Set ${findLabel(field)} on ${countRows(defining.length)}`,
    defining.map((occurrence) => ({ defining: occurrence, field, value })),
    (changed) => `${findLabel(field)} set on ${countRows(changed)}`,
  );
}

/** Copies the script of the rows selected, loading those not loaded yet to find their sites. */
async function copySelected() {
  if (selected.value.size === 0) {
    return;
  }

  await loadRowsUntil(() => [...selected.value.keys()].every((id) => rowsById.value.has(id)));

  const sites = rows.value.filter((row) => selected.value.has(toRowId(row))).map((row) => row.site);
  const script = await readQuery(definitionScriptQuery(sites));
  if (script !== undefined) {
    await Clipboard.SetText(script);
    said.value = { done: `The script of ${countRows(sites.length)} copied` };
  }
}

const { mutateAsync: deleteDefinitions } = useDeleteDefinitions();

async function deleteSelected() {
  const defining = [...selected.value.values()];
  const undo = await deleteDefinitions(defining).catch(() => undefined);
  if (undo !== undefined) {
    selected.value = new Map();
    said.value = { done: `${countRows(defining.length)} deleted`, undo };
  }
}

const isMoveOpen = ref(false);
const movedName = ref("");
const { mutateAsync: moveDefinitions } = useMoveDefinitions();

async function moveSelected() {
  const defining = [...selected.value.values()];
  const name = movedName.value.trim();
  if (defining.length === 0 || name === "") {
    return;
  }

  const newPath = joinPath(
    splitPath(defining[0].site.path).parent,
    name.includes(".") ? name : `${name}.txt`,
  );
  const undo = await moveDefinitions({ defining, newPath }).catch(() => undefined);

  isMoveOpen.value = false;
  if (undo !== undefined) {
    selected.value = new Map();
    said.value = {
      done: `${countRows(defining.length)} moved to ${splitPath(newPath).name}`,
      undo,
    };
  }
}

// The block of cells picked, from the cell the pointer went down on to the one it is over, by
// their positions among the rows loaded and the table's columns. It stays where it is as the rows
// change, as a spreadsheet's does.
interface CellPosition {
  position: number;
  column: number;
}

interface CellBlock {
  top: number;
  bottom: number;
  left: number;
  right: number;
}

/** A block of cells copied, with the name of the row it was of, where it was of one row alone. */
interface CopiedBlock extends CellBlock {
  from: string;
}

const blockStart = ref<CellPosition>();
const blockEnd = ref<CellPosition>();
const block = computed<CellBlock | undefined>(() => {
  const start = blockStart.value;
  const end = blockEnd.value ?? start;

  return start === undefined || end === undefined
    ? undefined
    : {
        top: Math.min(start.position, end.position),
        bottom: Math.max(start.position, end.position),
        left: Math.min(start.column, end.column),
        right: Math.max(start.column, end.column),
      };
});
const copied = ref<CopiedBlock>();

function isIn(within: CellBlock | undefined, position: number, column: number) {
  return (
    within !== undefined &&
    position >= within.top &&
    position <= within.bottom &&
    column >= within.left &&
    column <= within.right
  );
}

function countCells(within: CellBlock) {
  return (within.bottom - within.top + 1) * (within.right - within.left + 1);
}

function pickCell(position: number, column: number, pointerEvent: PointerEvent) {
  if (pointerEvent.shiftKey && blockStart.value !== undefined) {
    blockEnd.value = { position, column };
  } else if (pointerEvent.button === 0 || !isIn(block.value, position, column)) {
    blockStart.value = { position, column };
    blockEnd.value = undefined;
  }
}

/** Picks the whole line of a row, as a click on its name does. */
function pickRow(position: number) {
  blockStart.value = { position, column: 0 };
  blockEnd.value = { position, column: FIRST_FIELD + shownColumns.value.length - 1 };
}

function dragOverCell(position: number, column: number, pointerEvent: PointerEvent) {
  if (pointerEvent.buttons === 1 && blockStart.value !== undefined) {
    blockEnd.value = { position, column };
  }
}

// A block is drawn by one line round it: each cell draws those of its sides that are the block's,
// top, bottom, left and right.
const PICKED_SIDES = [
  "border-t-primary",
  "border-b-primary",
  "border-l-primary",
  "border-r-primary",
];
const COPIED_SIDES = ["border-t-info", "border-b-info", "border-l-info", "border-r-info"];

function listSides(within: CellBlock | undefined, position: number, column: number) {
  return within === undefined || !isIn(within, position, column)
    ? []
    : [
        position === within.top,
        position === within.bottom,
        column === within.left,
        column === within.right,
      ];
}

/** Returns the classes of a cell: its ground and sides where a block picked or copied holds it. */
function listCellClasses(position: number, column: number) {
  const picked = listSides(block.value, position, column);
  const copiedSides = listSides(copied.value, position, column);

  return [
    picked.length > 0 ? "bg-primary/15" : "",
    copiedSides.length > 0 ? "border-dashed" : "",
    ...PICKED_SIDES.filter((_, side) => picked[side]),
    ...COPIED_SIDES.filter((_, side) => copiedSides[side]),
  ].join(" ");
}

function findColumn(column: number) {
  return shownColumns.value[column - FIRST_FIELD];
}

// What the one cell picked answers to, which nothing on the cell itself says.
const pickedHint = computed(() => {
  const within = block.value;
  const column = findColumn(within?.left ?? -1);
  if (within === undefined || column === undefined || countCells(within) > 1) {
    return "";
  }
  if (column.isBlock || rows.value[within.top]?.cells?.[column.field]?.isBlock) {
    return "A block of script: a click shows its lines";
  }

  return canEdit.value ? "Enter or a double click types in it" : "Read only: not your own mod's";
});

/** Returns the value a block's function gives each field of its loaded rows that is no block. */
function fillBlock(within: CellBlock, findValue: (position: number, column: number) => string) {
  const values: FieldValue[] = [];
  for (let position = within.top; position <= within.bottom; position++) {
    for (let column = within.left; column <= within.right; column++) {
      const row = rows.value[position];
      const shownColumn = findColumn(column);
      if (row !== undefined && shownColumn !== undefined && !shownColumn.isBlock) {
        values.push({
          defining: row.defining,
          field: shownColumn.field,
          value: findValue(position, column),
        });
      }
    }
  }

  return values;
}

function readCell(position: number, column: number) {
  return rows.value[position]?.cells?.[findColumn(column)?.field ?? ""]?.value ?? "";
}

async function copyBlock() {
  const within = block.value;
  if (within === undefined) {
    await copySelected();

    return;
  }

  const lines: string[] = [];
  for (let position = within.top; position <= within.bottom; position++) {
    const values: string[] = [];
    for (let column = Math.max(within.left, FIRST_FIELD); column <= within.right; column++) {
      values.push(readCell(position, column));
    }
    lines.push(values.join("\t"));
  }

  await Clipboard.SetText(lines.join("\n"));
  copied.value = {
    ...within,
    from: within.top === within.bottom ? nameRow(rows.value[within.top]) : "",
  };
}

async function clearBlock() {
  if (block.value !== undefined) {
    await write(
      "Clear cells",
      fillBlock(block.value, () => ""),
      (changed) => `${formatCount(changed, "cell")} cleared`,
    );
  }
}

async function cutBlock() {
  await copyBlock();
  await clearBlock();
}

const { mutateAsync: pasteDefinitions } = usePasteDefinitions();

/** Adds copied script at the end of the Sheet's file, and of its last file where it has several. */
async function pasteScript(script: string) {
  const path = options.path || rows.value.at(-1)?.site.path;
  if (!canEdit.value || path === undefined || script.trim() === "") {
    return;
  }

  const undo = await pasteDefinitions({ path, script }).catch(() => undefined);
  if (undo !== undefined) {
    said.value = { done: `Script pasted at the end of ${splitPath(path).name}`, undo };
  }
}

/**
 * Writes what was copied from the block's first field on, again and again over a larger block.
 * With no cell picked, what was copied is script, as Copy takes it of rows selected.
 */
async function pasteBlock() {
  const within = block.value;
  const pasted = await Clipboard.Text();
  if (within === undefined) {
    await pasteScript(pasted);

    return;
  }

  const lines = pasted
    .replace(/\r?\n$/, "")
    .split(/\r?\n/)
    .map((line) => line.split("\t"));
  const left = Math.max(within.left, FIRST_FIELD);
  const target = {
    ...within,
    left,
    bottom: Math.max(within.bottom, within.top + lines.length - 1),
    right: Math.max(within.right, left + (lines[0]?.length ?? 1) - 1),
  };
  const values = fillBlock(target, (position, column) => {
    const line = lines[(position - within.top) % lines.length] ?? [];

    return line[(column - left) % line.length] ?? "";
  });

  await write(
    "Paste cells",
    values,
    (changed) => `${formatCount(values.length, "cell")} pasted, ${formatNumber(changed)} changed`,
    copied.value?.from,
  );
}

async function fillDown() {
  const within = block.value;
  if (within !== undefined) {
    await write(
      "Fill down",
      fillBlock(within, (_, column) => readCell(within.top, column)),
      (changed) => `${formatCount(changed, "cell")} filled`,
    );
  }
}

// A plain value is typed in its cell, and written when the typing ends.
interface TypedCell {
  sheetRow: SheetRow;
  field: string;
  text: string;
}

const typed = ref<TypedCell>();

function isTyped(sheetRow: SheetRow, field: string) {
  return typed.value?.field === field && toRowId(typed.value.sheetRow) === toRowId(sheetRow);
}

function typeIn(position: number, column: number) {
  const sheetRow = rows.value[position];
  const { field = "", isBlock = true } = findColumn(column) ?? {};
  if (canEdit.value && sheetRow !== undefined && !isBlock) {
    typed.value = { sheetRow, field, text: sheetRow.cells?.[field]?.value ?? "" };
  }
}

async function writeTyped() {
  const cell = typed.value;
  if (cell === undefined) {
    return;
  }

  typed.value = undefined;
  await write(
    `Set ${findLabel(cell.field)} of ${nameRow(cell.sheetRow)}`,
    [{ defining: cell.sheetRow.defining, field: cell.field, value: cell.text.trim() }],
    () => `${findLabel(cell.field)} of ${nameRow(cell.sheetRow)} set`,
  );
}

// Enter picks a choice of the field's list first, so the value is written once it has.
async function finishTyping() {
  await nextTick();
  await writeTyped();
}

// The lines of a block of script, or of a cell with findings, and what is wrong with them. A
// Sheet holds the first line of a block alone, so the rest are asked for.
interface OpenedCell {
  row: SheetRow;
  cell: SheetCell;
  element: HTMLElement;
}

const openedCell = shallowRef<OpenedCell>();
const NO_RANGE = { startLineNumber: 0, startColumn: 0, endLineNumber: 0, endColumn: 0 };
const openedSite = computed<Site>(() => ({
  path: openedCell.value?.row.site.path ?? "",
  range: openedCell.value?.cell.range ?? NO_RANGE,
}));
const { data: blockLines } = useQuery(() => ({
  ...sheetBlockQuery(openedSite.value),
  enabled: openedCell.value?.cell.isBlock ?? false,
}));
const openedLines = computed(() => {
  const opened = openedCell.value;
  if (opened === undefined) {
    return [];
  }

  return (opened.cell.isBlock ? (blockLines.value ?? []) : [opened.cell]).map((line) => ({
    line,
    isFound: listFindings(opened.row, line.range).length > 0,
  }));
});
const openedFindings = computed(() =>
  openedCell.value ? listFindings(openedCell.value.row, openedCell.value.cell.range) : [],
);

function listCellFindings(row: SheetRow, cell: SheetCell) {
  return listFindings(row, cell.range);
}

function openCell(row: SheetRow, cell: SheetCell | undefined, pointerEvent: MouseEvent) {
  const hasLines = cell !== undefined && (cell.isBlock || listCellFindings(row, cell).length > 0);

  openedCell.value = hasLines
    ? { row, cell, element: pointerEvent.currentTarget as HTMLElement }
    : undefined;
}

function closeCell(isOpen: boolean) {
  if (!isOpen) {
    openedCell.value = undefined;
  }
}

function letGo() {
  copied.value = undefined;
  typed.value = undefined;
  openedCell.value = undefined;
}

// The acts on a block of cells, as its menu and the keys have them. The keys act on the Sheet that
// has the keyboard, and never on what is typed in one of its fields.
const BLOCK_ACTS = [
  [
    { label: "Cut", shortcut: "ctrl_x", isEdit: true, act: cutBlock },
    { label: "Copy", shortcut: "ctrl_c", isEdit: false, act: copyBlock },
    { label: "Paste", shortcut: "ctrl_v", isEdit: true, act: pasteBlock },
  ],
  [
    { label: "Fill down", shortcut: "ctrl_d", isEdit: true, act: fillDown },
    { label: "Clear", shortcut: "delete", isEdit: true, act: clearBlock },
  ],
];
const blockItems = computed(() =>
  BLOCK_ACTS.map((acts) =>
    acts.map(({ label, shortcut, isEdit, act }) => ({
      label,
      kbds: [describeShortcut(shortcut)],
      disabled: isEdit && !canEdit.value,
      onSelect: act,
    })),
  ),
);

const findBox = useTemplateRef("findBox");
const KEY_ACTS: Record<string, () => unknown> = {
  ...Object.fromEntries(BLOCK_ACTS.flat().map(({ shortcut, act }) => [shortcut, act])),
  ctrl_z: undo,
  ctrl_f: () => findBox.value?.inputRef?.focus(),
  escape: letGo,
  enter: () => typeIn(blockStart.value?.position ?? -1, blockStart.value?.column ?? -1),
};

function pressKey(keyEvent: KeyboardEvent) {
  const act = KEY_ACTS[toShortcut(keyEvent)];
  const isInField = keyEvent.target instanceof HTMLInputElement;
  if (act !== undefined && (!isInField || keyEvent.key === "Escape")) {
    keyEvent.preventDefault();
    void act();
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 bg-default text-13 outline-none" tabindex="0" @keydown="pressKey">
    <Teleport defer :to="controlsTarget">
      <span v-if="!options.path" class="mr-auto flex min-w-0 items-center gap-1.5">
        <UIcon v-if="sheet" class="size-3.5" :name="findDatabaseIcon(sheet.database.key)" />
        <span class="truncate first-letter:uppercase">{{ sheet?.database.label }}</span>
      </span>
      <UDropdownMenu :content="{ align: 'end' }" :items="columnItems">
        <UButton label="Columns" size="xs" trailing-icon="i-lucide-chevron-down" />
      </UDropdownMenu>
      <UInput
        ref="findBox"
        class="w-55"
        icon="i-lucide-search"
        :model-value="narrowing.search"
        :placeholder="findPlaceholder"
        size="sm"
        @update:model-value="narrow({ search: String($event) })"
      >
        <template #trailing>
          <UButton
            v-if="narrowing.search"
            aria-label="Clear the text"
            class="-me-1.5"
            icon="i-lucide-x"
            size="xs"
            variant="ghost"
            @click="narrow({ search: '' })"
          />
          <UKbd v-else :value="describeShortcut('ctrl_f')" />
        </template>
      </UInput>
    </Teleport>

    <div class="flex min-w-0 flex-1 flex-col">
      <div class="flex h-10 shrink-0 items-center gap-2 border-y border-default px-3">
        <template v-if="said">
          <UIcon class="size-3.5 text-primary" name="i-lucide-check" />
          <b class="font-semibold text-highlighted">{{ said.done }}</b>
          <span v-if="said.from" class="text-dimmed">from {{ said.from }}</span>
          <UButton v-if="said.undo" size="xs" @click="undo">
            Undo <UKbd :value="describeShortcut('ctrl_z')" />
          </UButton>
          <UButton
            aria-label="Close"
            class="ms-auto"
            icon="i-lucide-x"
            size="xs"
            variant="ghost"
            @click="said = undefined"
          />
        </template>
        <template v-else-if="selected.size > 0">
          <b class="font-semibold text-highlighted">
            {{ formatNumber(selected.size) }} of {{ countRows(rowCount) }} selected
          </b>
          <UPopover v-model:open="isSetOpen">
            <UButton
              :color="isSetOpen ? 'primary' : 'neutral'"
              :disabled="!canEdit"
              icon="i-lucide-pen"
              label="Set a field on all"
              size="xs"
              :variant="isSetOpen ? 'soft' : 'outline'"
            />
            <template #content>
              <form class="flex w-79 flex-col gap-2.5 p-3.5" @submit.prevent="setOnSelected">
                <UFormField label="Field" orientation="horizontal" :ui="{ container: 'w-56' }">
                  <USelect
                    class="w-full"
                    :items="plainFields"
                    :model-value="pickedField"
                    @update:model-value="setField = $event"
                  />
                </UFormField>
                <UFormField label="Value" orientation="horizontal" :ui="{ container: 'w-56' }">
                  <UInput v-model="setValue" autofocus class="w-full" />
                </UFormField>
                <div class="flex justify-end gap-2">
                  <UButton label="Cancel" variant="ghost" @click="isSetOpen = false" />
                  <UButton
                    color="primary"
                    :disabled="!pickedField"
                    :label="`Set on ${formatNumber(selected.size)}`"
                    type="submit"
                    variant="solid"
                  />
                </div>
              </form>
            </template>
          </UPopover>
          <UButton
            icon="i-lucide-copy"
            label="Copy"
            size="xs"
            :title="`${describeShortcut('ctrl_c')}: their script, to paste in any Sheet or file`"
            @click="copySelected"
          />
          <UPopover v-model:open="isMoveOpen">
            <UButton
              :disabled="!canEdit"
              icon="i-lucide-file-code"
              label="Move to another file"
              size="xs"
            />
            <template #content>
              <form class="flex w-79 flex-col gap-2.5 p-3.5" @submit.prevent="moveSelected">
                <UFormField help="In the same folder. It is made where there is none." label="File">
                  <UInput
                    v-model="movedName"
                    autofocus
                    class="w-full"
                    placeholder="A file's name"
                  />
                </UFormField>
                <div class="flex justify-end gap-2">
                  <UButton label="Cancel" variant="ghost" @click="isMoveOpen = false" />
                  <UButton
                    color="primary"
                    :disabled="!movedName.trim()"
                    label="Move"
                    type="submit"
                    variant="solid"
                  />
                </div>
              </form>
            </template>
          </UPopover>
          <UButton
            color="error"
            :disabled="!canEdit"
            icon="i-lucide-trash-2"
            label="Delete"
            size="xs"
            variant="soft"
            @click="deleteSelected"
          />
          <UButton
            aria-label="Select none"
            class="ms-auto"
            icon="i-lucide-x"
            size="xs"
            title="Select none"
            variant="ghost"
            @click="selectAll(false)"
          />
        </template>
        <template v-else-if="copied">
          <UIcon class="size-3.5 text-info" name="i-lucide-copy" />
          <b class="font-semibold text-highlighted">
            {{ formatCount(countCells(copied), "cell") }} copied
          </b>
          <span v-if="copied.from" class="text-dimmed">from {{ copied.from }}</span>
          <UButton size="xs" variant="ghost" @click="letGo">
            Let go <UKbd :value="describeShortcut('escape')" />
          </UButton>
        </template>
        <template v-else>
          <b class="font-semibold text-highlighted">
            {{ formatNumber(rowCount) }} of {{ countRows(sheet?.database.count ?? 0) }}
          </b>
          <UButton
            v-for="badge in badges"
            :key="badge.label"
            class="rounded-full"
            :icon="badge.icon"
            :label="badge.label"
            size="xs"
            trailing-icon="i-lucide-x"
            @click="badge.clear"
          />
          <template v-if="sheet?.foundCount && !narrowing.isFoundOnly">
            <UIcon class="size-3.5 text-error" name="i-lucide-triangle-alert" />
            <span>
              <b class="font-semibold text-highlighted">
                {{ formatCount(sheet.foundCount, "finding") }}
              </b>
              in {{ formatNumber(sheet.foundRowCount) }} of {{ countRows(sheet.database.count) }}
            </span>
          </template>
          <UButton
            v-if="rowCount < (sheet?.database.count ?? 0)"
            class="ms-auto"
            :label="`Show all ${formatNumber(sheet?.database.count ?? 0)}`"
            size="xs"
            variant="ghost"
            @click="showAll"
          />
          <UButton
            v-else-if="sheet?.foundCount && !narrowing.isFoundOnly"
            class="ms-auto"
            icon="i-lucide-filter"
            :label="`Show only those ${formatNumber(sheet.foundRowCount)}`"
            size="xs"
            @click="narrow({ isFoundOnly: true })"
          />
        </template>
        <span v-if="block && countCells(block) > 1 && selected.size === 0" class="ms-auto">
          <b class="font-semibold text-highlighted">
            {{ formatCount(countCells(block), "cell") }} picked
          </b>
          <span class="text-dimmed"> on {{ countRows(block.bottom - block.top + 1) }}</span>
        </span>
        <span v-else-if="pickedHint && selected.size === 0" class="ms-auto text-dimmed">
          {{ pickedHint }}
        </span>
      </div>

      <p v-if="error" class="p-4 text-error">{{ formatError(error) }}</p>
      <p v-else-if="sheet && !sheet.database.key" class="p-4 text-dimmed">
        This file defines nothing a Sheet can list.
      </p>
      <UContextMenu v-else :items="blockItems">
        <UTable
          ref="sheetTable"
          class="min-h-0 flex-1 select-none"
          :columns="tableColumns"
          :data="rows"
          :empty="emptyWords"
          :get-row-id="toRowId"
          :loading="asyncStatus === 'loading'"
          :meta="tableMeta"
          sticky="header"
          :ui="{
            base: 'table-fixed',
            th: 'h-8.5 bg-accented px-2 py-0 text-12 font-semibold whitespace-nowrap text-highlighted',
            tr: 'hover:bg-elevated',
            td: 'h-8.75 border-2 border-transparent p-0 text-13',
          }"
          :virtualize="{ estimateSize: ROW_HEIGHT }"
          :watch-options="{ deep: false }"
        >
          <template #tick-header>
            <UCheckbox
              aria-label="Select all"
              :model-value="allTicked"
              @update:model-value="selectAll($event === true)"
            />
          </template>
          <template #tick-cell="{ row: tableRow }">
            <label class="flex h-full cursor-pointer items-center px-2">
              <UCheckbox
                :aria-label="`Select ${nameRow(tableRow.original)}`"
                :model-value="selected.has(tableRow.id)"
                @update:model-value="select(tableRow.original, $event === true)"
              />
            </label>
          </template>
          <template #name-header>
            <span class="inline-block first-letter:uppercase">{{ singularLabel }}</span>
          </template>
          <template #name-cell="{ row: tableRow }">
            <div
              class="group/name flex h-full items-center gap-2 px-2"
              :title="tableRow.original.defining.key"
              @dblclick="emit('showScript', tableRow.original.site)"
              @pointerdown="pickRow(tableRow.index)"
            >
              <img
                v-if="tableRow.original.icon"
                alt=""
                class="size-6.5 shrink-0 object-contain"
                :src="toFileAddress(tableRow.original.icon, 52)"
              />
              <span v-if="tableRow.original.title" class="truncate font-medium text-highlighted">
                {{ tableRow.original.title }}
              </span>
              <span v-else class="truncate font-mono text-12 text-highlighted">
                {{ tableRow.original.defining.key }}
              </span>
              <UButton
                aria-label="Show in the script"
                class="invisible ms-auto group-hover/name:visible"
                icon="i-lucide-code"
                size="xs"
                title="Show in the script (or a double click)"
                variant="ghost"
                @click="emit('showScript', tableRow.original.site)"
              />
            </div>
          </template>
          <template
            v-for="column in shownColumns"
            :key="`${column.field}-header`"
            #[`${column.field}-header`]
          >
            <UPopover
              :open="openedHeading === column.field"
              @update:open="openHeading(column.field, $event)"
            >
              <UButton
                class="-mx-1.5 max-w-full font-semibold"
                :class="{
                  'text-primary': findHeadingIcon(column.field),
                  'bg-primary/15': openedHeading === column.field,
                }"
                :label="column.label"
                size="xs"
                :title="describeColumn(column)"
                :trailing-icon="findHeadingIcon(column.field)"
                variant="ghost"
              />
              <template #content>
                <div class="flex w-56 flex-col gap-1 p-1">
                  <UButton
                    v-for="order in SORT_ORDERS"
                    :key="order.label"
                    class="h-7.5 w-full text-13"
                    :class="{ 'bg-primary/15': isSorted(column.field, order.isDescending) }"
                    :label="order.label"
                    :trailing-icon="
                      isSorted(column.field, order.isDescending) ? 'i-lucide-check' : undefined
                    "
                    :ui="{ trailingIcon: 'ms-auto text-primary' }"
                    variant="ghost"
                    @click="narrow({ sortField: column.field, isDescending: order.isDescending })"
                  />
                  <USeparator />
                  <UInput
                    icon="i-lucide-filter"
                    :model-value="narrowing.filters[column.field]?.value ?? ''"
                    placeholder="Filter by a value"
                    size="sm"
                    @update:model-value="setFilter(column.field, { value: String($event) })"
                  />
                  <UCheckbox
                    class="h-7.5 items-center px-2.5"
                    label="Only where it is set"
                    :model-value="narrowing.filters[column.field]?.isSetOnly ?? false"
                    @update:model-value="setFilter(column.field, { isSetOnly: $event === true })"
                  />
                  <USeparator />
                  <UButton
                    class="h-7.5 w-full text-13"
                    label="Hide this column"
                    variant="ghost"
                    @click="showColumn(column.field, false)"
                  />
                </div>
              </template>
            </UPopover>
          </template>
          <template
            v-for="(column, columnPosition) in shownColumns"
            :key="`${column.field}-cell`"
            #[`${column.field}-cell`]="{ row: tableRow }"
          >
            <div
              class="flex h-full min-w-0 items-center gap-1.5 px-2"
              @click="openCell(tableRow.original, tableRow.original.cells?.[column.field], $event)"
              @dblclick="typeIn(tableRow.index, FIRST_FIELD + columnPosition)"
              @keydown.enter="finishTyping"
              @pointerdown="pickCell(tableRow.index, FIRST_FIELD + columnPosition, $event)"
              @pointerenter="dragOverCell(tableRow.index, FIRST_FIELD + columnPosition, $event)"
            >
              <UInputMenu
                v-if="typed && isTyped(tableRow.original, column.field)"
                v-model="typed.text"
                autofocus
                class="w-full"
                :items="column.choices ?? []"
                mode="autocomplete"
                size="sm"
                :trailing-icon="column.choices ? undefined : ''"
                @blur="writeTyped"
              />
              <WorkbenchEditorGroupSheetCell
                v-else-if="tableRow.original.cells?.[column.field]"
                :cell="tableRow.original.cells[column.field]!"
                :findings="
                  listCellFindings(tableRow.original, tableRow.original.cells[column.field]!)
                "
                :old-value="findOldValue(tableRow.original, column.field)"
              />
            </div>
          </template>
        </UTable>
      </UContextMenu>
    </div>

    <nav
      v-if="sheet?.headings.length"
      aria-label="Headings"
      class="flex w-48 shrink-0 flex-col gap-0.5 overflow-y-auto border-l border-default p-1.5"
    >
      <h2 class="px-2 py-1.5 text-11 font-semibold text-dimmed uppercase">Headings</h2>
      <UButton
        v-for="heading in sheet.headings"
        :key="heading.line"
        :class="{ 'bg-primary/15 text-highlighted': heading.line === shownHeadingLine }"
        :label="heading.title"
        size="xs"
        variant="ghost"
        @click="showHeading(heading)"
      />
    </nav>

    <UPopover
      :open="openedCell !== undefined"
      :reference="openedCell?.element"
      @update:open="closeCell"
    >
      <template #content>
        <div
          class="flex max-h-(--reka-popover-content-available-height) w-113 flex-col overflow-y-auto text-13"
        >
          <p
            v-for="{ line, isFound } in openedLines"
            :key="line.range.startLineNumber"
            class="flex h-6.5 shrink-0 items-center gap-3 px-3.5 font-mono text-12"
          >
            <span :class="isFound ? 'text-error' : 'text-(--syn-field)'">{{ line.key }}</span>
            <span class="ms-auto truncate" :style="{ color: findCategoryColor(line.category) }">
              {{ line.isBlock ? "{ … }" : line.value }}
            </span>
          </p>
          <section
            v-if="openedFindings.length > 0"
            class="flex flex-col gap-2 border-t border-default px-3.5 py-2.5"
          >
            <div v-for="(finding, position) in openedFindings" :key="position">
              <p class="flex items-center gap-2 font-semibold text-highlighted">
                <SeverityIcon :severity="finding.severity" />{{ finding.title }}
              </p>
              <FindingSentence class="text-toned" :sentence="finding.sentence ?? []" />
            </div>
          </section>
          <footer class="border-t border-default px-3.5 py-2.5">
            <UButton
              icon="i-lucide-code"
              label="Show in the script"
              size="xs"
              @click="emit('showScript', openedSite)"
            />
          </footer>
        </div>
      </template>
    </UPopover>
  </div>
</template>
