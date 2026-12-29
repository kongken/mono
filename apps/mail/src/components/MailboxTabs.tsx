import { Link } from "@/lib/router";
import { mailboxPath, mailPath } from "@/lib/routes.ts";

/** Reading and settings of one mailbox. */
export function MailboxTabs({ id, current }: { id: string; current: "mail" | "settings" }) {
  const tabs = [
    { key: "mail", to: mailPath(id), label: "邮件" },
    { key: "settings", to: mailboxPath(id), label: "设置" },
  ] as const;
  return (
    <nav aria-label="邮箱" className="flex gap-1 border-b text-sm">
      {tabs.map((t) => (
        <Link
          key={t.key}
          to={t.to}
          aria-current={t.key === current ? "page" : undefined}
          className="-mb-px border-b-2 border-transparent px-3 py-2 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:border-primary aria-[current=page]:font-medium aria-[current=page]:text-foreground"
        >
          {t.label}
        </Link>
      ))}
    </nav>
  );
}
