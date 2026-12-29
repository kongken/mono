import { useCallback, useEffect, useState, type FormEvent } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import type { Label, ThreadSummary } from "@kongken/api-client/bff/mail/v1/message_pb";
import { createEpoch } from "@kongken/account/latest";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Input } from "@kongken/ui/input";
import { cn } from "@kongken/ui/utils";
import { useLoad } from "@kongken/mail-core/load";
import { stateOf } from "@kongken/mail-core/status";
import { Spinner } from "@/components/Layout";
import { Problem } from "@/components/mail";
import { MailboxTabs } from "@/components/MailboxTabs";
import { Link } from "@/lib/router";
import { mailboxes, messages } from "@/lib/rpc";
import { mailPath } from "@/lib/routes.ts";
import { labelText, mailDate, READ_UNAUTHORIZED, STATE_HINT } from "@/lib/text.ts";
import ThreadView from "./Thread";

export const READ_TEXTS = { provider_unauthorized: READ_UNAUTHORIZED, not_found: "没有找到这封邮件，它可能已被删除。" };

/** The read-only mailbox: labels, search and a list; a conversation opens in its place and the list stays as it was. */
export default function MailPage({ id, thread }: { id: string; thread: string }) {
  const { state, reload } = useLoad(async () => (await mailboxes.getMailbox({ mailboxId: id })).mailbox!, [id]);
  const back = <Link to="/" className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回我的邮箱</Link>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.error} retry={reload} />
      </div>
    );
  const box = state.value;
  return (
    <div className="grid min-w-0 gap-4">
      {back}
      <h1 className="break-all text-xl font-semibold">{box.email}</h1>
      {box.status === MailboxStatus.ACTIVE ? (
        <>
          <MailboxTabs id={id} current="mail" />
          <div hidden={thread !== ""}>
            <ThreadList mailboxId={id} />
          </div>
          {thread ? <ThreadView key={thread} mailboxId={id} threadId={thread} /> : null}
        </>
      ) : (
        <Notice kind="info">{STATE_HINT[stateOf(box.status)]}</Notice>
      )}
    </div>
  );
}

type Selection = { label: string; query: string };
type View = { kind: "loading" } | { kind: "more" } | { kind: "ready" } | { kind: "failed"; error: unknown };

