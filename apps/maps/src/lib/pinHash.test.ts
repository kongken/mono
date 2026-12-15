import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_VIEW, formatMapHash, MAX_LATITUDE, parseMapHash, sameView, viewFromHash, type MapView } from "./mapHash.ts";
import { formatPin, formatShareHash, parsePinHash, snapPin } from "./pinHash.ts";

const VIEWS: MapView[] = [DEFAULT_VIEW, { zoom: 0, lat: 0, lng: 0 }, { zoom: 3.53, lat: 26.35, lng: 119.96 }, { zoom: 9.5, lat: 39.9, lng: 116.4 }, { zoom: 14, lat: -41.2865, lng: 174.7762 }, { zoom: 22, lat: 85, lng: -179.99 }];
const PINS = [
  { lat: 26.345678, lng: 119.96 },
  { lat: 0, lng: 0 },
  { lat: -33.86882, lng: 151.20929 },
  { lat: MAX_LATITUDE, lng: 180 },
  { lat: -MAX_LATITUDE, lng: -180 },
  { lat: 26.0745080001, lng: 119.296494999 },
];

test("without a pin the link is exactly the view link it always was", () => {
  for (const view of VIEWS) assert.equal(formatShareHash(view, null), formatMapHash(view));
  assert.equal(formatShareHash({ zoom: 3.53, lat: 26.35, lng: 119.96 }, null), "#map=3.53/26.35/119.96");
});

test("a pin follows the view as a separate parameter", () => {
  assert.equal(formatShareHash({ zoom: 9.5, lat: 39.9, lng: 116.4 }, { lat: 39.9042, lng: 116.4074 }), "#map=9.50/39.900/116.400&pin=39.904200/116.407400");
  assert.equal(formatShareHash(DEFAULT_VIEW, { lat: -0.5, lng: -0.25 }), "#map=3.50/30.00/105.00&pin=-0.500000/-0.250000");
});

test("a pin comes back from the link it was written to, together with the view", () => {
  for (const view of VIEWS) {
    for (const pin of PINS) {
      const hash = formatShareHash(view, pin);
      const back = parsePinHash(hash);
      assert.deepEqual(back, snapPin(pin), hash);
      const viewBack = parseMapHash(hash);
      assert.ok(viewBack, hash);
      assert.ok(sameView(viewBack, view), hash);
      // Written again from what was read, the link does not change: nothing drifts across reloads or shares.
      assert.equal(formatShareHash(viewBack, back), hash);
    }
  }
});

test("the view parser that only knows #map= still reads the view of a link with a pin", () => {
  for (const view of VIEWS) {
    assert.deepEqual(parseMapHash(formatShareHash(view, PINS[0]!)), parseMapHash(formatMapHash(view)));
    assert.deepEqual(viewFromHash(formatShareHash(view, PINS[0]!)), viewFromHash(formatMapHash(view)));
  }
  // In either order, and among other parameters.
  assert.deepEqual(parseMapHash("#pin=1/2&map=5/10/20"), { zoom: 5, lat: 10, lng: 20 });
  assert.deepEqual(parseMapHash("#a=1&map=5/10/20&pin=1/2&b=2"), { zoom: 5, lat: 10, lng: 20 });
});

test("an unusable pin is no pin and does not cost the view", () => {
  const bad = ["", "nope", "1", "1/", "/1", "1/2/3", "1//2", "a/b", "1e1/2", "0x1/2", "+1/2", "1/+2", "1,2", "1 2", " 1/2", "1/2 ", "1/.5", "1./2", "NaN/1", "Infinity/1", "85.0512/0", "-85.0512/0", "90/0", "91/0", "0/180.000001", "0/-180.000001", "0/181", "999/999", "26.35%2F119.96", "26.35/119.96/"];
  for (const value of bad) {
    const hash = `#map=3.53/26.35/119.96&pin=${value}`;
    assert.equal(parsePinHash(hash), null, JSON.stringify(value));
    assert.deepEqual(parseMapHash(hash), { zoom: 3.53, lat: 26.35, lng: 119.96 }, JSON.stringify(value));
  }
});

test("a missing pin is null, whatever else the hash has", () => {
  for (const hash of ["", "#", "#map=3/10/20", "#pin", "#pin=", "#map=3/10/20&pins=1/2", "#map=3/10/20&xpin=1/2", "#map=pin=1/2"]) {
    assert.equal(parsePinHash(hash), null, JSON.stringify(hash));
  }
});

