import { useLoad } from "@kongken/mail-core/load";
import { Card, CardState } from "@/components/Card";
import { mailboxes } from "@/lib/rpc";
import { fileSize } from "@/lib/text.ts";

/** What the owner can only look at: aliases and storage. */
export default function InfoCard({ mailboxId }: { mailboxId: string }) {
  const aliases = useLoad(async () => (await mailboxes.listAliases({ mailboxId })).aliases, [mailboxId]);
  const storage = useLoad(() => mailboxes.getStorageUsage({ mailboxId }), [mailboxId]);
  return (
    <Card title="别名与存储">
      <div className="grid gap-1">
        <h3 className="text-sm font-medium">别名</h3>
        <CardState state={aliases.state} retry={aliases.reload}>
          {(list) =>
            list.length === 0 ? (
              <p className="text-sm text-muted-foreground">没有别名。</p>
            ) : (
              <>
                <p className="text-sm text-muted-foreground">发到这些地址的邮件也会进入这个邮箱：</p>
                <ul aria-label="别名" className="grid gap-0.5 break-all text-sm">{list.map((a) => <li key={a}>{a}</li>)}</ul>
              </>
            )
          }
        </CardState>
      </div>
      <div className="grid gap-1 border-t pt-3">
        <h3 className="text-sm font-medium">存储用量</h3>
        <CardState state={storage.state} retry={storage.reload} texts={{ provider_not_ready: "Google 还没有生成这个邮箱的用量报告，新邮箱通常要等两到三天。" }}>
          {(u) => {
            const [used, total] = [Number(u.usedBytes), Number(u.totalBytes)];
            return (
              <div className="grid gap-1.5 text-sm">
                <p>
                  已用 {fileSize(used)}{total > 0 ? `，共 ${fileSize(total)}` : ""}，其中邮件 {fileSize(Number(u.mailBytes))}。
                </p>
                {total > 0 ? <meter aria-label="存储用量" className="w-full" min={0} max={total} high={total * 0.9} value={Math.min(used, total)} /> : null}
                <p className="text-xs text-muted-foreground">Google 每天统计一次，这是 {u.asOf} 的数据。</p>
              </div>
            );
          }}
        </CardState>
      </div>
    </Card>
  );
}
