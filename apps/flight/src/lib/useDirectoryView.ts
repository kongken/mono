import { useBounded } from "./useBounded.ts";

// The global airport directory's view is its own chunk, fetched only when the airport entry actually answers from it.
const loadView = () => import("../components/DirectoryView.tsx").then((module) => module.default);

/**
 * The directory view's own script. It is loaded as state and not through `lazy`: a chunk that fails (offline, or gone
 * after a new release) or hangs must leave the entry on the pilot like every other way the directory cannot be shown,
 * not take the whole page down or load forever.
 */
export function useDirectoryView(wanted: boolean) {
  return useBounded(wanted, loadView);
}
