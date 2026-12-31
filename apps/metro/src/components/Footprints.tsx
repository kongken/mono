import { useState, type ReactNode } from "react";
import type { RiddenCity, RiddenLine } from "@kongken/api-client/bff/metro/v1/rider_pb";
import { FOOTPRINT_LABEL, FOOTPRINT_NOTE } from "@/lib/footprint";
import { LazyMap } from "./map/LazyMap";
import { RiddenCities } from "./RiddenCities";
import { ViewTabs, viewPanel } from "./ViewTabs";

type View = "list" | "map";
const views: [View, string][] = [["list", "列表"], ["map", "足迹地图"]];

interface FootprintsProps {
  cities: RiddenCity[];
  /** Per-line controls of the list (the owner's page). */
  action?: (line: RiddenLine) => ReactNode;
}

/**
 * A rider's records as a list and, in a build with a map style address, as a map of the cities. The list is open
 * first, so nothing of the map (its code, style or tiles) is fetched until the reader opens it. A build without the
 * address has the list alone and holds no map code.
 */
export function Footprints(props: FootprintsProps) {
  if (__METRO_MAP_STYLE_URL__ === "") return <RiddenCities {...props} />;
  return <ListAndMap {...props} />;
}

const loadFootprintMap = () => import("./map/FootprintMap");

function ListAndMap({ cities, action }: FootprintsProps) {
  const [view, setView] = useState<View>("list");
  return (
    <>
      <div className="mb-4 flex">
        <ViewTabs id="footprints" aria-label="乘坐记录的显示方式" views={views} value={view} onChange={setView} />
      </div>
      <div {...viewPanel("footprints", view)}>
        {view === "list" ? (
          <RiddenCities cities={cities} action={action} />
        ) : (
          <LazyMap load={loadFootprintMap} props={{ cities }} frame={{ label: FOOTPRINT_LABEL, testId: "footprint-map", note: FOOTPRINT_NOTE }} unaffected="乘坐记录列表" />
        )}
      </div>
    </>
  );
}
