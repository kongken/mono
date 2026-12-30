import { useState, type ReactNode } from "react";
import { EnvelopeSimple } from "@phosphor-icons/react";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { ozidHome } from "@/lib/ozid";
import { Link, useRoute } from "@/lib/router";
import { DOMAINS_PATH, PLANS_PATH } from "@/lib/routes.ts";
import { useSession } from "@/lib/session";
import { useShopOpen } from "@/lib/shop-context";

export function Layout({ children }: { children: ReactNode }) {
  const { session, signOut } = useSession();
  const page = useRoute().name;
  const onDomains = ["domains", "domain"].includes(page);
  const inShop = ["plans", "plan", "purchases", "purchase"].includes(page);
  const shopOpen = useShopOpen();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const leave = async () => {
    setBusy(true);
    setFailed(false);
    try {
      await signOut();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex min-h-screen flex-col">
      <header className="border-b bg-card">
        <div className="mx-auto flex max-w-5xl items-center gap-3 px-4 py-3">
          <Link to="/" className="flex items-center gap-2 rounded-sm text-lg font-semibold outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
            <EnvelopeSimple className="size-6 text-primary" weight="bold" aria-hidden /> OzMail
          </Link>
          {session.status === "signed-in" ? (
            <div className="ml-auto flex items-center gap-3">
              <a href={ozidHome()} className="max-w-32 truncate rounded-sm text-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50" title="管理 OzID 账号">
                {session.user.displayName}
              </a>
              <Button size="sm" variant="outline" disabled={busy} onClick={() => void leave()}>
                {busy ? "退出中…" : "退出登录"}
              </Button>
            </div>
          ) : null}
        </div>
        {session.status === "signed-in" ? (
          <nav aria-label="主导航" className="mx-auto flex max-w-5xl gap-1 px-4 pb-2 text-sm">
            {[
              { to: "/", label: "我的邮箱", current: !onDomains && !inShop },
              { to: DOMAINS_PATH, label: "自有域名", current: onDomains },
              // Without payments there is nothing to buy, and no way to it either.
              ...(shopOpen ? [{ to: PLANS_PATH, label: "购买", current: inShop }] : []),
            ].map((l) => (
              <Link
                key={l.to}
                to={l.to}
                aria-current={l.current ? "page" : undefined}
                className="rounded-md px-3 py-1.5 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:bg-muted aria-[current=page]:font-medium aria-[current=page]:text-foreground"
              >
                {l.label}
              </Link>
            ))}
          </nav>
        ) : null}
        {failed ? (
          <div className="mx-auto max-w-5xl px-4 pb-3">
            <Notice kind="error">退出登录没有完成，请检查网络后重试。</Notice>
          </div>
        ) : null}
      </header>
      <main className="mx-auto w-full max-w-5xl flex-1 px-4 py-6">{children}</main>
      <footer className="border-t bg-card">
        <p className="mx-auto max-w-5xl px-4 py-3 text-xs text-muted-foreground">邮箱由 Google Workspace 承载。网页只能读信和管理设置，发信请用 Gmail 或其他邮件客户端。</p>
      </footer>
    </div>
  );
}

export function Spinner({ label = "加载中" }: { label?: string }) {
  return (
    <div role="status" className="py-8 text-sm text-muted-foreground">
      {label}…
    </div>
  );
}
