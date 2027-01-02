import type { ReactNode } from "react";
import { MAP_ATTRIBUTION } from "@kongken/map-core/attribution";
import { MapPin, WarningCircle } from "@phosphor-icons/react";
import { MAP_KEYBOARD_HELP, mapAriaLabel, referencePointNote } from "@/lib/airport-map";
import type { Airport } from "@/lib/airport";
import { LINK_CLASS, SecondaryButton } from "../parts";

export type MapState = "loading" | "ready" | "slow" | "error" | "unsupported";

/** The credit the tiles and data require: always on screen, in every state (loading, ready, errors, no WebGL). */
export function MapAttribution() {
  return (
    <p className="mt-2 text-meta text-pm-secondary" aria-label="地图署名" data-testid="map-attribution">
      {MAP_ATTRIBUTION.map((link, index) => (
        <span key={link.id}>
          {index > 0 ? " · " : null}
          <a href={link.url} target="_blank" rel="noopener noreferrer" className={LINK_CLASS}>
            {link.text}
          </a>
        </span>
      ))}
    </p>
  );
}

/**
 * The map block of the airport page: a heading, the frame (an artwork frame: card radius, 1pt outline, clipped),
 * what the marker is, and the credit. `children` is what fills the frame.
 */
export function MapSection({ airport, state, children }: { airport: Airport; state: MapState; children: ReactNode }) {
  return (
    <section className="pm-paper" aria-label="机场参考点地图" data-testid="airport-map" data-map-state={state}>
      <h2 className="text-section font-medium text-pm-secondary">地图</h2>
      <div className="mt-3 overflow-hidden rounded-card border border-pm-outline bg-pm-tonal" data-testid="airport-map-frame">
        <div role="group" aria-label={mapAriaLabel(airport)} aria-describedby="airport-map-help" className="relative h-(--pm-map-height) w-full">
          {children}
        </div>
      </div>
      <p id="airport-map-help" className="sr-only">
        {MAP_KEYBOARD_HELP}
      </p>
      <p className="mt-3 flex items-start gap-2 text-meta text-pm-secondary" data-testid="map-reference-note">
        <MapPin className="mt-0.5 size-4 shrink-0 text-pm-slate" weight="fill" aria-hidden />
        <span className="min-w-0">{referencePointNote(airport)}</span>
      </p>
      <MapAttribution />
    </section>
  );
}

/** What fills the frame when there is no map to show: why, and, where it could help, a retry. */
export function MapNotice({ title, children, onRetry, alert = false }: { title: string; children?: ReactNode; onRetry?: () => void; alert?: boolean }) {
  return (
    <div
      role={alert ? "alert" : "status"}
      className="absolute inset-0 flex flex-col items-start justify-center gap-2 overflow-y-auto bg-pm-tonal p-5 text-pm-ink"
      data-testid="map-notice"
    >
      <p className="flex items-center gap-2 text-card-head font-semibold text-pm-slate-deep">
        <WarningCircle className="size-5 shrink-0" weight="fill" aria-hidden />
        {title}
      </p>
      {children ? <p className="text-body text-pm-secondary">{children}</p> : null}
      {onRetry ? (
        <SecondaryButton className="mt-1" onClick={onRetry} data-testid="map-retry">
          重试
        </SecondaryButton>
      ) : null}
    </div>
  );
}
