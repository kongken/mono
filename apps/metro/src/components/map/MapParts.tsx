import type { ReactNode } from "react";
import { MAP_ATTRIBUTION, type AttributionLink } from "@kongken/map-core/attribution";
import { WarningCircle } from "@phosphor-icons/react";
import { Button } from "@kongken/ui/button";
import { MAP_KEYBOARD_HELP, MAP_NOTE } from "@/lib/city-map";

export type MapState = "loading" | "ready" | "slow" | "error" | "unsupported";

/**
 * The frame of the geographic map, what it does and does not show, and the credit: the same in every state.
 *
 * `note` and `credit` change with the overlay, because the base map and the line network are two different Produced
 * Works: while the network is drawn, its own credit is shown on a line of its own, never merged into the base map's.
 */
export function MapFrame({ label, testId = "city-map", state, note = MAP_NOTE, credit, children }: {
  /** The accessible name of the map. */
  label: string;
  testId?: string;
  state: MapState;
  /** What the map shows and what it does not: the base map's own sentence, or the one for the network. */
  note?: string;
  /** The credit of the line network, when one is drawn; the base map's credit is always shown. */
  credit?: { text: string; url?: string; testId?: string };
  children: ReactNode;
}) {
  return (
    <div data-testid={testId} data-map-state={state}>
      <div className="overflow-hidden rounded-xl bg-surface-mid shadow-card">
        <div role="group" aria-label={label} aria-describedby="city-map-help" className="relative h-80 w-full md:h-[30rem]" data-testid={`${testId}-frame`}>
          {children}
        </div>
      </div>
      <p id="city-map-help" className="sr-only">{MAP_KEYBOARD_HELP}</p>
      <p className="mt-3 text-xs text-on-variant" data-testid={`${testId}-note`}>{note}</p>
      {/* The credits the tiles and the data require: on screen while loading, drawn, failed or unsupported. */}
      <p className="mt-1 text-xs text-on-variant" aria-label="地图署名">
        <CreditLine links={MAP_ATTRIBUTION} />
      </p>
      {credit ? (
        // A separate line, not an extension of the one above: the network is a different Produced Work from the base map.
        <p className="mt-1 text-xs text-on-variant" aria-label="地理线网署名" data-testid={credit.testId ?? "city-map-geo-credit"}>
          {credit.url ? (
            <a href={credit.url} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2 hover:text-ink">{credit.text}</a>
          ) : (
            credit.text
          )}
        </p>
      ) : null}
    </div>
  );
}

function CreditLine({ links }: { links: readonly AttributionLink[] }) {
  return (
    <>
      {links.map((link, i) => (
        <span key={link.id}>
          {i > 0 ? " · " : null}
          <a href={link.url} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2 hover:text-ink">{link.text}</a>
        </span>
      ))}
    </>
  );
}

/** What fills the frame when there is no map to show: why, and, where it could help, a retry. */
export function MapNotice({ title, children, onRetry, alert = false }: { title: string; children?: ReactNode; onRetry?: () => void; alert?: boolean }) {
  return (
    <div role={alert ? "alert" : "status"} className="absolute inset-0 flex flex-col items-start justify-center gap-2 overflow-y-auto bg-surface-mid p-5" data-testid="map-notice">
      <p className="flex items-center gap-2 font-headline text-lg font-bold text-ink">
        {alert ? <WarningCircle className="size-5 shrink-0" weight="fill" aria-hidden /> : null}
        {title}
      </p>
      {children ? <p className="text-sm text-on-variant">{children}</p> : null}
      {onRetry ? <Button variant="outline" className="mt-1" onClick={onRetry} data-testid="map-retry">重试</Button> : null}
    </div>
  );
}

/**
 * The overlay's own state, shown as a strip over the bottom of the map rather than in place of it: the base map stays
 * usable while the network is read, and stays usable if it cannot be read.
 */
export function MapStrip({ children, tone = "info", onRetry, testId }: { children: ReactNode; tone?: "info" | "busy" | "alert"; onRetry?: () => void; testId?: string }) {
  return (
    <div
      // Something still being read is not worth interrupting a screen reader for; what came of it is.
      role={tone === "busy" ? undefined : tone === "alert" ? "alert" : "status"}
      data-testid={testId ?? "city-map-strip"}
      className="absolute inset-x-0 bottom-0 flex flex-wrap items-center gap-x-3 gap-y-2 bg-surface-lowest/95 px-3 py-2 text-xs text-on-surface shadow-float"
    >
      <span className="min-w-0 flex-1">{children}</span>
      {onRetry ? (
        <Button variant="outline" size="sm" className="h-8 shrink-0" onClick={onRetry} data-testid="city-map-geo-retry">重试</Button>
      ) : null}
    </div>
  );
}
