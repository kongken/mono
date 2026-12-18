// The demand calibration of a city (see "校准" in docs/city-operator/spec.md): finds the demand multiplier at which the
// city's best sites return as much per day as the reference city's (Shanghai, multiplier 1), and prints it.
//   npm run calibrate -w @kongken/city-operator -- hangzhou-hubin-wulin
import { CITIES, DEFAULT_CITY_ID, cityEntry } from "../src/data/cities.ts";
import { decodeCity } from "../src/engine/city.ts";
import { topSiteReturn } from "../src/lib/calibration.ts";

const reference = cityEntry(DEFAULT_CITY_ID)!;
const entry = cityEntry(process.argv[2] ?? "");
if (!entry) throw new Error(`name a city: one of ${CITIES.map((c) => c.id).join(", ")}`);

const at = (demand: number) => topSiteReturn(decodeCity(entry.pack, { areas: entry.areas, demand }));
const target = topSiteReturn(decodeCity(reference.pack, { areas: reference.areas }));
let lo = 0.2;
let hi = 4;
for (let i = 0; i < 60; i++) {
  const mid = (lo + hi) / 2;
  if (at(mid) < target) lo = mid;
  else hi = mid;
}
const demand = (lo + hi) / 2;
console.log(`${reference.id}: top-${10} site return per day ${(target * 100).toFixed(2)}% of the build price (demand 1)`);
console.log(`${entry.id}: ${(at(1) * 100).toFixed(2)}% at demand 1; demand ${demand.toFixed(3)} gives ${(at(demand) * 100).toFixed(2)}%`);
console.log(`registry value (two decimals): ${demand.toFixed(2)} -> ${(at(Number(demand.toFixed(2))) * 100).toFixed(2)}%`);
