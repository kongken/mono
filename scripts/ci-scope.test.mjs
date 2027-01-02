// node --test scripts/ci-scope.test.mjs (the repository checks of ci.yml run it on every change)
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { BROWSER_PARTS, JOBS, areasOf, changedFiles, copiedPaths, frontendMatrix, imageMatrix, readRepository, scopeOf } from "./ci-scope.mjs";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = file => readFileSync(join(root, file), "utf8");
const repo = readRepository();
const scope = (...files) => {
  const { jobs, apps, images } = scopeOf(files, repo);
  return { jobs, apps, images: images.map(({ image }) => image) };
};
const all = { jobs: Object.keys(JOBS), apps: Object.keys(repo.apps), images: repo.images.map(({ image }) => image) };
const nothing = { jobs: [], apps: [], images: [] };
const backend = ["backend", "backend-e2e", "backend-required"]; // the Go tests, always together

test("documentation needs the repository checks only", () => {
  assert.deepEqual(scope("docs/metro/features.md", "README.md", "AGENTS.md", "GLOSSARY.md"), nothing);
});

test("a static application runs its own tests and nothing else", () => {
  for (const app of ["maps", "city-operator", "pulsegrid", "homepage"]) {
    assert.deepEqual(scope(`apps/${app}/src/main.tsx`, `docs/${app}/features.md`), { ...nothing, apps: [app] });
  }
});

test("a product's page runs its tests, its real-browser chains and its image", () => {
  assert.deepEqual(scope("apps/metro/src/App.tsx"), { jobs: ["metro-browser", "gateway-browser", "metro-web-image"], apps: ["metro"], images: ["metro-web"] });
  assert.deepEqual(scope("apps/timeline/src/App.tsx"), { jobs: [], apps: ["timeline"], images: ["timeline-web"] });
  // Every product signs in through OzID.
  for (const job of ["ozid-browser", "admin-browser", "tripmap-browser", "metro-browser", "gateway-browser"]) assert.ok(scope("apps/ozid/src/App.tsx").jobs.includes(job), job);
});

test("a service runs the Go tests, the chains that start it and its image", () => {
  assert.deepEqual(scope("internal/mail/application/mailbox.go"), { jobs: backend, apps: [], images: ["mail"] });
  assert.deepEqual(scope("internal/flight/app/app.go").images, ["flight"]);
  assert.deepEqual(scope("cmd/flight-poc/main.go").jobs, [...backend, "flight-db", "flight-browser", "flight-preview"]);
  assert.ok(scope("migrations/timeline/1.sql").jobs.includes("timeline-db"));
  assert.ok(scope("migrations/tripmap/1.sql").jobs.includes("timeline-db"), "the shared plan holds Tripmap's migrations");
});

test("shared Go code runs every Go job", () => {
  for (const file of ["internal/platform/grpcx/server.go", "pkg/proto/bff/v1/auth.pb.go", "go.sum"]) {
    const { jobs, images } = scope(file);
    for (const job of [...backend, "timeline-db", "flight-db", "ozid-browser", "admin-browser", "tripmap-browser", "metro-browser", "gateway-browser", "flight-browser", "flight-preview"]) assert.ok(jobs.includes(job), `${file}: ${job}`);
    for (const image of ["bff", "usersrv", "filesrv", "tripmap", "timeline", "flight", "mail", "billing", "metro"]) assert.ok(images.includes(image), `${file}: ${image}`);
  }
});

test("a shared package runs the applications that use it, directly or through another package", () => {
  assert.deepEqual(scope("packages/map-core/src/index.ts").apps, ["city-operator", "flight", "metro", "pulsegrid"]);
  assert.ok(scope("packages/api-client/src/index.ts").apps.includes("mail"));
  const indirect = { ...repo, apps: { ...repo.apps, sample: new Set(["mail-core", "api-client"]) } };
  assert.ok(scopeOf(["packages/api-client/src/index.ts"], indirect).apps.includes("sample"));
  assert.ok(scope("packages/fixtures/trip-dates.json").jobs.includes("backend"), "Go tests read the fixtures");
  assert.deepEqual(scope("package-lock.json").apps, all.apps);
});

test("the data both sides hold a copy of runs both sides", () => {
  assert.deepEqual(scope("internal/tripmap/regions/regions.json").apps, ["trip-map"]);
  assert.ok(scope("packages/geo-data/data/regions.json").jobs.includes("backend"));
});

