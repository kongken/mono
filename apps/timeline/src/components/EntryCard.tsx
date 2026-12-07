import {
  Bus,
  FirstAid,
  ForkKnife,
  MapPin,
  PawPrint,
  PencilSimple,
  PersonSimpleRun,
  Scissors,
  ShoppingBag,
  Sparkle,
  Tag,
  Trash,
} from "@phosphor-icons/react";
import type { Entry } from "@kongken/api-client/bff/timeline/v1/timeline_pb";
import type { MediaInfo } from "@kongken/api-client/bff/timeline/v1/media_pb";
import { Attachments } from "@/components/Attachments.tsx";
import { clockLabel, formatAmountCode } from "@/lib/entries.ts";
import { cn } from "@kongken/ui/utils";

/** The record's category as a thin line icon: a known word gets its own glyph, anything else the plain tag. */
function categoryIcon(category: string) {
  const text = category.toLowerCase();
  const props = { size: 14 } as const;
  if (/餐|饭|食|咖啡|tea|吃/.test(text)) return <ForkKnife {...props} />;
  if (/理发|剪|美容/.test(text)) return <Scissors {...props} />;
  if (/宠物|猫|狗/.test(text)) return <PawPrint {...props} />;
  if (/运动|跑步|健身|骑/.test(text)) return <PersonSimpleRun {...props} />;
  if (/清洁|打扫|整理/.test(text)) return <Sparkle {...props} />;
  if (/体检|医|药/.test(text)) return <FirstAid {...props} />;
  if (/交通|出行|打车|地铁/.test(text)) return <Bus {...props} />;
  if (/购物|买/.test(text)) return <ShoppingBag {...props} />;
  return <Tag {...props} />;
}

type EntryCardProps = {
  entry: Entry;
  /**
   * Show the clock time inside the card on every width. The timeline page keeps it in its own column beside the axis
   * from 640px up, so there it is only shown inside the card below that; the Today page has no axis column.
   */
  inlineTime?: boolean;
  /** The title's heading level: h4 under the timeline's day headings, h3 straight under a section heading. */
  headingLevel?: "h3" | "h4";
  onDelete?: (entry: Entry) => void;
  onEdit?: (entry: Entry) => void;
  onRestore?: (entry: Entry) => void;
  onPurge?: (entry: Entry) => void;
  media?: MediaInfo[];
  onMediaDeleted?: (mediaRef: string) => void;
  onMediaError?: (message: string) => void;
};

/**
 * Where a pointer can hover (a mouse), the edit and trash buttons appear on hover or focus; on a touch screen there is
 * no hover to reveal them, so they are always shown.
 */
const iconButton =
  "grid size-8 place-items-center rounded-full text-soft transition-colors pointer-fine:opacity-0 pointer-fine:group-hover:opacity-100 pointer-fine:group-focus-within:opacity-100 focus-visible:opacity-100";

/**
 * One record as a white 26px card: the title (with the clock time before it) and the edit and trash icons on top;
 * category and place as quiet pills with the amount at the right end of the same row (in tabular digits, `CNY 86.00`);
 * then the note, the attachments hanging under it, and the web bookmark last. 恢复 appears on a record in the trash.
 */
export function EntryCard({
  entry,
  inlineTime = false,
  headingLevel: Heading = "h4",
  onDelete,
  onEdit,
  onRestore,
  onPurge,
  media = [],
  onMediaDeleted = () => {},
  onMediaError = () => {},
}: EntryCardProps) {
  const amount = formatAmountCode(entry.amountMinor, entry.currency);
  const timed = entry.time !== "";

  return (
    <article className="group surface flex min-w-0 flex-1 flex-col gap-2 px-5 py-3.5">
      <div className="flex items-start justify-between gap-2">
        <Heading className="min-w-0 text-base leading-6 font-semibold break-words text-ink">
          <span className={cn("tabular mr-2 text-[13px] font-medium text-soft", !inlineTime && "sm:hidden")}>{timed ? clockLabel(entry.time) : "未指定"}</span>
          {entry.title}
        </Heading>
        <div className="flex shrink-0 items-center gap-1">
          {onEdit !== undefined && (
            <button
              type="button"
              onClick={() => onEdit(entry)}
              aria-label={`详情 / 编辑「${entry.title}」`}
              title="详情 / 编辑"
              className={cn(iconButton, "hover:bg-sand hover:text-ink")}
            >
              <PencilSimple size={16} />
            </button>
          )}
          {onDelete !== undefined && (
            <button
              type="button"
              onClick={() => onDelete(entry)}
              aria-label={`把「${entry.title}」移到回收站`}
              title="移到回收站"
              className={cn(iconButton, "hover:bg-danger-tint hover:text-danger")}
            >
              <Trash size={16} />
            </button>
          )}
        </div>
      </div>

      {(entry.category !== "" || entry.location !== "" || amount !== "") && (
        <div className="flex flex-wrap items-center gap-1.5">
          {entry.category !== "" && (
            <span className="inline-flex h-7 items-center gap-1 rounded-full bg-forest-tint px-2.5 text-xs font-medium text-forest">
              {categoryIcon(entry.category)}
              {entry.category}
            </span>
          )}
          {entry.location !== "" && (
            <span className="inline-flex h-7 items-center gap-1 rounded-full bg-sand px-2.5 text-xs text-soft">
              <MapPin size={14} />
              {entry.location}
            </span>
          )}
          {amount !== "" && <span className="tabular ml-auto pl-2 text-sm leading-7 font-bold text-ink">{amount}</span>}
        </div>
      )}

      {entry.note !== "" && <p className="text-sm leading-[22px] whitespace-pre-line text-ink/90">{entry.note}</p>}

      <Attachments items={media} readOnly={entry.deletedAt !== undefined} onDeleted={onMediaDeleted} onError={onMediaError} />

      {entry.url !== "" && (
        <a
          href={entry.url}
          target="_blank"
          rel="noreferrer noopener"
          className="inline-block max-w-full truncate text-xs text-forest underline-offset-4 hover:underline"
        >
          {entry.urlTitle === "" ? entry.url : entry.urlTitle}
        </a>
      )}

      {(onRestore !== undefined || onPurge !== undefined) && (
        <div className="flex items-center gap-2">
          {onRestore !== undefined && (
            <button
              type="button"
              onClick={() => onRestore(entry)}
              className="rounded-full bg-forest-tint px-4 py-1.5 text-[13px] leading-5 font-semibold text-forest transition-colors hover:bg-forest hover:text-white"
            >
              恢复
            </button>
          )}
          {onPurge !== undefined && (
            <button
              type="button"
              onClick={() => onPurge(entry)}
              className="rounded-full px-4 py-1.5 text-[13px] leading-5 font-semibold text-danger transition-colors hover:bg-danger-tint"
            >
              彻底删除
            </button>
          )}
        </div>
      )}
    </article>
  );
}
