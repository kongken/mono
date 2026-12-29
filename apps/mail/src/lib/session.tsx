import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import type { AccountUser } from "@kongken/account/api";
import { classifyAccountError } from "@kongken/account/errors";
import { createEpoch } from "@kongken/account/latest";
import { account, setOwner } from "./rpc";

export type SessionState =
  | { status: "loading" }
  | { status: "signed-in"; user: AccountUser }
  | { status: "anonymous" }
  /** The BFF or usersrv could not answer. Not a sign-out: nothing may be concluded from it. */
  | { status: "unavailable"; message: string };

type Ctx = { session: SessionState; refresh: (quiet?: boolean) => Promise<void>; signOut: () => Promise<void> };

const SessionContext = createContext<Ctx | null>(null);

export const useSession = () => {
  const v = useContext(SessionContext);
  if (!v) throw new Error("SessionProvider missing");
  return v;
};

export function SessionProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<SessionState>({ status: "loading" });
  // Only the newest read counts: an old answer cannot undo a newer one.
  const [reads] = useState(createEpoch);
  const show = useCallback((next: SessionState) => {
    setOwner(next.status === "signed-in" ? next.user.id : undefined);
    setSession(next);
  }, []);

  const refresh = useCallback(
    async (quiet = false) => {
      const current = reads.begin();
      if (!quiet) setSession({ status: "loading" });
      try {
        const profile = await account.me();
        if (current()) show({ status: "signed-in", user: profile.user });
      } catch (e) {
        if (!current()) return;
        if (ConnectError.from(e).code === Code.Unauthenticated) show({ status: "anonymous" });
        // A failed quiet check leaves the screen where it is.
        else if (!quiet) setSession({ status: "unavailable", message: classifyAccountError(e).message });
      }
    },
    [reads, show],
  );

  useEffect(() => {
    void refresh();
    // Another app or tab may have signed this browser in or out: look again when the page comes back.
    const onVisible = () => {
      if (document.visibilityState === "visible") void refresh(true);
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      document.removeEventListener("visibilitychange", onVisible);
      reads.invalidate();
    };
  }, [refresh, reads]);

  const value = useMemo<Ctx>(
    () => ({
      session,
      refresh,
      signOut: async () => {
        await account.logout();
        reads.invalidate();
        show({ status: "anonymous" });
      },
    }),
    [session, refresh, reads, show],
  );
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}
