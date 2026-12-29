import { Link } from "@/lib/router";
import { MAIL_SECTIONS, MAIL_TITLES, mailPathOf, type MailSection } from "@/lib/routes.ts";
import AuditPage from "./AuditPage";
import DomainsPage from "./DomainsPage";
import MailboxesPage from "./MailboxesPage";
import PlansPage from "./PlansPage";
import UsagePage from "./UsagePage";

/** The OzMail administration: one page per section under /mail, the role checked by the gate above it. */
export default function MailPage({ section }: { section: MailSection }) {
  return (
    <div className="grid gap-5">
      <h1 className="text-xl font-semibold">邮箱</h1>
      <MailTabs current={section} />
      {section === "mailboxes" ? <MailboxesPage /> : section === "domains" ? <DomainsPage /> : section === "plans" ? <PlansPage /> : section === "usage" ? <UsagePage /> : <AuditPage />}
    </div>
  );
}

function MailTabs({ current }: { current: MailSection }) {
  return (
    <nav aria-label="邮箱分区" className="flex gap-1 overflow-x-auto border-b text-sm">
      {MAIL_SECTIONS.map((s) => (
        <Link
          key={s}
          to={mailPathOf(s)}
          aria-current={s === current ? "page" : undefined}
          className="-mb-px whitespace-nowrap border-b-2 border-transparent px-3 py-2 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:border-primary aria-[current=page]:font-medium aria-[current=page]:text-foreground"
        >
          {MAIL_TITLES[s]}
        </Link>
      ))}
    </nav>
  );
}