test("the gateway and image templates run the chains that use them", () => {
  assert.ok(scope("deploy/reverse-proxy/Caddyfile.example").jobs.includes("gateway-browser"));
  assert.deepEqual(scope("deploy/admin-web/19-admin-access.sh"), { jobs: [...backend, "admin-browser", "gateway-browser", "admin-web-image"], apps: ["admin"], images: ["admin-web"] });
  assert.deepEqual(scope("deploy/mail-web/default.conf.template").apps, ["mail"], "the page's tests read its policy");
  assert.deepEqual(scope("scripts/ozid-web-smoke.sh").jobs, ["ozid-web-image"]);
  assert.deepEqual(scope("scripts/go-test-shard.sh").jobs, ["backend-e2e"]);
});

test("the workflows run what they describe", () => {
  assert.deepEqual(scope(".github/workflows/ci.yml"), { ...all, images: [] });
  assert.deepEqual(scope(".github/workflows/docker-publish.yml"), { ...nothing, images: all.images });
  assert.deepEqual(scope(".github/docker-images.json"), { ...nothing, images: all.images });
});

test("what no rule knows runs everything", () => {
  for (const file of ["internal/fire/app/app.go", "cmd/fire/main.go", "apps/fire/src/App.tsx", "packages/fire/src/index.ts", "deploy/fire/Dockerfile", "config.fire.example.yaml", "scripts/new.sh", "scripts/ci-scope.mjs", ".github/actions/setup/action.yml", "tools/new.go", "new.txt", "apps/README.md"]) {
    assert.deepEqual(scope("docs/README.md", file), all, file);
  }
  const { jobs, apps, images } = scopeOf(null, repo);
  assert.deepEqual({ jobs, apps, images: images.map(({ image }) => image) }, all);
});

test("every tracked file is known, so an ordinary change never falls back to a full run", () => {
  const tracked = execFileSync("git", ["ls-files", "-z"], { cwd: root, encoding: "utf8", maxBuffer: 64 << 20 }).split("\0").filter(Boolean);
  // The scope itself decides everything else, so a change of it is a full run on purpose.
  const unknown = tracked.filter(file => areasOf(file, repo) === null && !file.startsWith("scripts/ci-scope"));
  assert.deepEqual(unknown, [], "register these in scripts/ci-scope.mjs");
});

test("every Dockerfile's inputs are read and exist", () => {
  for (const [image, inputs] of Object.entries(repo.imageInputs)) {
    assert.ok(inputs.length > 1, image);
    for (const path of inputs) assert.ok(existsSync(join(root, path)), `${image} copies ${path}`);
  }
  assert.deepEqual(copiedPaths("COPY --from=build /app /app\nCOPY --chown=1:1 a \\\n  ./b/ /srv/\ncopy c d\nRUN COPY x y"), ["a", "b", "c"]);
});

test("the image matrix carries the build arguments as text", () => {
  const entry = imageMatrix(repo.images).find(({ image }) => image === "mail-web");
  assert.deepEqual(entry, { image: "mail-web", suffix: "-mail-web", dockerfile: "deploy/mail-web/Dockerfile", build_args: "VITE_API_BASE_URL=https://api.example.com/api\nVITE_OZID_ORIGIN=https://id.example.com" });
  assert.equal(imageMatrix(repo.images).find(({ image }) => image === "bff").build_args, "");
});

// ci.yml's jobs, each with its text, read by indentation (no YAML parser without an install).
function workflowJobs(file) {
  const text = read(file);
  const body = text.slice(text.indexOf("\njobs:\n") + "\njobs:\n".length);
  const starts = [...body.matchAll(/^ {2}([a-z0-9-]+):$/gm)];
  return Object.fromEntries(starts.map((m, i) => [m[1], body.slice(m.index, starts[i + 1]?.index)]));
}

test("ci.yml and the scope name the same jobs, and each job asks the scope", () => {
  const { scope: decide, "repo-checks": always, frontend, ...jobs } = workflowJobs(".github/workflows/ci.yml");
  assert.match(decide, /node scripts\/ci-scope\.mjs ci/);
  assert.doesNotMatch(always, /^ {4}(if|needs):/m, "the repository checks run on every change");
  assert.match(frontend, /^ {4}needs: scope$/m);
  assert.match(frontend, /^ {8}include: \$\{\{ fromJSON\(needs\.scope\.outputs\.apps\) \}\}$/m);
  assert.deepEqual(Object.keys(jobs).sort(), Object.keys(JOBS).sort());
  for (const [job, text] of Object.entries(jobs)) {
    assert.match(text, /^ {4}needs: scope$/m, job);
    assert.ok(text.includes(`\n    if: contains(fromJSON(needs.scope.outputs.jobs), '${job}')\n`), job);
  }
});