function ThreadList({ mailboxId }: { mailboxId: string }) {
  const { state: labels } = useLoad(async () => (await messages.listLabels({ mailboxId })).labels, [mailboxId]);
  const [selection, setSelection] = useState<Selection>({ label: "INBOX", query: "" });
  const [draft, setDraft] = useState("");
  const [threads, setThreads] = useState<ThreadSummary[]>([]);
  const [next, setNext] = useState("");
  const [view, setView] = useState<View>({ kind: "loading" });
  const [reads] = useState(createEpoch);

  const load = useCallback(
    async (s: Selection, token = "") => {
      const current = reads.begin();
      setView({ kind: token ? "more" : "loading" });
      try {
        // A search looks through all mail, like Gmail does.
        const res = await messages.listThreads({ mailboxId, labelId: s.query ? "" : s.label, query: s.query, pageToken: token });
        if (!current()) return;
        setThreads((cur) => (token ? [...cur, ...res.threads] : res.threads));
        setNext(res.nextPageToken);
        setView({ kind: "ready" });
      } catch (error) {
        if (current()) setView({ kind: "failed", error });
      }
    },
    [mailboxId, reads],
  );
  useEffect(() => {
    void load(selection);
    return () => reads.invalidate();
  }, [load, selection, reads]);

  const search = (e: FormEvent) => {
    e.preventDefault();
    setSelection((s) => ({ ...s, query: draft.trim() }));
  };
  const choose = (label: string) => {
    setDraft("");
    setSelection({ label, query: "" });
  };
  const list = labels.kind === "ready" ? labels.value : [];
  return (
    <div className="grid gap-4 md:grid-cols-[11rem_minmax(0,1fr)]">
      <Labels labels={list} current={selection.query ? "" : selection.label} onChoose={choose} />
      <div className="grid min-w-0 content-start gap-3">
        <form role="search" className="flex gap-2" onSubmit={search}>
          <Input type="search" aria-label="搜索邮件" placeholder="搜索全部邮件，支持 Gmail 的搜索写法" maxLength={500} value={draft} onChange={(e) => setDraft(e.target.value)} />
          <Button type="submit" variant="outline">搜索</Button>
        </form>
        {selection.query ? (
          <p className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
            <span className="min-w-0 break-words">“{selection.query}”的搜索结果</span>
            <Button type="button" size="sm" variant="ghost" onClick={() => choose(selection.label)}>清除搜索</Button>
          </p>
        ) : null}
        {view.kind === "loading" ? <Spinner /> : null}
        {view.kind === "failed" ? <Problem error={view.error} retry={() => void load(selection)} texts={READ_TEXTS} /> : null}
        {view.kind === "ready" || view.kind === "more" ? (
          threads.length === 0 ? (
            <Notice kind="info">{selection.query ? "没有找到符合的邮件。" : "这里没有邮件。"}</Notice>
          ) : (
            <ul aria-label="邮件列表" className="divide-y overflow-hidden rounded-lg border bg-card">
              {threads.map((t) => (
                <Row key={t.id} mailboxId={mailboxId} thread={t} />
              ))}
            </ul>
          )
        ) : null}
        {next && view.kind !== "loading" && view.kind !== "failed" ? (
          <div>
            <Button type="button" variant="outline" disabled={view.kind === "more"} onClick={() => void load(selection, next)}>
              {view.kind === "more" ? "加载中…" : "加载更多"}
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}

function Labels({ labels, current, onChoose }: { labels: Label[]; current: string; onChoose: (id: string) => void }) {
  const all = [...labels, { id: "", name: "全部邮件", system: false }];
  return (
    <nav aria-label="标签" className="min-w-0">
      <ul className="flex gap-1 overflow-x-auto pb-1 md:grid md:overflow-visible">
        {all.map((l) => (
          <li key={l.id || "all"} className="shrink-0 md:min-w-0">
            <button
              type="button"
              aria-pressed={l.id === current && (l.id !== "" || current === "")}
              onClick={() => onChoose(l.id)}
              className="w-full truncate rounded-md px-3 py-1.5 text-left text-sm text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-pressed:bg-secondary aria-pressed:font-medium aria-pressed:text-secondary-foreground"
            >
              {labelText(l)}
            </button>
          </li>
        ))}
      </ul>
    </nav>
  );
}

function Row({ mailboxId, thread: t }: { mailboxId: string; thread: ThreadSummary }) {
  return (
    <li>
      <Link to={mailPath(mailboxId, t.id)} className="grid gap-0.5 px-3 py-2.5 outline-none hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-inset focus-visible:ring-ring/50">
        <span className="flex items-baseline gap-2">
          <span className={cn("min-w-0 flex-1 truncate text-sm", t.unread && "font-semibold")}>
            {t.senders.join("、") || "（没有发件人）"}
            {t.messageCount > 1 ? <span className="ml-1 font-normal text-muted-foreground">（{t.messageCount}）</span> : null}
          </span>
          {t.unread ? <span className="shrink-0 rounded-full bg-primary px-1.5 text-[11px] leading-4 text-primary-foreground">未读</span> : null}
          <time className="shrink-0 text-xs text-muted-foreground">{t.date ? mailDate(timestampDate(t.date), new Date()) : ""}</time>
        </span>
        <span className={cn("truncate text-sm", t.unread && "font-medium")}>{t.subject || "（无主题）"}</span>
        <span className="truncate text-xs text-muted-foreground">{t.snippet}</span>
      </Link>
    </li>
  );
}
