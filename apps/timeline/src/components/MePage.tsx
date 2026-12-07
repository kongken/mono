import type { ReactNode } from "react";
import { CaretRight, FolderOpen, SignOut, Sliders, Trash, User } from "@phosphor-icons/react";
import type { AccountProfile } from "@kongken/account/api";
import type { View } from "@/lib/entries.ts";

type MePageProps = {
  profile: AccountProfile | null;
  signingOut: boolean;
  onSignOut: () => void;
  onOpen: (view: Extract<View, "categories" | "trash" | "settings">) => void;
};

/**
 * 我的: the account card with 退出登录, and the three pages that are not part of the daily loop — 分类管理, 回收站,
 * 设置与 MCP — as a short list of rows. Each opens its own page, with a way back here.
 */
export function MePage({ profile, signingOut, onSignOut, onOpen }: MePageProps) {
  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-col pt-2">
        <h1 className="text-[30px] leading-9 font-bold tracking-tight text-ink">我的</h1>
        <p className="mt-0.5 text-sm text-soft">账号、分类和设置都收在这里。</p>
      </header>

      <section aria-label="账号" className="surface flex items-center gap-3.5 p-5">
        <span className="grid size-12 shrink-0 place-items-center rounded-full bg-forest text-white">
          <User size={22} weight="fill" />
        </span>
        {profile !== null ? (
          <>
            <div className="flex min-w-0 flex-1 flex-col">
              <span className="truncate text-base leading-6 font-semibold text-ink">{profile.user.displayName || "未命名"}</span>
              <span className="text-xs leading-5 text-soft">已同步</span>
            </div>
            <button
              type="button"
              onClick={onSignOut}
              disabled={signingOut}
              className="flex shrink-0 items-center gap-1.5 rounded-full border border-line bg-white px-4 py-2 text-[13px] leading-5 font-semibold text-soft transition-colors hover:bg-danger-tint hover:text-danger disabled:opacity-60"
            >
              <SignOut size={16} />
              退出登录
            </button>
          </>
        ) : (
          <p className="text-sm text-soft">正在读取账号…</p>
        )}
      </section>

      <ul className="surface flex flex-col divide-y divide-line overflow-hidden">
        <Row icon={<FolderOpen size={20} />} title="分类管理" hint="给记录归类，让时间线更好检索。" onClick={() => onOpen("categories")} />
        <Row icon={<Trash size={20} />} title="回收站" hint="删除的记录先放在这里，可以恢复。" onClick={() => onOpen("trash")} />
        <Row icon={<Sliders size={20} />} title="设置与 MCP" hint="访问令牌（PAT）用于 MCP 等外部工具读写你的时间线。" onClick={() => onOpen("settings")} />
      </ul>
    </div>
  );
}

function Row({ icon, title, hint, onClick }: { icon: ReactNode; title: string; hint: string; onClick: () => void }) {
  return (
    <li>
      <button type="button" onClick={onClick} className="flex w-full items-center gap-3.5 px-5 py-4 text-left transition-colors hover:bg-forest-tint/60">
        <span className="grid size-10 shrink-0 place-items-center rounded-full bg-forest-tint text-forest">{icon}</span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="text-[15px] leading-6 font-semibold text-ink">{title}</span>
          <span className="text-xs leading-5 text-soft">{hint}</span>
        </span>
        <CaretRight size={16} className="shrink-0 text-faint" aria-hidden="true" />
      </button>
    </li>
  );
}
