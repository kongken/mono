import { useState } from "react";
import type { Purchase } from "@kongken/api-client/bff/mail/v1/purchase_pb";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { useLoad } from "@kongken/mail-core/load";
import { stageOf } from "@kongken/mail-core/status";
import { useChange } from "@/components/Card";
import { Spinner } from "@/components/Layout";
import { day, Problem } from "@/components/mail";
import { Link } from "@/lib/router";
import { purchases } from "@/lib/rpc";
import { purchasePath } from "@/lib/routes.ts";
import { money } from "@/lib/shop.ts";
import { kindLabel, StageBadge } from "./Purchase";

const PAGE = 20;

export default function PurchasesPage() {
  const { state, reload } = useLoad(() => purchases.listPurchases({ pageSize: PAGE }), []);
  return (
    <section className="grid gap-4" aria-labelledby="purchases-title">
      <h1 id="purchases-title" className="text-xl font-semibold">购买记录</h1>
      {state.kind === "loading" ? <Spinner /> : null}
      {state.kind === "failed" ? <Problem error={state.error} retry={reload} /> : null}
      {state.kind === "ready" && state.value.purchases.length === 0 ? <Notice kind="info">还没有购买记录。管理员发放的邮箱不会出现在这里。</Notice> : null}
      {state.kind === "ready" && state.value.purchases.length > 0 ? <List first={state.value.purchases} next={state.value.nextPageToken} /> : null}
    </section>
  );
}

function List({ first, next }: { first: Purchase[]; next: string }) {
  const [more, setMore] = useState<{ list: Purchase[]; next: string }>({ list: [], next });
  const { pending, error, change } = useChange();
  return (
    <>
      <ul className="divide-y rounded-lg border bg-card" data-testid="purchases">
        {[...first, ...more.list].map((p) => (
          <li key={p.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-sm">
            <Link to={purchasePath(p.id)} className="min-w-0 flex-1 basis-56 break-all rounded-sm font-medium text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50">
              {kindLabel(p)} {p.email}
            </Link>
            <span className="text-muted-foreground">{p.years} 年</span>
            <span>{money(p.amountMinor, p.currency)}</span>
            <span className="text-muted-foreground">{day(p.createdAt)}</span>
            <StageBadge stage={stageOf(p.state)} />
          </li>
        ))}
      </ul>
      {error !== undefined ? <Problem error={error} /> : null}
      {more.next ? (
        <div>
          <Button
            type="button"
            variant="outline"
            disabled={pending}
            onClick={() =>
              change("", async () => {
                const res = await purchases.listPurchases({ pageSize: PAGE, pageToken: more.next });
                setMore((cur) => ({ list: [...cur.list, ...res.purchases], next: res.nextPageToken }));
              })
            }
          >
            {pending ? "加载中…" : "加载更多"}
          </Button>
        </div>
      ) : null}
    </>
  );
}
