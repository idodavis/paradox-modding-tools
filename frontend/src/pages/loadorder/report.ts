import { groupBy, sumBy } from "es-toolkit";

import { Severity } from "@internal/facts/models";
import { CheckKind, type CheckCount, type Diagnostic, type Report } from "@services/health/models";

/** Holds how many keys and files a mod shares with another, and how many of them each one wins. */
export interface ModConflicts {
  id: string;
  shared: number;
  won: number;
  lost: number;
}

export interface Overwrite {
  id: string;
  overwritten: number;
  by: string;
}

const CONFLICT_KINDS: (CheckKind | undefined)[] = [
  CheckKind.KindConflict,
  CheckKind.KindSharedLocalization,
];

/** Returns the checks that count against each mod, by its id: its own, and the conflicts it loses. */
export function listModChecks(report: Report): Record<string, CheckCount[]> {
  const lost = (report.conflicts.diagnostics ?? []).flatMap((diagnostic) =>
    listLosers(diagnostic).map((mod) => ({ mod, diagnostic })),
  );
  const lostBy = groupBy(lost, ({ mod }) => mod);

  return Object.fromEntries(
    (report.mods ?? []).map(({ mod, checks }) => [
      mod,
      sumChecks([...(lostBy[mod] ?? []).map(({ diagnostic }) => diagnostic), ...(checks ?? [])]),
    ]),
  );
}

/** Returns the checks that count in a whole report, each with its diagnostics over all mods. */
export function listAllChecks(report: Report): CheckCount[] {
  return sumChecks(
    [report.conflicts, ...(report.mods ?? [])].flatMap(({ checks }) => checks ?? []),
  );
}

/** Returns the mods that a mod has conflicts with, the one it shares most with first. */
export function listModConflicts(report: Report, modId: string): ModConflicts[] {
  const shared = listConflicts(report).flatMap((diagnostic) => {
    const mods = diagnostic.mods ?? [];
    const winner = findWinner(diagnostic);

    return mods.includes(modId)
      ? mods.filter((id) => id !== modId).map((id) => ({ id, winner, count: diagnostic.count }))
      : [];
  });

  return Object.entries(groupBy(shared, ({ id }) => id))
    .map(([id, rows]) => ({
      id,
      shared: sumBy(rows, ({ count }) => count),
      won: sumBy(rows, ({ winner, count }) => (winner === modId ? count : 0)),
      lost: sumBy(rows, ({ winner, count }) => (winner === id ? count : 0)),
    }))
    .sort((first, second) => second.shared - first.shared);
}

/** Returns each pair of mods of which one overwrites the other, the pair with the most first. */
export function listOverwrites(report: Report): Overwrite[] {
  const pairs = listConflicts(report).flatMap((diagnostic) => {
    const by = findWinner(diagnostic);

    return by ? listLosers(diagnostic).map((id) => ({ id, by, count: diagnostic.count })) : [];
  });

  return Object.values(groupBy(pairs, ({ id, by }) => `${id} ${by}`))
    .map((rows) => ({
      id: rows[0].id,
      by: rows[0].by,
      overwritten: sumBy(rows, ({ count }) => count),
    }))
    .sort((first, second) => second.overwritten - first.overwritten);
}

function listConflicts(report: Report): Diagnostic[] {
  return (report.conflicts.diagnostics ?? []).filter(({ kind }) => CONFLICT_KINDS.includes(kind));
}

/** Returns the mod whose copy the game keeps, or undefined where none of them is known to win. */
function findWinner({ mods, sites }: Diagnostic): string | undefined {
  return mods?.find((id) => sites?.some(({ kept, place }) => kept && place.origin === id));
}

/** Returns the mods of a diagnostic of whose copies the game keeps none. */
function listLosers({ mods, sites }: Diagnostic): string[] {
  const kept = new Set(sites?.filter((site) => site.kept).map(({ place }) => place.origin));

  return (mods ?? []).filter((id) => !kept.has(id));
}

/** Returns one row for each check and severity that counts, with its diagnostics added up. */
function sumChecks(rows: CheckCount[]): CheckCount[] {
  const counted = rows.filter(({ severity }) => severity !== Severity.SeverityInfo);

  return Object.values(groupBy(counted, ({ code, severity }) => `${severity} ${code}`)).map(
    (same) => {
      const { code, kind, label, severity } = same[0];

      return { code, kind, label, severity, count: sumBy(same, ({ count }) => count) };
    },
  );
}
