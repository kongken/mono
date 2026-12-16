import { PencilSimple, Star, Trash, X } from "@phosphor-icons/react";
import { useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import "./Favorites.css";
import {
  coordinateName,
  filterFavorites,
  findByPoint,
  groupsOf,
  MAX_FAVORITES,
  MAX_GROUP,
  MAX_NAME,
  MAX_NOTE,
  persistenceMessage,
  type Favorite,
  type FavoriteFields,
  type GroupFilter,
} from "./lib/favorites.ts";
import type { Pin } from "./lib/pinHash.ts";
import { KIND_LABEL, type Place } from "./lib/places.ts";
import type { Favorites } from "./useFavorites.ts";

const sameFilter = (a: GroupFilter, b: GroupFilter) => a.kind === b.kind && (a.kind !== "group" || (b.kind === "group" && a.name === b.name));

/**
 * The actions row of the picked-place panel: its own buttons (`children`, the copy button) and, beside them, "收藏此地点"
 * while the point is not saved, or "查看收藏夹" once it is, with a line naming the saved place above the row. One row,
 * so the panel is no taller than before and stays clear of the panels stacked with it on a phone. Saving never moves
 * the map or changes the address.
 */
export function SavePlace({
  pin,
  place,
  favorites,
  onSaved,
  onOpenList,
  children,
}: {
  pin: Pin;
  place: Place | null;
  favorites: Favorites;
  onSaved: (name: string, problem: string | null) => void;
  onOpenList: () => void;
  children?: ReactNode;
}) {
  const saved = findByPoint(favorites.items, pin);
  const save = () => {
    const result = favorites.add(pin, place?.name, place?.kind);
    if (!result.ok) {
      onSaved("", result.reason === "full" ? `收藏已满（最多 ${MAX_FAVORITES} 个），请先删除一些。` : "无法收藏这个地点。");
      return;
    }
    onSaved(result.favorite.name, result.saved ? null : persistenceMessage("failed"));
  };
  return (
    <>
      {saved && (
        <p className="fav-saved" data-testid="picked-favorite">
          <Star weight="fill" aria-hidden="true" /> 已收藏：{saved.name}
        </p>
      )}
      <div className="fav-row">
        {children}
        {saved ? (
          <button type="button" className="primary-button" onClick={onOpenList}>
            <Star weight="bold" /> 查看收藏夹
          </button>
        ) : (
          <button type="button" className="primary-button" onClick={save}>
            <Star weight="bold" /> 收藏此地点
          </button>
        )}
      </div>
    </>
  );
}

/** The list of saved places: go back to one, rename it, add a note, file it under a group, delete it. */
export function FavoritesPanel({ favorites, onGo, onClose }: { favorites: Favorites; onGo: (favorite: Favorite) => void; onClose: () => void }) {
  const { items, persistence, skipped } = favorites;
  const root = useRef<HTMLElement>(null);
  const [filter, setFilter] = useState<GroupFilter>({ kind: "all" });
  const groups = groupsOf(items);
  const ungrouped = items.filter((item) => item.group === "").length;
  // A filter whose group has just emptied (the last place moved or deleted) falls back to everything.
  const effective: GroupFilter =
    (filter.kind === "group" && !groups.some((group) => group.name === filter.name)) || (filter.kind === "none" && ungrouped === 0) ? { kind: "all" } : filter;
  // Newest first: what was just saved is at the top.
  const shown = filterFavorites(items, effective).reverse();
  const problem = persistenceMessage(persistence, skipped);

  const keyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape" && !event.nativeEvent.isComposing) onClose();
  };

  return (
    <section ref={root} className="panel favorites" aria-label="收藏的地点" tabIndex={-1} onKeyDown={keyDown}>
      <div className="panel-head">
        <strong>收藏的地点（{items.length}）</strong>
        <button type="button" className="icon-button small" aria-label="关闭收藏夹" onClick={onClose}>
          <X weight="bold" />
        </button>
      </div>
      {problem && (
        <p className="fav-problem" role="alert">
          {problem}
        </p>
      )}
      {items.length === 0 ? (
        <p className="hint" data-testid="favorites-empty">
          还没有收藏。点地图或搜索一个城市、机场，在“所选位置”面板里点“收藏此地点”。
        </p>
      ) : (
        <>
          {groups.length > 0 && (
            <div className="fav-filter" role="group" aria-label="按分组筛选">
              {(
                [
                  { filter: { kind: "all" }, label: "全部", count: items.length },
                  ...(ungrouped > 0 && ungrouped < items.length ? [{ filter: { kind: "none" }, label: "未分组", count: ungrouped }] : []),
                  ...groups.map((group) => ({ filter: { kind: "group", name: group.name }, label: group.name, count: group.count })),
                ] as { filter: GroupFilter; label: string; count: number }[]
              ).map((choice) => (
                <button key={`${choice.filter.kind}:${"name" in choice.filter ? choice.filter.name : ""}`} type="button" aria-pressed={sameFilter(effective, choice.filter)} onClick={() => setFilter(choice.filter)}>
                  {choice.label}（{choice.count}）
                </button>
              ))}
            </div>
          )}
          <ul className="fav-list">
            {shown.map((favorite) => (
              <FavoriteRow key={favorite.id} favorite={favorite} favorites={favorites} onGo={onGo} onGone={() => root.current?.focus()} />
            ))}
          </ul>
        </>
      )}
      <p className="hint">收藏只保存在这个浏览器里，不会上传。清除站点数据或换浏览器后不会保留。</p>
    </section>
  );
}

