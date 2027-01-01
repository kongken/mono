import type { Page, Route } from "@playwright/test";
import { create, toBinary } from "@bufbuild/protobuf";
import { ValidationDetailSchema } from "@kongken/api-client/bff/metro/v1/admin_pb";

type Role = "user" | "admin";
type City = { id: string; revision: number; slug: string; name: string; headerImages: string[]; mapSvgUrl: string; sortOrder: number; region?: string; latitudeDeg?: number; longitudeDeg?: number };
type Line = { id: string; revision: number; code: string; citySlug: string; name: string; number: number; status: string; rollingStockCode: string; cars: number; carsAddition: number; stations: number; lengthKm: number; color: string; commencedOn: string; extendedOn: string; isLoop: boolean; vehicleType?: string; stationNames?: string[] };

const OPERATING = "LINE_STATUS_OPERATING";

const b64 = (bytes: Uint8Array) => Buffer.from(bytes).toString("base64");

/** Connect error with typed details, as the BFF relays them. */
function failure(status: number, code: string, message: string, details: { type: string; value: Uint8Array }[] = []) {
  return { status, body: { code, message, details: details.map((d) => ({ type: d.type, value: b64(d.value) })) } };
}

/**
 * A small in-memory BFF for the metro application: enough of the catalogue,
 * catalogue and rider contracts (CSRF, roles) to
 * drive the screens. It is installed with page.route; nothing leaves the test.
 */