test("a pin is read without the leading # and next to other parameters, and the first one wins", () => {
  assert.deepEqual(parsePinHash("pin=10.5/20.25"), { lat: 10.5, lng: 20.25 });
  assert.deepEqual(parsePinHash("#foo=1&pin=10.5/20.25&bar=2"), { lat: 10.5, lng: 20.25 });
  assert.deepEqual(parsePinHash("#pin=1/2&pin=3/4"), { lat: 1, lng: 2 });
  assert.equal(parsePinHash("#pin=bad&pin=3/4"), null);
});

test("the edges of the map are valid pins", () => {
  assert.deepEqual(parsePinHash(`#pin=${MAX_LATITUDE}/180`), { lat: MAX_LATITUDE, lng: -180 });
  assert.deepEqual(parsePinHash(`#pin=-${MAX_LATITUDE}/-180`), { lat: -MAX_LATITUDE, lng: -180 });
  assert.deepEqual(parsePinHash("#pin=0/0"), { lat: 0, lng: 0 });
});

test("a link with more decimals than a pin carries is read to the precision a pin has", () => {
  assert.deepEqual(parsePinHash("#pin=26.123456789/119.987654321"), { lat: 26.123457, lng: 119.987654 });
});

test("a link without a valid view still falls back to the default one, and a valid pin is still read", () => {
  for (const hash of ["#pin=30/105", "#map=nope&pin=30/105", "#map=3/95/10&pin=30/105", "#map=&pin=30/105"]) {
    assert.deepEqual(viewFromHash(hash), DEFAULT_VIEW, hash);
    assert.deepEqual(parsePinHash(hash), { lat: 30, lng: 105 }, hash);
  }
  // And the default view with that pin is written back as an ordinary link.
  assert.equal(formatShareHash(viewFromHash("#map=nope&pin=30/105"), parsePinHash("#map=nope&pin=30/105")), "#map=3.50/30.00/105.00&pin=30.000000/105.000000");
});

test("a pin is canonical: inside the map, longitude folded into range, fixed precision, never -0", () => {
  assert.deepEqual(snapPin({ lat: 26.3456784, lng: 119.9600004 }), { lat: 26.345678, lng: 119.96 });
  assert.deepEqual(snapPin({ lat: 89, lng: 0 }), { lat: MAX_LATITUDE, lng: 0 });
  assert.deepEqual(snapPin({ lat: -89, lng: 0 }), { lat: -MAX_LATITUDE, lng: 0 });
  assert.deepEqual(snapPin({ lat: 85.05112, lng: 0 }), { lat: MAX_LATITUDE, lng: 0 });
  assert.deepEqual(snapPin({ lat: 0, lng: 190 }), { lat: 0, lng: -170 });
  assert.deepEqual(snapPin({ lat: 0, lng: -190 }), { lat: 0, lng: 170 });
  assert.deepEqual(snapPin({ lat: 0, lng: 540 }), { lat: 0, lng: -180 });
  assert.deepEqual(snapPin({ lat: 0, lng: 180 }), { lat: 0, lng: -180 });
  assert.deepEqual(snapPin({ lat: 0, lng: 179.9999999 }), { lat: 0, lng: -180 });
  assert.ok(Object.is(snapPin({ lat: -0.0000001, lng: -0.0000001 }).lat, 0));
  assert.ok(Object.is(snapPin({ lat: -0.0000001, lng: -0.0000001 }).lng, 0));
  assert.equal(formatPin({ lat: -0.0000001, lng: -0.0000001 }), "0.000000/0.000000");
});

test("snapping is idempotent, so a pin cannot drift", () => {
  for (const pin of [...PINS, { lat: 12.3456785, lng: -98.7654325 }, { lat: 0.1 + 0.2, lng: 119.96 + 360 }, { lat: 85.0511, lng: 179.9999995 }]) {
    const once = snapPin(pin);
    assert.deepEqual(snapPin(once), once, JSON.stringify(pin));
    assert.equal(formatPin(once), formatPin(pin), JSON.stringify(pin));
    assert.deepEqual(parsePinHash(`#pin=${formatPin(pin)}`), once, JSON.stringify(pin));
  }
});
