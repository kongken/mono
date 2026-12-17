/**
 * A tiny Mapbox Vector Tile writer, just enough for the specs to answer tile requests with buildings of known
 * heights (an empty body is a valid tile with no layers, which is what the other specs use). Protobuf wire format:
 * varints, length-delimited fields, zig-zag coordinates; see the Mapbox Vector Tile specification, version 2.
 */

const varint = (value: number): number[] => {
  const bytes: number[] = [];
  let rest = value;
  while (rest > 127) {
    bytes.push((rest % 128) | 128);
    rest = Math.floor(rest / 128);
  }
  bytes.push(rest);
  return bytes;
};
const zigzag = (value: number) => (value << 1) ^ (value >> 31);
const field = (number: number, wire: number) => varint((number << 3) | wire);
const lengthDelimited = (number: number, bytes: number[]) => [...field(number, 2), ...varint(bytes.length), ...bytes];
const text = (value: string) => [...Buffer.from(value, "utf8")];

export type Building = { x: number; y: number; size: number; properties: Record<string, number | boolean> };

/** A square footprint (tile coordinates 0–4096) with the properties OpenMapTiles puts on a building. */
function polygon(x: number, y: number, size: number): number[] {
  const ring = [
    9, ...varint(zigzag(x)), ...varint(zigzag(y)), // MoveTo
    26, ...varint(zigzag(size)), ...varint(zigzag(0)), ...varint(zigzag(0)), ...varint(zigzag(size)), ...varint(zigzag(-size)), ...varint(zigzag(0)), // LineTo ×3
    15, // ClosePath
  ];
  return ring;
}

/** One `building` layer holding the given footprints. */
export function buildingTile(buildings: Building[]): Buffer {
  const keys: string[] = [];
  const values: number[][] = [];
  const features = buildings.map((building, index) => {
    const tags: number[] = [];
    for (const [key, value] of Object.entries(building.properties)) {
      let k = keys.indexOf(key);
      if (k < 0) k = keys.push(key) - 1;
      const encoded = typeof value === "boolean" ? [...field(7, 0), value ? 1 : 0] : [...field(5, 0), ...varint(value)]; // bool_value, uint_value
      values.push(encoded);
      tags.push(k, values.length - 1);
    }
    const feature = [
      ...field(1, 0), ...varint(index + 1),
      ...lengthDelimited(2, tags.flatMap((tag) => varint(tag))),
      ...field(3, 0), 3, // POLYGON
      ...lengthDelimited(4, polygon(building.x, building.y, building.size)),
    ];
    return lengthDelimited(2, feature);
  });
  const layer = [
    ...lengthDelimited(1, text("building")),
    ...features.flat(),
    ...keys.flatMap((key) => lengthDelimited(3, text(key))),
    ...values.flatMap((value) => lengthDelimited(4, value)),
    ...field(5, 0), ...varint(4096),
    ...field(15, 0), 2,
  ];
  return Buffer.from(lengthDelimited(3, layer));
}
