import { Fragment, useEffect, type ReactNode } from "react";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { goToOzid } from "@/lib/ozid";
import { useSession } from "@/lib/session";
import { Spinner } from "./Layout";

/**
 * Every page needs a signed-in account. Without a session the browser goes to OzID and comes back to the
 * same page; a check that could not be made is shown as that, never as a sign-out. The page is keyed by the
 * account, so nothing of a previous account survives when another one signs in.
 */
export function Gate({ children }: { children: ReactNode }) {
  const { session, refresh } = useSession();
  useEffect(() => {
    if (session.status === "anonymous") goToOzid("login");
  }, [session.status]);
  if (session.status === "loading") return <Spinner />;
  if (session.status === "anonymous") return <Spinner label="正在前往 OzID 登录" />;
  if (session.status === "unavailable")
    return (
      <div className="grid max-w-md gap-4" data-testid="session-unavailable">
        <Notice kind="error">{session.message}。这不代表你已退出登录。</Notice>
        <Button onClick={() => void refresh()}>重试</Button>
      </div>
    );
  return <Fragment key={session.user.id}>{children}</Fragment>;
}
