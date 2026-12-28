import { EMPTY_FILTERS, normalizeFilters, type DirectoryFilters } from "./directory.ts";
import type { Route } from "./route.ts";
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

/** The airport entry's form: the one box, and the conditions only the directory understands. */
export interface EntryForm {
  text: string;
  /** The text is a keyword although it is shaped like a code ("按名称或城市再找一次"); typing in the box clears it. */
  keyword: boolean;
  /** `q` is unused here (the box is `text`); `code` is only what the code field itself holds. */
  conditions: DirectoryFilters;
}

/** The conditions the form asks for as it stands. */
export function formFilters({ text, keyword, conditions }: EntryForm): DirectoryFilters {
  return normalizeFilters(keyword ? { ...conditions, q: text } : directoryFiltersFromText(text, conditions));
}

type Address = Pick<Route, "q" | "directory">;

/**
 * The conditions an address asks the directory for. A bare `?q=` is the one box, so it is read exactly as if it had
 * been typed there; an address with the directory's own parameters already says which condition is which.
 */
export function addressFilters({ q, directory }: Address): DirectoryFilters {
  return directory?.filters ?? formFilters({ text: q, keyword: false, conditions: EMPTY_FILTERS });
}

/**
 * The form that stands for an address, so that `formFilters(addressForm(a))` is `addressFilters(a)`. A code the box
 * itself would have produced goes back into the box and not into the code field: left in the field it would silently
 * narrow whatever is typed in the box next.
 */
export function addressForm({ q, directory }: Address): EntryForm {
  if (!directory) return { text: q, keyword: false, conditions: EMPTY_FILTERS };
  const { filters } = directory;
  const code = classifyCode(filters.code);
  if (filters.q === "" && code && code.type === filters.field) {
    return { text: filters.code, keyword: false, conditions: { ...filters, code: "", field: "any" } };
  }
  const keyword = filters.code === "" && classifyCode(filters.q) !== null;
  return { text: filters.q, keyword, conditions: { ...filters, q: "" } };
}
