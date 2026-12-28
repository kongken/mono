import { useCallback, useState } from "react";
import { filtersKey, type DirectoryFilters } from "./directory.ts";
import { addressFilters, addressForm, formFilters, type EntryForm } from "./directory-search.ts";
import type { Route } from "./route.ts";

export interface EntryFormState {
  form: EntryForm;
  setText: (text: string) => void;
  setConditions: (patch: Partial<DirectoryFilters>) => void;
}

/**
 * The airport entry's form, owned by the entry and not by either list: switching the entry between the pilot and the
 * global directory (a re-check, or a directory that stops answering) keeps the reader's draft. It follows the address
 * when the address changes to something else than the form already says (Back, Forward, a link), and is left as the
 * reader typed it when the new address is the form's own submission.
 */
export function useEntryForm(route: Route): EntryFormState {
  const key = filtersKey(addressFilters(route));
  const [form, setForm] = useState<EntryForm>(() => addressForm(route));
  const [followed, setFollowed] = useState(key);
  // The airlines have their own box: their `q` is not this form's.
  if (route.view === "airports" && key !== followed) {
    setFollowed(key);
    if (filtersKey(formFilters(form)) !== key) setForm(addressForm(route));
  }
  const setText = useCallback((text: string) => setForm((f) => ({ ...f, text, keyword: false })), []);
  const setConditions = useCallback((patch: Partial<DirectoryFilters>) => setForm((f) => ({ ...f, conditions: { ...f.conditions, ...patch } })), []);
  return { form, setText, setConditions };
}