function FavoriteRow({ favorite, favorites, onGo, onGone }: { favorite: Favorite; favorites: Favorites; onGo: (favorite: Favorite) => void; onGone: () => void }) {
  const [mode, setMode] = useState<"view" | "edit" | "delete">("view");
  const editButton = useRef<HTMLButtonElement>(null);

  if (mode === "edit") {
    return (
      <li className="fav-item" data-testid="favorite">
        <EditForm
          favorite={favorite}
          favorites={favorites}
          onDone={() => {
            setMode("view");
            // The row is drawn again with its button; focus goes back to it.
            requestAnimationFrame(() => editButton.current?.focus());
          }}
        />
      </li>
    );
  }

  return (
    <li className="fav-item" data-testid="favorite">
      <button type="button" className="fav-go" aria-label={`回到地图：${favorite.name}`} onClick={() => onGo(favorite)}>
        <span className="fav-name">
          {favorite.kind && <span className="result-kind">{KIND_LABEL[favorite.kind]}</span>}
          {favorite.name}
        </span>
        <span className="fav-meta">
          {coordinateName(favorite)}
          {favorite.group && <span className="fav-group">{favorite.group}</span>}
        </span>
        {favorite.note && <span className="fav-note">{favorite.note}</span>}
      </button>
      {mode === "delete" ? (
        <div className="fav-confirm" role="group" aria-label={`删除 ${favorite.name}`}>
          <span>删除“{favorite.name}”？</span>
          <button
            type="button"
            className="primary-button"
            onClick={() => {
              favorites.remove(favorite.id);
              onGone();
            }}
          >
            确认删除
          </button>
          <button type="button" className="text-button" onClick={() => setMode("view")}>
            取消
          </button>
        </div>
      ) : (
        <div className="fav-actions">
          <button ref={editButton} type="button" className="icon-button small" aria-label={`编辑 ${favorite.name}`} title="改名、备注、分组" onClick={() => setMode("edit")}>
            <PencilSimple weight="bold" />
          </button>
          <button type="button" className="icon-button small" aria-label={`删除 ${favorite.name}`} title="删除" onClick={() => setMode("delete")}>
            <Trash weight="bold" />
          </button>
        </div>
      )}
    </li>
  );
}

function EditForm({ favorite, favorites, onDone }: { favorite: Favorite; favorites: Favorites; onDone: () => void }) {
  const id = useId();
  const [fields, setFields] = useState<FavoriteFields>({ name: favorite.name, note: favorite.note, group: favorite.group });
  const [problem, setProblem] = useState<{ field: keyof FavoriteFields; message: string } | null>(null);
  const refs = { name: useRef<HTMLInputElement>(null), note: useRef<HTMLTextAreaElement>(null), group: useRef<HTMLInputElement>(null) };
  const groups = groupsOf(favorites.items);

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const result = favorites.update(favorite.id, fields);
    if (!result.ok) {
      if (result.reason === "invalid") {
        setProblem({ field: result.field, message: result.message });
        refs[result.field].current?.focus();
      } else onDone();
      return;
    }
    onDone();
  };

  const keyDown = (event: KeyboardEvent<HTMLFormElement>) => {
    // Escape closes the edit, not the whole list; one that belongs to an input method is left alone.
    if (event.key === "Escape" && !event.nativeEvent.isComposing) {
      event.stopPropagation();
      onDone();
    }
  };

  const change = (field: keyof FavoriteFields, value: string) => {
    setFields((current) => ({ ...current, [field]: value }));
    setProblem(null);
  };
  const invalid = (field: keyof FavoriteFields) => problem?.field === field;

  return (
    <form className="fav-edit" aria-label={`编辑 ${favorite.name}`} noValidate onSubmit={submit} onKeyDown={keyDown}>
      <label htmlFor={`${id}-name`}>名称</label>
      <input ref={refs.name} id={`${id}-name`} type="text" autoFocus autoComplete="off" maxLength={MAX_NAME * 2} value={fields.name} aria-invalid={invalid("name")} onChange={(event) => change("name", event.target.value)} />
      <label htmlFor={`${id}-group`}>分组（可留空）</label>
      <input
        ref={refs.group}
        id={`${id}-group`}
        type="text"
        list={`${id}-groups`}
        autoComplete="off"
        maxLength={MAX_GROUP * 2}
        placeholder="如：想去、美食、出差"
        value={fields.group}
        aria-invalid={invalid("group")}
        onChange={(event) => change("group", event.target.value)}
      />
      <datalist id={`${id}-groups`}>
        {groups.map((group) => (
          <option key={group.name} value={group.name} />
        ))}
      </datalist>
      <label htmlFor={`${id}-note`}>备注（可留空）</label>
      <textarea ref={refs.note} id={`${id}-note`} rows={3} maxLength={MAX_NOTE * 2} value={fields.note} aria-invalid={invalid("note")} onChange={(event) => change("note", event.target.value)} />
      {problem && (
        <p className="fav-problem" role="alert">
          {problem.message}
        </p>
      )}
      <div className="fav-edit-actions">
        <button type="submit" className="primary-button">
          保存
        </button>
        <button type="button" className="text-button" onClick={onDone}>
          取消
        </button>
      </div>
    </form>
  );
}
