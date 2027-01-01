import { useRef, useState } from "react";
import { Code } from "@connectrpc/connect";
import { catalog } from "@/lib/rpc";
import { refusedLines, savedText, selectableLines } from "@/lib/batch";
import { asConnectError, describeError, fieldProblems } from "@/lib/errors";
import { formatKm, httpsOnly } from "@/lib/format";
import { cityPosition } from "@/lib/city-map";
import { markable } from "@/lib/status";
import { useAsync } from "@/lib/useAsync";
import { Link } from "@/lib/router";
import { cn } from "@kongken/ui/utils";
import { Button } from "@kongken/ui/button";
import { Input } from "@kongken/ui/input";
import { regionLabel } from "@kongken/metro-core/catalog";
import { formations, matchesFormation, matchesLine, type Formation } from "@/lib/discovery";
import { Alert, Eyebrow, Spinner, Stat } from "@/components/extras";
import { BatchBar } from "@/components/BatchBar";
import { container } from "@/components/Layout";
import { LineCard } from "@/components/LineCard";
import { RideEditor } from "@/components/RideEditor";
import { FilterChips } from "@/components/FilterChips";
import { CityMaps } from "@/components/map/CityMaps";
import NotFound from "./NotFound";
import { useRides } from "./useRides";

type Filter = "all" | "ridden" | "todo";

