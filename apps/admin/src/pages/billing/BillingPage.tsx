import { Link } from "@/lib/router";
import { BILLING_SECTIONS, BILLING_TITLES, billingPathOf, type BillingSection } from "@/lib/routes.ts";
import BillingAuditPage from "./BillingAuditPage";
import PaymentsPage from "./PaymentsPage";

/** The payment administration: one page per section under /billing, the role checked by the gate above it. */
export default function BillingPage({ section }: { section: BillingSection }) {
  return (
    <div className="grid gap-5">
      <h1 className="text-xl font-semibold">支付</h1>
      <nav aria-label="支付分区" className="flex gap-1 overflow-x-auto border-b text-sm">
        {BILLING_SECTIONS.map((s) => (
          <Link
            key={s}
            to={billingPathOf(s)}
            aria-current={s === section ? "page" : undefined}
            className="-mb-px whitespace-nowrap border-b-2 border-transparent px-3 py-2 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:border-primary aria-[current=page]:font-medium aria-[current=page]:text-foreground"
          >
            {BILLING_TITLES[s]}
          </Link>
        ))}
      </nav>
      {section === "payments" ? <PaymentsPage /> : <BillingAuditPage />}
    </div>
  );
}
