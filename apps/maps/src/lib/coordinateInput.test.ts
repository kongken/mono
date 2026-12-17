import assert from "node:assert/strict";
import test from "node:test";
import { parseCoordinates } from "./coordinateInput.ts";
import { formatLatLng, MAX_LATITUDE } from "./mapHash.ts";

function place(input: string) {
  const result = parseCoordinates(input);
  assert.ok(result.ok, `${JSON.stringify(input)} should be read, got ${result.ok ? "" : result.message}`);
  return { lat: result.lat, lng: result.lng };
}

function refused(input: string) {
  const result = parseCoordinates(input);
  assert.ok(!result.ok, `${JSON.stringify(input)} should be refused, got ${JSON.stringify(result)}`);
  assert.ok(result.message.length > 0, "a refusal says why");
  return result;
}

test("latitude then longitude, separated by a comma, a space or a semicolon", () => {
  for (const input of ["26.35, 119.96", "26.35,119.96", "26.35 119.96", "26.35 ,119.96", "26.35;119.96", "26.35 ; 119.96", "  26.35 ,  119.96  ", "26.35\t119.96", "26.35\n119.96"]) {
    assert.deepEqual(place(input), { lat: 26.35, lng: 119.96 }, JSON.stringify(input));
  }
});

test("negative values, whole numbers and the shapes of a pasted number", () => {
  assert.deepEqual(place("-33.8688, 151.2093"), { lat: -33.8688, lng: 151.2093 });
  assert.deepEqual(place("40.7128 -74.006"), { lat: 40.7128, lng: -74.006 });
  assert.deepEqual(place("-12, -77"), { lat: -12, lng: -77 });
  assert.deepEqual(place("0, 0"), { lat: 0, lng: 0 });
  assert.deepEqual(place("+26.35, +119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("26., .5"), { lat: 26, lng: 0.5 });
  assert.deepEqual(place("26.350000000, 119.960000000"), { lat: 26.35, lng: 119.96 });
});

test("what the page copies and what other map tools copy can be pasted straight back", () => {
  assert.deepEqual(place(formatLatLng(26.345678, 119.96)), { lat: 26.34568, lng: 119.96 });
  assert.deepEqual(place(formatLatLng(-33.86882, 151.20929)), { lat: -33.86882, lng: 151.20929 });
  // Google Maps, Apple Maps and OpenStreetMap all give "lat, lng".
  assert.deepEqual(place("26.074508, 119.296494"), { lat: 26.074508, lng: 119.296494 });
  assert.deepEqual(place("(26.074508, 119.296494)"), { lat: 26.074508, lng: 119.296494 });
  assert.deepEqual(place("[26.074508, 119.296494]"), { lat: 26.074508, lng: 119.296494 });
});

test("full-width punctuation, digits and a typographic minus from a Chinese input method or a web page", () => {
  assert.deepEqual(place("26.35，119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("26.35；119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("２６．３５，１１９．９６"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("26.35\u3000119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("26.35\u00a0119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("\u221233.87, 151.21"), { lat: -33.87, lng: 151.21 });
  assert.deepEqual(place("（26.35，119.96）"), { lat: 26.35, lng: 119.96 });
});

test("a hemisphere letter replaces the minus sign and a degree sign is allowed", () => {
  assert.deepEqual(place("26.35°N 119.96°E"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("26.35° N, 119.96° E"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("N26.35 E119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("N 26.35, E 119.96"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("33.8688 S, 151.2093 E"), { lat: -33.8688, lng: 151.2093 });
  assert.deepEqual(place("40.7128n 74.0060w"), { lat: 40.7128, lng: -74.006 });
  assert.deepEqual(place("S33.87 W70.65"), { lat: -33.87, lng: -70.65 });
  assert.deepEqual(place("26.35° 119.96°"), { lat: 26.35, lng: 119.96 });
  assert.deepEqual(place("26.35 N, 119.96"), { lat: 26.35, lng: 119.96 });
});

test("the edges of the map are accepted", () => {
  assert.deepEqual(place(`${MAX_LATITUDE}, 180`), { lat: MAX_LATITUDE, lng: 180 });
  assert.deepEqual(place(`-${MAX_LATITUDE}, -180`), { lat: -MAX_LATITUDE, lng: -180 });
  assert.deepEqual(place("0, 180"), { lat: 0, lng: 180 });
});

test("nothing typed asks for coordinates", () => {
  for (const input of ["", " ", "\n", "\u3000"]) assert.equal(refused(input).problem, "empty", JSON.stringify(input));
});

test("a latitude outside the map is refused, including the poles that are real places but cannot be drawn", () => {
  for (const input of ["91, 10", "-91, 10", "90, 0", "85.0512, 0", "-85.0512, 0", "89.9, 120", "1000, 0", "99999999999999999999, 0"]) {
    const result = refused(input);
    assert.equal(result.problem, "latitude", input);
    assert.match(result.message, /纬度/);
  }
});

test("a longitude outside ±180 is refused, never wrapped around", () => {
  for (const input of ["10, 181", "10, -181", "0, 180.0001", "0, 360", "0, 540", "0, 99999999999999999999"]) {
    const result = refused(input);
    assert.equal(result.problem, "longitude", input);
    assert.match(result.message, /经度/);
  }
});

test("a longitude written first is refused with a hint, not swapped quietly", () => {
  // Gaode and Baidu copy "lng,lat".
  const swapped = refused("119.296494,26.074508");
  assert.equal(swapped.problem, "latitude");
  assert.match(swapped.message, /先写纬度/);
  assert.match(swapped.message, /119\.296494/);
  // A first number that cannot be a longitude either gets no such hint, and neither does a latitude that is only past the map.
  assert.doesNotMatch(refused("200, 26").message, /先写纬度/);
  assert.doesNotMatch(refused("89.9, 0").message, /先写纬度/);
  // A swap that still lands inside the map cannot be told from a real pair; the form states the order instead.
  assert.deepEqual(place("30, 40"), { lat: 30, lng: 40 });
});

test("one number, three numbers or a decimal comma are ambiguous, not guessed", () => {
  for (const input of ["26.35", "26.35,", "119.96 N", "26.35 119.96 12", "1, 2, 3", "26,35 119,96", "26,35; 119,96", "26.35, 119.96, 5", "2024-12-14"]) {
    assert.equal(refused(input).problem, "ambiguous", input);
  }
  assert.match(refused("26,35 119,96").message, /小数点/);
  assert.match(refused("26.35").message, /只找到一个数/);
});

test("letters that contradict the order, repeat or double up on a sign are ambiguous", () => {
  for (const input of ["119.96E 26.35N", "E119.96 N26.35", "26.35 E, 119.96 N", "N 26.35, N 119.96", "26.35 N, 119.96 S", "26N 30N", "-26.35 S, 119.96 E", "+26.35 N, 119.96 E", "26.35 N, -119.96 W"]) {
    assert.equal(refused(input).problem, "ambiguous", input);
  }
});

test("numbers that are not plain decimals and text that is not coordinates are refused", () => {
  for (const input of ["1e1, 2", "0x10, 5", "Infinity, 0", "NaN, 0", "abc", "lat 26.35 lng 119.96", "26.35 abc 119.96", "26.35 - 119.96", "26.35-119.96", "26.35/119.96", "26.35, 119.96.", "26..35, 1", "- 26.35, 1", "N S", "°, °"]) {
    refused(input);
  }
});

test("degrees-minutes-seconds are not read and say so", () => {
  const result = refused("26°21′N 119°57′E");
  assert.equal(result.problem, "ambiguous");
  assert.match(refused("26°21'N, 119°57'E").message, /./);
  assert.match(refused("北纬26度 东经119度").message, /度分秒/);
});

test("a very long input is refused without being matched against anything", () => {
  const started = Date.now();
  refused(`26.35${" ".repeat(5000)}119.96x`);
  refused(`${"1".repeat(5000)}, 2`);
  refused(`26.35,${",".repeat(5000)}119.96`);
  assert.ok(Date.now() - started < 1000, "refusing long input is quick");
});

test("a refusal never carries coordinates and a success never carries a message", () => {
  const bad = parseCoordinates("91, 0");
  assert.equal(bad.ok, false);
  assert.ok(!("lat" in bad) && !("lng" in bad));
  const good = parseCoordinates("1, 2");
  assert.equal(good.ok, true);
  assert.ok(!("message" in good));
});
