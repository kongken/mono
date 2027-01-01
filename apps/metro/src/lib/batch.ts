import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import type { FieldProblem } from "./errors.ts";

// The pure part of marking several lines at once (docs/metro/features.md).

type Selectable = Pick<Line, "code" | "name" | "status">;

/** The lines a batch may take: the ones a rider may newly mark and has no record of. A record is only changed one at a time. */
export function selectableLines<T extends Selectable>(lines: readonly T[], recorded: { has(code: string): boolean }, markable: (status: T["status"]) => boolean): T[] {
  return lines.filter((line) => markable(line.status) && !recorded.has(line.code));
}

/** The lines the service refused, by name: it names each by its place in the codes that were sent. */
export function refusedLines(problems: readonly FieldProblem[], sent: readonly string[], lines: readonly Selectable[]): string[] {
  const names = new Map(lines.map((line) => [line.code, line.name]));
  return problems.flatMap(({ field }) => {
    const at = /^line_codes\[(\d+)\]$/.exec(field)?.[1];
    const code = at === undefined ? undefined : sent[Number(at)];
    return code === undefined ? [] : [names.get(code) ?? code];
  });
}

/** What was saved, including the lines another tab had recorded in the meantime, whose records were left as they are. */
export function savedText(added: number, asked: number): string {
  const kept = asked - added;
  if (added === 0) return `这 ${asked} 条线路都已有记录，没有重复添加。`;
  return kept > 0 ? `已标记 ${added} 条线路；另有 ${kept} 条已有记录，保持不变。` : `已标记 ${added} 条线路。`;
}
