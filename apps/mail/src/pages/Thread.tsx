import { useMemo, useState } from "react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { DownloadSimple, Paperclip } from "@phosphor-icons/react";
import type { Address, Message } from "@kongken/api-client/bff/mail/v1/message_pb";
import { Notice, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { useLoad } from "@kongken/mail-core/load";
import { Spinner } from "@/components/Layout";
import { Problem } from "@/components/mail";
import { FRAME_SANDBOX, frameDocument, hasRemoteImages } from "@/lib/frame.ts";
import { Link } from "@/lib/router";
import { messages, saveFile } from "@/lib/rpc";
import { mailPath } from "@/lib/routes.ts";
import { fileSize } from "@/lib/text.ts";
import { READ_TEXTS } from "./Mail";

const dateFmt = new Intl.DateTimeFormat("zh-CN", { dateStyle: "long", timeStyle: "short" });

/** One conversation. Opening it changes nothing: an unread mail stays unread. */
export default function ThreadView({ mailboxId, threadId }: { mailboxId: string; threadId: string }) {
  const { state, reload } = useLoad(() => messages.getThread({ mailboxId, threadId }), [mailboxId, threadId]);
  const back = <Link to={mailPath(mailboxId)} className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回邮件列表</Link>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.error} retry={reload} texts={READ_TEXTS} />
      </div>
    );
  const { subject, messages: list } = state.value;
  return (
    <div className="grid min-w-0 gap-4">
      {back}
      <h2 className="break-words text-lg font-semibold">{subject || "（无主题）"}</h2>
      {list.map((m, i) => (
        <MessageCard key={m.id} mailboxId={mailboxId} message={m} open={i === list.length - 1 || m.unread} />
      ))}
    </div>
  );
}

const person = (a: Address | undefined) => (!a ? "" : a.name && a.email ? `${a.name} <${a.email}>` : a.name || a.email);
const people = (list: Address[]) => list.map(person).join("、");

function MessageCard({ mailboxId, message: m, open }: { mailboxId: string; message: Message; open: boolean }) {
  // The body of a closed message is not even built.
  const [shown, setShown] = useState(open);
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const save = (path: string, filename: string) =>
    void run(async () => {
      setError(undefined);
      try {
        await saveFile(mailboxId, m.id, path, filename);
      } catch (e) {
        setError(e);
      }
    });
  return (
    <article className="min-w-0 rounded-lg border bg-card" aria-label={`来自 ${person(m.from) || "未知发件人"} 的邮件`}>
      <details open={open} onToggle={(e) => e.currentTarget.open && setShown(true)}>
        <summary className="cursor-pointer rounded-lg px-4 py-3 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
          <span className="break-words text-sm font-medium">{person(m.from) || "（没有发件人）"}</span>
          <span className="ml-2 text-xs text-muted-foreground">{m.date ? dateFmt.format(timestampDate(m.date)) : ""}</span>
          {m.unread ? <span className="ml-2 rounded-full bg-primary px-1.5 text-[11px] text-primary-foreground">未读</span> : null}
        </summary>
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3 border-t px-4 py-3">
          <dl className="grid gap-0.5 break-words text-xs text-muted-foreground">
            {m.to.length > 0 ? <div><dt className="inline">收件人：</dt><dd className="inline">{people(m.to)}</dd></div> : null}
            {m.cc.length > 0 ? <div><dt className="inline">抄送：</dt><dd className="inline">{people(m.cc)}</dd></div> : null}
          </dl>
          {shown ? <Body message={m} /> : null}
          {m.bodyTruncated ? <Notice kind="info">正文太长，没有完整显示。可以下载 .eml 查看全部内容。</Notice> : null}
          {m.attachments.length > 0 ? (
            <ul aria-label="附件" className="flex flex-wrap gap-2">
              {m.attachments.map((a) => (
                <li key={a.id} className="max-w-full">
                  <Button type="button" size="sm" variant="outline" disabled={pending} className="max-w-full" aria-label={`下载 ${a.filename}`} onClick={() => save(`attachments/${encodeURIComponent(a.id)}`, a.filename)}>
                    <Paperclip aria-hidden /> <span className="truncate">{a.filename}</span> <span className="text-muted-foreground">{fileSize(Number(a.size))}</span>
                  </Button>
                </li>
              ))}
            </ul>
          ) : null}
          {error !== undefined ? <Problem error={error} texts={READ_TEXTS} /> : null}
          <div>
            <Button type="button" size="sm" variant="ghost" disabled={pending} onClick={() => save("raw", `${m.subject || "message"}.eml`)}>
              <DownloadSimple aria-hidden /> {pending ? "正在下载…" : "下载 .eml"}
            </Button>
          </div>
        </div>
      </details>
    </article>
  );
}

function Body({ message: m }: { message: Message }) {
  const [remote, setRemote] = useState(false);
  const offers = useMemo(() => hasRemoteImages(m.htmlBody), [m.htmlBody]);
  const srcDoc = useMemo(() => (m.htmlBody ? frameDocument(m.htmlBody, remote) : ""), [m.htmlBody, remote]);
  if (!m.htmlBody) return m.textBody ? <pre className="overflow-x-auto whitespace-pre-wrap break-words font-sans text-sm leading-relaxed">{m.textBody}</pre> : m.bodyTruncated ? null : <p className="text-sm text-muted-foreground">（没有正文）</p>;
  return (
    <div className="grid gap-2">
      {offers && !remote ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted px-3 py-2 text-sm">
          <span className="min-w-0 flex-1">没有加载远程图片。加载后，发件人可能会知道你在什么时候、从哪里打开了这封邮件。</span>
          <Button type="button" size="sm" variant="outline" onClick={() => setRemote(true)}>加载远程图片</Button>
        </div>
      ) : null}
      <iframe key={String(remote)} title="邮件正文" sandbox={FRAME_SANDBOX} referrerPolicy="no-referrer" srcDoc={srcDoc} className="h-[60vh] w-full resize-y rounded-md border bg-white" />
    </div>
  );
}
