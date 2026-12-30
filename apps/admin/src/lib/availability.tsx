import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { createEpoch } from "@kongken/account/latest";
import { isAbsent } from "./metro-errors";
import { useSession } from "./session";

/** Whether a service is there to be administered; the states mean what they do for metro (lib/metro.tsx). */
export type Availability = "checking" | "available" | "absent" | "unknown";

/** Whether the menu and the home page may offer the section of a service. */
export const offered = (state: Availability) => state === "available" || state === "unknown";

/** Asks once per signed-in administrator with `role` whether the service behind `probe` is deployed. */
export function availability(role: string, probe: () => Promise<unknown>) {
  const Context = createContext<Availability>("checking");

  function Provider({ children }: { children: ReactNode }) {
    const { session } = useSession();
    const userId = session.status === "signed-in" && session.profile.roles.includes(role) ? session.profile.user.id : "";
    const [state, setState] = useState<Availability>("checking");
    const [reads] = useState(createEpoch);

    useEffect(() => {
      if (userId === "") return;
      setState("checking");
      const current = reads.begin();
      probe().then(
        () => current() && setState("available"),
        (e: unknown) => current() && setState(isAbsent(e) ? "absent" : "unknown"),
      );
      return () => reads.invalidate();
    }, [userId, reads]);

    return <Context.Provider value={userId === "" ? "checking" : state}>{children}</Context.Provider>;
  }

  return { Provider, use: () => useContext(Context) };
}