export default function CityPage({ slug }: { slug: string }) {
  const [res] = useAsync(() => catalog.getCity({ slug }), [slug]);
  const rides = useRides();
  const [filter, setFilter] = useState<Filter>("all");
  const [formation, setFormation] = useState<Formation>("all");
  const [query, setQuery] = useState("");
  // The line a reader picked on the map: its card is brought into view and the map keeps it highlighted.
  const [picked, setPicked] = useState<string | null>(null);
  // The lines picked to be marked together, or null outside that mode. The page starts over for another account.
  const [batch, setBatch] = useState<ReadonlySet<string> | null>(null);
  const [saving, setSaving] = useState(false);
  const [batchError, setBatchError] = useState<string>();
  const [saved, setSaved] = useState<string>();
  const batchButton = useRef<HTMLButtonElement>(null);
  const savedNote = useRef<HTMLParagraphElement>(null);
  if (res.status === "loading") return <div className={container}><Spinner /></div>;
  if (res.status === "error") {
    if (asConnectError(res.error).code === Code.NotFound) return <NotFound what="城市" />;
    return <div className={`${container} py-8`}><Alert>{describeError(res.error)}</Alert></div>;
  }
  const { city, lines } = res.value;
  if (!city) return <NotFound what="城市" />;
  const header = city.headerImages.map(httpsOnly).find(Boolean);
  const riddenHere = rides.signedIn ? lines.filter((l) => rides.codes.has(l.code)).length : 0;
  // The map's ride set: the reader's records, but only when they touch this city. A signed-in reader with no record
  // here sees the whole network at full strength, exactly as a visitor does, rather than a faded city.
  const mapRides = rides.ready && riddenHere > 0 ? rides.codes : null;
  const shown = lines.filter((l) => (filter === "all" || !rides.ready || rides.codes.has(l.code) === (filter === "ridden")) && matchesFormation(l, formation) && matchesLine(l, query));
  // Lines that can be picked, of the whole city and of what the filters show. A pick that got its record some other way
  // (the map's editor) is no longer one.
  const selectable = rides.ready ? selectableLines(lines, rides.codes, markable) : [];
  const shownSelectable = selectableLines(shown, rides.codes, markable);
  const chosen = batch ? selectable.filter((l) => batch.has(l.code)).map((l) => l.code) : [];
  const allShown = shownSelectable.length > 0 && shownSelectable.every((l) => batch?.has(l.code));
  const toggle = (codes: string[], on: boolean) => setBatch((current) => {
    const next = new Set(current);
    for (const code of codes) if (on) next.add(code); else next.delete(code);
    return next;
  });
  const startBatch = () => { setBatch(new Set()); setBatchError(undefined); setSaved(undefined); };
  const leaveBatch = () => { setBatch(null); setBatchError(undefined); batchButton.current?.focus(); };
  const saveBatch = async (year: number | undefined) => {
    if (saving || chosen.length === 0) return;
    setSaving(true);
    setBatchError(undefined);
    try {
      const added = await rides.markMany(chosen, year);
      setSaved(savedText(added, chosen.length));
      setBatch(null);
      // The bar goes with the mode, and the button that opened it may be gone too; the focus goes to what was done.
      requestAnimationFrame(() => savedNote.current?.focus());
    } catch (e) {
      const refused = refusedLines(fieldProblems(e), chosen, lines);
      setBatchError(refused.length > 0 ? `这些线路现在不能标记，整批都没有保存：${refused.join("、")}。取消选择它们后可以再试。` : `没有保存成功：${describeError(e)}`);
    } finally {
      setSaving(false);
    }
  };
  const filters: [Filter, string][] = [["all", "全部"], ["ridden", "已坐过"], ["todo", "未坐过"]];
  // A line picked on the map brings its card into view; picking it again (or closing the bar) lets it go. A card the
  // current filter hides is not scrolled to, because there is nothing there to show.
  const pick = (code: string | null) => {
    setPicked((current) => (current === code ? null : code));
    if (!code) return;
    requestAnimationFrame(() => document.querySelector(`[data-testid="line-${CSS.escape(code)}"]`)?.scrollIntoView({ block: "center", behavior: "smooth" }));
  };
  return (
    <>
      <section className="relative overflow-hidden bg-deep text-white">
        {header ? <img src={header} alt="" className="absolute inset-0 size-full object-cover opacity-40" /> : null}
        <div className="absolute inset-0 bg-gradient-to-t from-deep via-deep/70 to-deep/30" aria-hidden />
        <div className={`${container} relative flex min-h-56 flex-col justify-end gap-3 pt-10 pb-8 md:min-h-72`}>
          <nav aria-label="位置" className="font-code text-xs tracking-wider text-white/70">
            <Link to="/" className="underline-offset-2 hover:underline">城市</Link> / {city.name}
          </nav>
          <h1 className="font-headline text-4xl font-bold tracking-tight md:text-6xl">{city.name}</h1>
          {city.region ? <p className="text-sm text-white/80">{regionLabel(city.region)}</p> : null}
        </div>
      </section>

      <div className={`${container} py-6 md:py-10`}>
        <div className="-mt-12 mb-8 grid gap-3 sm:grid-cols-2 lg:grid-cols-[1fr_1fr_1.4fr] relative">
          <Stat label="运营线路" value={res.value.totalLines} unit="条" />
          <Stat label="总里程" value={formatKm(res.value.totalLengthKm)} />
          {rides.signedIn ? (
            <div className="rounded-xl bg-brand-container p-4 text-on-brand-container shadow-card sm:col-span-2 lg:col-span-1">
              <Eyebrow className="text-on-brand-container/80">我在这座城市</Eyebrow>
              <div className="mt-2 flex items-baseline gap-1.5">
                <span className="num font-headline text-3xl leading-none font-bold sm:text-4xl">{rides.ready ? riddenHere : "—"}</span>
                <span className="text-sm font-semibold">/ {lines.length} 条已坐过</span>
              </div>
              {rides.ready ? <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-white/60" role="img" aria-label={`已坐过 ${riddenHere} 条，共 ${lines.length} 条`}>
                <div className="h-full rounded-full bg-brand" style={{ width: `${lines.length ? (riddenHere / lines.length) * 100 : 0}%` }} />
              </div> : <p role="status" className="mt-3 text-sm">{rides.error ? "足迹未加载，可以重试。" : "正在加载足迹…"}</p>}
            </div>
          ) : (
            <div className="rounded-xl bg-surface-lowest p-4 shadow-card sm:col-span-2 lg:col-span-1">
              <Eyebrow>我的足迹</Eyebrow>
              <p className="mt-2 text-sm text-on-variant">登录后，点击线路上的「标记坐过」即可记录你的乘坐。</p>
            </div>
          )}
        </div>

        {rides.error ? <Alert className="mb-4">{rides.error} <Button variant="outline" size="sm" onClick={rides.retry}>重新加载足迹</Button></Alert> : null}
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="font-headline text-2xl font-bold text-ink">线路</h2>
            {batch || selectable.length > 0 ? (
              <Button ref={batchButton} variant="outline" className="min-h-11 rounded-full" disabled={saving} onClick={batch ? leaveBatch : startBatch}>{batch ? "退出批量标记" : "批量标记"}</Button>
            ) : null}
          </div>
          {rides.ready && lines.length > 0 ? (
            <div role="group" aria-label="筛选线路" className="flex gap-1 rounded-full bg-surface-high p-1">
              {filters.map(([key, label]) => (
                <button
                  key={key}
                  type="button"
                  aria-pressed={filter === key}
                  onClick={() => setFilter(key)}
                  className={cn("min-h-11 rounded-full px-3.5 py-2 text-sm font-semibold transition-colors", filter === key ? "bg-deep text-white" : "text-on-variant hover:text-ink")}
                >
                  {label}
                </button>
              ))}
            </div>
          ) : null}
        </div>
        <div className="mb-6 grid items-end gap-4 xl:grid-cols-[1fr_18rem]">
          <div className="grid gap-2">
            <span className="text-sm font-semibold text-on-variant">列车编组</span>
            <FilterChips label="筛选编组" value={formation} options={formations} onChange={setFormation} />
          </div>
          <label className="grid gap-2 text-sm font-semibold text-on-variant">搜索线路或站点
            <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="例如：2号线、浦东国际机场" className="h-11 bg-surface-lowest text-base" />
          </label>
        </div>
        {saved ? <p ref={savedNote} tabIndex={-1} className="mb-4 rounded-lg bg-brand-container px-3 py-2.5 text-sm font-semibold text-on-brand-container" data-testid="batch-saved">{saved}</p> : null}
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
          <p role="status" className="text-sm text-on-variant">显示 {shown.length} / {lines.length} 条线路</p>
          {batch && shownSelectable.length > 0 ? (
            <Button variant="outline" className="min-h-11 rounded-full" disabled={saving} onClick={() => toggle(shownSelectable.map((l) => l.code), !allShown)}>
              {allShown ? `取消选择当前显示的 ${shownSelectable.length} 条` : `全选当前显示的 ${shownSelectable.length} 条`}
            </Button>
          ) : null}
        </div>
        {lines.length === 0 ? (
          <p className="text-sm text-on-variant">这个城市暂时没有运营线路。</p>
        ) : shown.length === 0 ? (
          <div className="grid justify-items-start gap-3 rounded-xl bg-surface-lowest p-6 shadow-card">
            <p className="text-sm text-on-variant">没有符合当前筛选条件的线路。</p>
            <Button variant="outline" onClick={() => { setFilter("all"); setFormation("all"); setQuery(""); }}>重置筛选条件</Button>
          </div>
        ) : (
          <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {shown.map((l) => (
              <LineCard
                key={l.code}
                line={l}
                ridden={rides.ready ? rides.codes.has(l.code) : undefined}
                riddenYear={rides.records?.get(l.code)}
                onEdit={rides.edit}
                busy={rides.disabled || saving}
                selected={picked === l.code}
                batch={batch ? { picked: chosen.includes(l.code), onToggle: () => toggle([l.code], !chosen.includes(l.code)) } : undefined}
              />
            ))}
          </ul>
        )}
        {batch ? (
          <BatchBar count={chosen.length} hidden={chosen.filter((code) => !shown.some((l) => l.code === code)).length} error={batchError} busy={saving} onSave={(year) => void saveBatch(year)} onCancel={leaveBatch} />
        ) : null}
        <CityMaps
          key={city.slug}
          cityName={city.name}
          slug={city.slug}
          schematic={httpsOnly(city.mapSvgUrl)}
          position={cityPosition(city)}
          lines={lines}
          ridden={mapRides}
          riddenYearOf={(code) => rides.records?.get(code)}
          filter={filter}
          onOpenLine={rides.edit}
          selected={picked}
          onSelect={pick}
        />
      </div>
      {rides.editing ? <RideEditor key={rides.editing.code} line={rides.editing} year={rides.records?.get(rides.editing.code)} ridden={rides.codes.has(rides.editing.code)} onSave={rides.save} onRemove={rides.remove} onClose={rides.close} /> : null}
    </>
  );
}
