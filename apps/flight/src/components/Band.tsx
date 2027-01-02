import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { barField } from "@/lib/bar-field";
import type { Go, View } from "@/lib/route";
import { AppLink } from "./AppLink";

// Written out so Tailwind sees each class name; from the crest of a bar down to its foot (lib/bar-field.ts, TONES).
const TONE_FILL = ["fill-pm-band-bar-1", "fill-pm-band-bar-2", "fill-pm-band-bar-3"];

/**
 * The slate band: the one solid block of a page, always around its next "look something up" step (the head of a browse
 * page, the foot of a detail page), with a field of flat bars along its bottom edge. Light crosses the bars once,
 * left to right, when the band first comes into view, when `signal` changes (a search was sent) and when a pointer
 * enters. It never loops, and with reduced motion the bars simply stay at rest.
 */
function Band({ signal, testId, className = "", children }: { signal: string; testId: string; className?: string; children: ReactNode }) {
  const band = useRef<HTMLDivElement>(null);
  const words = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0, room: 0 });
  // The number of crossings so far. Each one mounts fresh beams, which is what starts their animation.
  const [crossing, setCrossing] = useState(0);
  const busy = useRef(false);
  const seen = useRef(false);

  const cross = useCallback(() => {
    busy.current = true;
    setCrossing((n) => n + 1);
  }, []);

  useLayoutEffect(() => {
    const element = band.current;
    const text = words.current;
    if (!element || !text) return;
    const measure = () => {
      const width = element.clientWidth;
      const height = element.clientHeight;
      // What is left under the words is all the bars may use in the middle of the band.
      const room = height - text.offsetTop - text.offsetHeight;
      setSize((old) => (old.width === width && old.height === height && old.room === room ? old : { width, height, room }));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    observer.observe(text);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const element = band.current;
    if (!element) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry?.isIntersecting || seen.current) return;
        seen.current = true;
        observer.disconnect();
        cross();
      },
      { threshold: 0.4 },
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, [cross]);

  const last = useRef(signal);
  useEffect(() => {
    if (last.current === signal) return;
    last.current = signal;
    if (seen.current) cross();
  }, [signal, cross]);

  const field = useMemo(() => barField(size.width, size.height, size.room), [size]);
  return (
    <div
      ref={band}
      data-testid={testId}
      data-crossings={crossing}
      className={`pm-band ${className}`}
      onPointerEnter={() => {
        // A crossing under way is left to finish; the pointer only starts one on a band at rest.
        if (seen.current && !busy.current) cross();
      }}
    >
      <svg aria-hidden className="pointer-events-none absolute inset-0 size-full" data-testid="bar-field">
        {field.rest.map((path, tone) => (
          <path key={tone} d={path} className={TONE_FILL[tone]} />
        ))}
        {crossing > 0 ? (
          <g key={crossing}>
            {field.beams.map((beam, index) => (
              <path
                key={beam.at}
                d={beam.path}
                className="pm-beam"
                style={{ "--beam-at": beam.at } as CSSProperties}
                onAnimationEnd={index === field.beams.length - 1 ? () => (busy.current = false) : undefined}
              />
            ))}
          </g>
        ) : null}
      </svg>
      <div ref={words} className="relative">
        {children}
      </div>
    </div>
  );
}

const SHELL = "mx-auto w-full max-w-(--pm-shell-width) px-(--pm-band-margin)";

/** The head of a browse page. The search card of the page below sits on its bottom edge (App.tsx, --pm-band-overlap). */
export function SearchBand({ view, signal }: { view: View; signal: string }) {
  return (
    <div className={SHELL}>
      <Band signal={signal} testId="search-band" className="px-5 pt-10 pb-[calc(var(--pm-band-overlap)+4.5rem)] text-center sm:pt-14">
        <p className="inline-flex h-7 items-center rounded-chip bg-pm-band-tint px-2.5 text-meta font-medium">只读目录 · 无需登录</p>
        <h1 className="mt-4 text-hero font-semibold">
          从一个代码
          <br />
          {view === "airlines" ? "认出一家航司" : "查清一座机场"}
        </h1>
        <p className="mt-3 text-body text-pm-band-soft">
          {/* Two clauses that break between each other on a narrow screen, never inside a word. */}
          <span className="inline-block">代码、名称和资料来源一次看全；</span>
          <span className="inline-block">没有核对到的内容，页面会直接写明。</span>
        </p>
      </Band>
    </div>
  );
}

const BAND_ACTION = "pm-pressable inline-flex h-(--pm-button-height) items-center justify-center rounded-button px-6 text-button font-semibold no-underline";

/** The foot of a detail page: the way on to the next lookup. */
export function ClosingBand({ view, signal, go }: { view: View; signal: string; go: Go }) {
  const airlines = view === "airlines";
  const other: View = airlines ? "airports" : "airlines";
  return (
    <div className={SHELL}>
      <Band signal={signal} testId="closing-band" className="px-5 pt-12 pb-24 text-center">
        <h2 className="text-hero font-semibold">{airlines ? "还要查别的航司？" : "还要查别的机场？"}</h2>
        <p className="mt-3 text-body text-pm-band-soft">{airlines ? "输入代码或航司名称都可以。" : "输入代码、机场名称或城市都可以。"}</p>
        <div className="mt-6 flex flex-wrap justify-center gap-2.5">
          <AppLink to={{ view }} go={go} className={`${BAND_ACTION} bg-pm-band-action text-pm-band-on-action`}>
            {VIEW_ACTION[view]}
          </AppLink>
          <AppLink to={{ view: other }} go={go} className={`${BAND_ACTION} bg-pm-band-tint text-pm-band-ink`}>
            {VIEW_ACTION[other]}
          </AppLink>
        </div>
      </Band>
    </div>
  );
}

/** What the links to the two lookups are called, the same everywhere they appear. */
export const VIEW_ACTION: Record<View, string> = { airports: "查机场", airlines: "查航司" };
