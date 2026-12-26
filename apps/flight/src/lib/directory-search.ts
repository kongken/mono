import type { DirectoryFilters } from "./directory.ts";
import { classifyCode } from "./search.ts";

/**
 * What the one search box of the airport entry means to the directory: a name or city goes to its keyword condition,
 * and something shaped like a code (three letters, or three or four letters or digits — the same rule the pilot's box
 * has always used) goes to its code condition. The directory's keyword search does not look at codes, so routing it
 * here is what keeps a code typed in the one box working. A code typed in the code field itself always wins.
 */
export function directoryFiltersFromText(text: string, filters: DirectoryFilters): DirectoryFilters {
  const trimmed = text.trim().replace(/\s+/g, " ");
  if (filters.code !== "") return { ...filters, q: trimmed };
  const code = classifyCode(trimmed);
  if (!code) return { ...filters, q: trimmed };
  return { ...filters, q: "", code: code.value, field: code.type };
}
