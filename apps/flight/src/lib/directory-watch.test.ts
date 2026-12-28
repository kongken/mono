import assert from "node:assert/strict";
import { test } from "node:test";
import { EMPTY_FILTERS } from "./directory.ts";
import { watchReads } from "./directory-watch.ts";
import { AirportQueryError, type DirectoryQuery, type QueryFailure } from "./query.ts";

// A read that shows the directory may be gone makes the page ask again whether it is open; a read that is only about
// the request itself does not. The failure always reaches the caller unchanged.

function failing(error: unknown): DirectoryQuery {
  const fail = () => Promise.reject(error);
  return { getInfo: fail, search: fail, getAirport: fail };
}

async function reports(error: unknown, read: (query: DirectoryQuery) => Promise<unknown>): Promise<number> {
  let lost = 0;
  const query = watchReads(failing(error), () => {
    lost += 1;
  });
  await assert.rejects(read(query), (thrown) => thrown === error);
  return lost;
}

const search = (query: DirectoryQuery) => query.search(EMPTY_FILTERS, "");
const detail = (query: DirectoryQuery) => query.getAirport("1");

test("a directory that cannot answer is reported, whatever the reason", async () => {
  for (const error of [new AirportQueryError("unavailable"), new AirportQueryError("not_configured"), new TypeError("network")]) {
    assert.equal(await reports(error, search), 1);
    assert.equal(await reports(error, detail), 1);
  }
});

test("a refusal that is about the request says nothing about the directory", async () => {
  for (const failure of ["not_found", "invalid", "expired_token"] satisfies QueryFailure[]) {
    assert.equal(await reports(new AirportQueryError(failure), search), 0, failure);
    assert.equal(await reports(new AirportQueryError(failure), detail), 0, failure);
  }
});

test("a further page is not reported: what is already shown is still right", async () => {
  assert.equal(await reports(new AirportQueryError("unavailable"), (query) => query.search(EMPTY_FILTERS, "token")), 0);
});

test("a read the page abandoned and the probe itself are not reported", async () => {
  const gone = AbortSignal.abort();
  assert.equal(await reports(new AirportQueryError("unavailable"), (query) => query.search(EMPTY_FILTERS, "", gone)), 0);
  assert.equal(await reports(new AirportQueryError("unavailable"), (query) => query.getInfo()), 0);
});