export function fakeBackend(page: Page, opts: { signedIn?: Role | false } = {}) {
  const state = {
    user: opts.signedIn ? { id: "u1", displayName: "骑行者", roles: opts.signedIn === "admin" ? ["metro-admin"] : [] } : null as null | { id: string; displayName: string; roles: string[] },
    version: 1,
    seq: 10,
    cities: [{ id: "c1", revision: 1, slug: "shanghai", name: "上海", headerImages: [], mapSvgUrl: "", sortOrder: 0 }] as City[],
    lines: [
      line("l1", "sh-1", "shanghai", "1号线", 1, "#E4002B", 28, 36.9),
      line("l2", "sh-2", "shanghai", "2号线", 2, "#97D700", 30, 64.0),
      { ...line("l3", "sh-17", "shanghai", "17号线", 17, "#BC79A9", 13, 35.3), status: "LINE_STATUS_PLANNED" },
    ] as Line[],
    topics: [{ id: "t1", revision: 1, slug: "six-cars", name: "6 节编组", rollingStockCodes: [] as string[], cars: [6] }],
    stocks: [] as { id: string; revision: number; code: string }[],
    /** The marked lines of every account that has marked any, by account ID. */
    ridesBy: new Map<string, Map<string, number>>(),
    /** The calls the BFF refused, by reason; a test arms these to make the next calls fail. */
    csrfRefusals: 0,
    meFailures: 0,
    /** Every write that reached the service: who the Cookie belonged to, who the page said it was, and the message. */
    writes: [] as { method: string; cookieUser: string; header: string | undefined; body: unknown }[],
    profile: { handle: "", displayName: "", subtitle: "", bio: "", location: "", headerImages: [] as string[], twitter: "", instagram: "", weibo: "", facebook: "", github: "", isPublic: false },
    csrfIssued: 0,
    /** Procedures that were called with a CSRF header, to check writes carry one. */
    writesWithoutCsrf: [] as string[],
    calls: [] as string[],
  };

  /** The current account's marked lines (empty for nobody). */
  Object.defineProperty(state, "rides", {
    get: () => {
      const id = state.user?.id ?? "-";
      if (!state.ridesBy.has(id)) state.ridesBy.set(id, new Map());
      return state.ridesBy.get(id)!;
    },
  });

  function line(id: string, code: string, citySlug: string, name: string, number: number, color: string, stations: number, km: number): Line {
    return { id, revision: 1, code, citySlug, name, number, status: OPERATING, rollingStockCode: "02A02", cars: 6, carsAddition: 0, stations, lengthKm: km, color, commencedOn: "1993-05-28", extendedOn: "", isLoop: false };
  }

  const operating = (l: Line) => l.status === OPERATING;
  const cityJson = (c: City) => ({
    slug: c.slug, name: c.name, headerImages: c.headerImages, mapSvgUrl: c.mapSvgUrl, sortOrder: c.sortOrder,
    region: c.region ?? "", latitudeDeg: c.latitudeDeg, longitudeDeg: c.longitudeDeg,
    lineCount: state.lines.filter((l) => l.citySlug === c.slug && operating(l)).length,
    totalLengthKm: state.lines.filter((l) => l.citySlug === c.slug && operating(l)).reduce((s, l) => s + l.lengthKm, 0),
  });
  const lineJson = (l: Line) => ({ ...l, cityName: state.cities.find((c) => c.slug === l.citySlug)?.name ?? "" });
  const needUser = () => (state.user ? null : failure(401, "unauthenticated", "sign in required"));
  const bump = () => { state.version += 1; };
  const invalid = (errors: { field: string; reason: string }[]) => failure(400, "invalid_argument", "invalid", [
    { type: "bff.metro.v1.ValidationDetail", value: toBinary(ValidationDetailSchema, create(ValidationDetailSchema, { errors })) },
  ]);

  type Body = Record<string, any>;
  const handlers: Record<string, (b: Body) => { status?: number; body: unknown }> = {
    "bff.v1.AuthService/Me": () => (state.meFailures > 0 ? (state.meFailures--, failure(503, "unavailable", "account service unavailable")) : null) ?? needUser() ?? { body: { user: { id: state.user!.id, displayName: state.user!.displayName }, roles: state.user!.roles } },
    "bff.v1.AuthService/IssueCSRFToken": () => ({ body: { token: `csrf-${++state.csrfIssued}` } }),
    "bff.v1.AuthService/Logout": () => { state.user = null; return { body: {} }; },
    "bff.v1.AuthService/DeleteAccount": () => needUser() ?? { body: {} },

    "bff.metro.v1.CatalogService/ListCities": (b) =>
      b.knownVersion && BigInt(b.knownVersion) === BigInt(state.version)
        ? { body: { version: String(state.version), notModified: true } }
        // The service's default order: total length descending, then lines, then slug.
        : { body: { version: String(state.version), cities: [...state.cities].map(cityJson).sort((a, c) => c.totalLengthKm - a.totalLengthKm || c.lineCount - a.lineCount || a.slug.localeCompare(c.slug)) } },
    "bff.metro.v1.CatalogService/GetCity": (b) => {
      const c = state.cities.find((x) => x.slug === b.slug);
      if (!c) return failure(404, "not_found", "city not found");
      const ls = state.lines.filter((l) => l.citySlug === c.slug && operating(l)).sort((a, z) => (a.number || 1e9) - (z.number || 1e9));
      return { body: { version: String(state.version), city: cityJson(c), lines: ls.map(lineJson), totalLines: ls.length, totalLengthKm: ls.reduce((s, l) => s + l.lengthKm, 0) } };
    },
    "bff.metro.v1.CatalogService/ListRollingStockTopics": () => ({ body: { version: String(state.version), topics: state.topics } }),
    "bff.metro.v1.CatalogService/ListLines": (b) => ({ body: { version: String(state.version), lines: state.lines.filter((l) => operating(l) && (!b.citySlug || b.citySlug === l.citySlug)).map(lineJson) } }),
    "bff.metro.v1.CatalogService/GetRollingStockTopic": (b) => {
      const t = state.topics.find((x) => x.slug === b.slug);
      if (!t) return failure(404, "not_found", "topic not found");
      const ls = state.lines.filter((l) => operating(l) && (t.cars.includes(l.cars) || t.rollingStockCodes.includes(l.rollingStockCode)));
      const byCity = [...new Set(ls.map((l) => l.citySlug))].map((slug) => {
        const mine = ls.filter((l) => l.citySlug === slug);
        return { citySlug: slug, cityName: state.cities.find((c) => c.slug === slug)?.name ?? slug, lineCount: mine.length, totalLengthKm: mine.reduce((s, l) => s + l.lengthKm, 0) };
      });
      return { body: { version: String(state.version), topic: t, lines: ls.map(lineJson), cities: byCity, totalLines: ls.length, totalLengthKm: ls.reduce((s, l) => s + l.lengthKm, 0) } };
    },

    "bff.metro.v1.RiderService/ListMyLines": () => needUser() ?? { body: ridden() },
    "bff.metro.v1.RiderService/MarkLine": (b) => {
      const denied = needUser();
      if (denied) return denied;
      const l = state.lines.find((x) => x.code === b.lineCode);
      if (!l) return failure(404, "not_found", "line not found");
      state.rides.set(l.code, b.riddenYear ?? 0);
      return { body: { line: { lineCode: l.code, lineName: l.name, color: l.color, status: l.status, lengthKm: l.lengthKm, riddenYear: b.riddenYear ?? 0 } } };
    },
    // The service's rules: all or none, a record that is there is kept, and every line in the way is named by its place.
    "bff.metro.v1.RiderService/MarkLines": (b) => {
      const denied = needUser();
      if (denied) return denied;
      const asked = [...new Set<string>(b.lineCodes)];
      const at = (code: string) => state.lines.find((x) => x.code === code);
      const problems = asked.flatMap((code) => {
        const l = at(code);
        if (!l) return [{ field: `line_codes[${b.lineCodes.indexOf(code)}]`, reason: "line not found" }];
        return state.rides.has(code) || ["LINE_STATUS_OPERATING", "LINE_STATUS_SUSPENDED"].includes(l.status) ? [] : [{ field: `line_codes[${b.lineCodes.indexOf(code)}]`, reason: "cannot be marked as ridden" }];
      });
      if (problems.length > 0) return invalid(problems);
      const added = asked.filter((code) => !state.rides.has(code));
      for (const code of added) state.rides.set(code, b.riddenYear ?? 0);
      return { body: { addedCount: added.length, lines: asked.map((code) => { const l = at(code)!; return { lineCode: l.code, lineName: l.name, color: l.color, status: l.status, lengthKm: l.lengthKm, riddenYear: state.rides.get(code) }; }) } };
    },
    "bff.metro.v1.RiderService/UnmarkLine": (b) => needUser() ?? (state.rides.delete(b.lineCode), { body: {} }),
    "bff.metro.v1.RiderService/GetMyProfile": () => needUser() ?? { body: { profile: state.profile, exists: Boolean(state.profile.handle) } },
    "bff.metro.v1.RiderService/UpdateMyProfile": (b) => {
      const denied = needUser();
      if (denied) return denied;
      if (b.profile.isPublic && !b.profile.handle) return invalid([{ field: "handle", reason: "公开主页需要 handle" }]);
      state.profile = { ...state.profile, ...b.profile };
      return { body: { profile: state.profile } };
    },
    "bff.metro.v1.RiderService/GetPublicProfile": (b) =>
      state.profile.isPublic && state.profile.handle === b.handle
        ? { body: { profile: { ...state.profile }, cities: ridden().cities, stats: ridden().stats } }
        : failure(404, "not_found", "profile not found"),
  };

  const readOnly = new Set(["Me", "IssueCSRFToken", "ResolveNavigation", "ListCities", "GetCity", "ListLines", "ListRollingStockTopics", "GetRollingStockTopic", "GetPublicProfile", "GetMyProfile", "ListMyLines"]);

  function ridden() {
    const byCity = new Map<string, { citySlug: string; cityName: string; lines: object[] }>();
    let km = 0;
    for (const [code, year] of state.rides) {
      const l = state.lines.find((x) => x.code === code)!;
      const c = state.cities.find((x) => x.slug === l.citySlug)!;
      const g = byCity.get(c.slug) ?? { citySlug: c.slug, cityName: c.name, lines: [] };
      g.lines.push({ lineCode: l.code, lineName: l.name, color: l.color, status: l.status, lengthKm: l.lengthKm, riddenYear: year });
      byCity.set(c.slug, g);
      km += l.lengthKm;
    }
    return { cities: [...byCity.values()], stats: { cityCount: byCity.size, lineCount: state.rides.size, totalLengthKm: km } };
  }

  async function handle(route: Route) {
    const req = route.request();
    const url = new URL(req.url());
    const match = /^\/api\/([\w.]+)\/(\w+)$/.exec(url.pathname);
    if (!match) return route.fulfill({ status: 404, body: "not found" });
    const [, service, method] = match;
    const key = `${service}/${method}`;
    state.calls.push(key);
    if (!readOnly.has(method) && !req.headers()["x-csrf-token"]) state.writesWithoutCsrf.push(key);
    // The BFF's account guard: an authenticated call that names an account other than the Cookie's is refused.
    const named = req.headers()["x-kongken-user"];
    if (service.includes("RiderService") && state.user && named && named !== state.user.id) {
      return route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ code: "unauthenticated", message: "sign in required" }) });
    }
    // A stale double-submit token: refused before anything runs, with the marker only this refusal carries.
    if (!readOnly.has(method) && state.csrfRefusals > 0) {
      state.csrfRefusals--;
      return route.fulfill({
        status: 403,
        contentType: "application/json",
        headers: { "x-bff-rejection": "csrf" },
        body: JSON.stringify({ code: "permission_denied", message: "request rejected" }),
      });
    }
    if (!readOnly.has(method)) state.writes.push({ method: key, cookieUser: state.user?.id ?? "", header: named, body: req.postDataJSON() });
    const h = handlers[key];
    if (!h) return route.fulfill({ status: 501, contentType: "application/json", body: JSON.stringify({ code: "unimplemented", message: key }) });
    const out = h((req.postDataJSON() ?? {}) as Body);
    return route.fulfill({ status: out.status ?? 200, contentType: "application/json", body: JSON.stringify(out.body) });
  }

  const install = async () => {
    await page.route("**/api/**", handle);
  };

  return {
    state,
    install,
    signInAs(role: Role, id = "u1", displayName = "骑行者") {
      state.user = { id, displayName, roles: role === "admin" ? ["metro-admin"] : [] };
    },
  };
}

export type Fake = ReturnType<typeof fakeBackend>;
