import { useLoad } from "@kongken/mail-core/load";
import { Spinner } from "@/components/Layout";
import { Table } from "@/components/mail";
import { Problem } from "@/components/Problem";
import { mailAdmin } from "@/lib/rpc";

export default function UsagePage() {
  const { state, reload } = useLoad(() => mailAdmin.listDomainUsage({}), []);
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed") return <Problem error={state.error} retry={reload} />;
  return (
    <section aria-label="域名用量" className="grid gap-3">
      <p className="text-sm text-muted-foreground">开通中、停用、到期和已取消但未删除的邮箱都占用名额，只有删除完成才会释放。等待付款的购买也占名额，付款页关闭后释放。上限在服务配置里修改。</p>
      <Table label="域名用量" head={["域名", "已用", "其中等待付款", "上限", "剩余"]}>
        {state.value.domains.map((d) => (
          <tr key={d.domain} className="border-b last:border-0">
            <th scope="row" className="px-3 py-2 font-medium">{d.domain}</th>
            <td className="px-3 py-2">{d.used}</td>
            <td className="px-3 py-2">{d.reserved}</td>
            <td className="px-3 py-2">{d.maxAccounts}</td>
            <td className="px-3 py-2">{Math.max(0, d.maxAccounts - d.used)}</td>
          </tr>
        ))}
      </Table>
    </section>
  );
}