test("internal/e2e runs in the parts of backend-e2e and nowhere else, every part counted by the matrix itself", () => {
  const { backend: rest, "backend-e2e": parts } = workflowJobs(".github/workflows/ci.yml");
  assert.match(rest, /grep -vx 'github\.com\/kongken\/mono\/internal\/e2e'/);
  assert.match(parts, /PART: \$\{\{ strategy\.job-index \}\}\n +PARTS: \$\{\{ strategy\.job-total \}\}\n +run: scripts\/go-test-shard\.sh \.\/internal\/e2e "\$\(\(PART \+ 1\)\)" "\$PARTS"/);
});

test("an application's browser tests are divided into parts that add up to all of them", () => {
  assert.deepEqual(frontendMatrix(["metro"]), [{ app: "metro", part: 1, parts: 1, label: "metro" }]);
  for (const [app, count] of Object.entries(BROWSER_PARTS)) {
    assert.ok(app in repo.apps, app);
    const parts = frontendMatrix(["metro", app]).filter(entry => entry.app === app);
    assert.deepEqual(parts.map(({ part, parts }) => `${part}/${parts}`), Array.from({ length: count }, (_, i) => `${i + 1}/${count}`));
    // Without it a part is a set of whole files, and the parts are as uneven as the files.
    assert.match(read(`apps/${app}/playwright.config.ts`), /^ {2}fullyParallel: true,$/m, app);
  }
  const { frontend } = workflowJobs(".github/workflows/ci.yml");
  assert.match(frontend, /SHARD: \$\{\{ matrix\.part \}\}\/\$\{\{ matrix\.parts \}\}\n/);
  assert.match(frontend, /npm run test:e2e -w "@kongken\/\$APP" -- --shard="\$SHARD"/);
  // A step of one application alone is not repeated by its other parts.
  for (const [, condition, app] of frontend.matchAll(/^ {8}if: (matrix\.app == '([a-z-]+)'.*)$/gm)) {
    if (app in BROWSER_PARTS) assert.match(condition, /&& matrix\.part == 1$/, condition);
  }
});

test("a frontend application has a build of its own in ci.yml", () => {
  const { frontend } = workflowJobs(".github/workflows/ci.yml");
  const named = [...frontend.matchAll(/^ {12}([a-z| -]+)\)/gm)].flatMap(m => m[1].split("|").map(name => name.trim()));
  assert.deepEqual(named.sort(), Object.keys(repo.apps).sort());
});

test("changed files come from the merge commit or the push, and are unknown otherwise", () => {
  const dir = mkdtempSync(join(tmpdir(), "ci-scope-"));
  const git = (...args) => execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", ...args], { cwd: dir, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  const commit = (file, text) => {
    writeFileSync(join(dir, file), text);
    git("add", "-A");
    git("commit", "-qm", file);
    return git("rev-parse", "HEAD");
  };
  try {
    git("init", "-qb", "main");
    const first = commit("old name.txt", "a long enough text to be recognised as a rename\n");
    git("checkout", "-qb", "topic");
    git("mv", "old name.txt", "新.txt");
    git("commit", "-qm", "rename");
    const topic = git("rev-parse", "HEAD");
    git("checkout", "-q", "main");
    const second = commit("main.txt", "1");
    assert.deepEqual(changedFiles({ event: "push", before: first, root: dir }), ["main.txt"]);
    assert.equal(changedFiles({ event: "pull_request", root: dir }), null, "not a merge commit");
    assert.equal(changedFiles({ event: "push", before: topic, root: dir }), null, "a forced push");
    git("merge", "-q", "--no-ff", "-m", "merge", "topic");
    assert.deepEqual(changedFiles({ event: "pull_request", root: dir }).sort(), ["old name.txt", "新.txt"].sort(), "both names, and nothing of main");
    assert.deepEqual(changedFiles({ event: "push", before: second, root: dir }).sort(), ["old name.txt", "新.txt"].sort());
    for (const before of ["", undefined, "0".repeat(40), "f".repeat(40), "--output=x"]) assert.equal(changedFiles({ event: "push", before, root: dir }), null, String(before));
    for (const event of ["schedule", "workflow_dispatch", undefined]) assert.equal(changedFiles({ event, before: first, root: dir }), null, String(event));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
