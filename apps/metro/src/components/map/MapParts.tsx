import type { ReactNode } from "react";
import { MAP_ATTRIBUTION } from "@kongken/map-core/attribution";
import { WarningCircle } from "@phosphor-icons/react";
import { Button } from "@kongken/ui/button";
import { MAP_KEYBOARD_HELP, MAP_NOTE, mapAriaLabel } from "@/lib/city-map";

export type MapState = "loading" | "ready" | "slow" | "error" | "unsupported";

/** The frame of the geographic map, what it does and does not show, and the credit: the same in every state. */
export function MapFrame({ cityName, state, children }: { cityName: string; state: MapState; children: ReactNode }) {
  return (
    <div data-testid="city-map" data-map-state={state}>
      <div className="overflow-hidden rounded-xl bg-surface-mid shadow-card">
        <div role="group" aria-label={mapAriaLabel(cityName)} aria-describedby="city-map-help" className="relative h-80 w-full md:h-[30rem]" data-testid="city-map-frame">
          {children}
        </div>
      </div>
      <p id="city-map-help" className="sr-only">{MAP_KEYBOARD_HELP}</p>
      <p className="mt-3 text-xs text-on-variant" data-testid="city-map-note">{MAP_NOTE}</p>
      {/* The credit the tiles and data require: on screen while loading, drawn, failed or unsupported. */}
      <p className="mt-1 text-xs text-on-variant" aria-label="地图署名">
        {MAP_ATTRIBUTION.map((link, i) => (
          <span key={link.id}>
            {i > 0 ? " · " : null}
            <a href={link.url} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2 hover:text-ink">{link.text}</a>
          </span>
        ))}
      </p>
    </div>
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
