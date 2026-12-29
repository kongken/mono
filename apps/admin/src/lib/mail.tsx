import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { createEpoch } from "@kongken/account/latest";
import { isAbsent } from "./metro-errors";
import { mailAdmin } from "./rpc";
import { useSession } from "./session";

/** Whether OzMail is there to be administered; the states mean what they do for metro (lib/metro.tsx). */
export type MailState = "checking" | "available" | "absent" | "unknown";

const MailContext = createContext<MailState>("checking");

export const useMail = () => useContext(MailContext);

export function MailProvider({ children }: { children: ReactNode }) {
  const { session } = useSession();
  const userId = session.status === "signed-in" && session.profile.roles.includes("mail-admin") ? session.profile.user.id : "";
  const [state, setState] = useState<MailState>("checking");
  const [reads] = useState(createEpoch);

  useEffect(() => {
    if (userId === "") return;
    setState("checking");
    const current = reads.begin();
    mailAdmin.listDomainUsage({}).then(
      () => current() && setState("available"),
      (e: unknown) => current() && setState(isAbsent(e) ? "absent" : "unknown"),
    );
    return () => reads.invalidate();
  }, [userId, reads]);

  return <MailContext.Provider value={userId === "" ? "checking" : state}>{children}</MailContext.Provider>;
}

/** Whether the menu and the home page may offer the mail section. */
export const mailOffered = (state: MailState) => state === "available" || state === "unknown";
