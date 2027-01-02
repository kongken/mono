#!/usr/bin/env node
// Decides which CI jobs, frontend applications and images a change needs (docs/monorepo.md, "CI 的运行范围").
//
//   node scripts/ci-scope.mjs ci        # outputs for .github/workflows/ci.yml: jobs, apps
//   node scripts/ci-scope.mjs images    # output for .github/workflows/docker-publish.yml: images
//   node scripts/ci-scope.mjs explain <file>...   # what a change of these files would run, for people
//
// EVENT is the workflow's event name and BEFORE the previous commit of a push. A pull request is compared with its
// base (the checkout is the merge commit, so its first parent), a push with BEFORE; every other event (the nightly
// run, a manual run, a tag) runs everything, and so does a comparison that cannot be made.
//
// The rule that keeps this safe: a path no rule knows runs everything. Forgetting to register something new costs
// time, never a check. What is not listed here at all are the repository checks, which run on every change.
import { execFileSync } from "node:child_process";
import { appendFileSync, existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = fileURLToPath(new URL("..", import.meta.url));
const readJSON = (root, file) => JSON.parse(readFileSync(join(root, file), "utf8"));

// The Go services: internal/<name>, cmd/<name>, migrations/<name>, deploy/<name> and config.<name>.example.yaml.
// They do not import each other (only internal/platform), so a change stays within its service.
const SERVICES = ["bff", "billing", "filesrv", "flight", "mail", "metro", "timeline", "tripmap", "usersrv"];

// What the browser chains of internal/e2e start: the account stack is the BFF with usersrv, Tripmap, metro and
// filesrv (NewChainHarness), the flight one is the BFF with flight.
const ACCOUNT_STACK = ["go-shared", "e2e", ...["bff", "usersrv", "tripmap", "metro", "filesrv"].map(s => `service:${s}`)];
const FLIGHT_STACK = ["go-shared", "e2e", "service:bff", "service:flight"];

// Every job of ci.yml that can be skipped, with the areas that need it.
export const JOBS = {
  backend: ["go"],
  "backend-e2e": ["go", "script:go-test-shard"],
  "backend-required": ["go"],
  "timeline-db": ["go-shared", "service:timeline", "shared-migrations"],
  "flight-db": ["go-shared", "service:flight"],
  "shared-packages": ["packages"],
  "ozid-browser": [...ACCOUNT_STACK, "app:ozid"],
  "admin-browser": [...ACCOUNT_STACK, "app:admin", "app:ozid"],
  "tripmap-browser": [...ACCOUNT_STACK, "app:trip-map", "app:ozid"],
  "metro-browser": [...ACCOUNT_STACK, "app:metro", "app:ozid"],
  "gateway-browser": [...ACCOUNT_STACK, "gateway", "app:ozid", "app:admin", "app:metro", "app:trip-map"],
  "flight-browser": [...FLIGHT_STACK, "app:flight"],
  "flight-preview": [...FLIGHT_STACK, "app:flight", "script:flight-preview"],
  "flight-images": ["image:flight", "image:flight-web", "script:flight-image-smoke"],
  "metro-web-image": ["image:metro-web", "script:metro-web-smoke"],
  "trip-map-web-image": ["image:trip-map-web", "script:trip-map-web-smoke"],
  "ozid-web-image": ["image:ozid-web", "script:ozid-web-smoke"],
  "mail-web-image": ["image:mail-web", "script:mail-web-smoke"],
  "admin-web-image": ["image:admin-web", "script:admin-web-smoke"],
};

// The applications whose browser tests run as several jobs, with the number of jobs; every other one is a single job.
export const BROWSER_PARTS = { maps: 2, "trip-map": 2 };

// The matrix of ci.yml's frontend job: one entry per application and part of its browser tests.
export const frontendMatrix = apps =>
  apps.flatMap(app => {
    const parts = BROWSER_PARTS[app] ?? 1;
    return Array.from({ length: parts }, (_, i) => ({ app, part: i + 1, parts, label: parts === 1 ? app : `${app} ${i + 1}/${parts}` }));
  });

// What the rules need to know about the repository, read from it: the applications with the workspace packages they
// use (directly or through another package), and the images with the paths their Dockerfile copies.
export function readRepository(root = ROOT) {
  const workspace = kind =>
    readdirSync(join(root, kind)).filter(name => /^[a-z0-9-]+$/.test(name) && existsSync(join(root, kind, name, "package.json"))).sort();
  const uses = dir => {
    const { dependencies = {}, devDependencies = {} } = readJSON(root, `${dir}/package.json`);
    return Object.keys({ ...dependencies, ...devDependencies }).filter(name => name.startsWith("@kongken/")).map(name => name.slice("@kongken/".length));
  };
  const packages = workspace("packages");
  const closure = (dir, seen = new Set()) => {
    for (const name of uses(dir)) {
      if (packages.includes(name) && !seen.has(name)) {
        seen.add(name);
        closure(`packages/${name}`, seen);
      }
    }
    return seen;
  };
  const images = readJSON(root, ".github/docker-images.json").images;
  return {
    apps: Object.fromEntries(workspace("apps").map(name => [name, closure(`apps/${name}`)])),
    packages,
    images,
    imageInputs: Object.fromEntries(images.map(({ image, dockerfile }) => [image, [dockerfile, ...copiedPaths(readFileSync(join(root, dockerfile), "utf8"))]])),
  };
}

// The paths of the build context a Dockerfile copies: every source of a COPY that does not come from another stage.
export function copiedPaths(dockerfile) {
  return dockerfile
    .replace(/\\\r?\n/g, " ")
    .split(/\r?\n/)
    .map(line => line.trim().split(/\s+/))
    .filter(([instruction, ...rest]) => /^(COPY|ADD)$/i.test(instruction) && !rest.some(word => word.startsWith("--from=")))
    .flatMap(([, ...rest]) => rest.filter(word => !word.startsWith("--")).slice(0, -1))
    .map(path => path.replace(/^\.\//, "").replace(/\/$/, ""));
}

const service = name => (SERVICES.includes(name) ? ["go", `service:${name}`] : null);

// The areas one changed file belongs to. `[]` is a file only the repository checks read; `null` is a file no rule
// knows, which runs everything.
export function areasOf(file, repo) {
  const [top, second = ""] = file.split("/");
  const nested = file.split("/").length > 2;
  const allApps = Object.keys(repo.apps).map(name => `app:${name}`);

  switch (top) {
    case "docs":
      return [];
    case "apps":
      return second in repo.apps && nested ? [`app:${second}`] : null;
    case "packages": {
      if (!repo.packages.includes(second)) return null;
      const dependents = Object.keys(repo.apps).filter(name => repo.apps[name].has(second)).map(name => `app:${name}`);
      // Go tests read these two: the region index and the fixtures both sides are checked against.
      return ["packages", ...dependents, ...(["geo-data", "fixtures"].includes(second) ? ["go"] : [])];
    }
    case "pkg":
    case "proto":
      return ["go", "go-shared"];
    case "internal":
      if (second === "platform") return ["go", "go-shared"];
      if (second === "e2e") return ["go", "e2e"];
      if (second === "release") return ["go"];
      // The region, world and share-geometry data of Tripmap is compared with packages/geo-data by trip-map's tests.
      if (second === "tripmap" && file.endsWith(".json")) return [...service(second), "app:trip-map"];
      return service(second);
    case "migrations":
      // Timeline's database tests install the shared plan, which holds Tripmap's migrations too.
      return second === "tripmap" ? [...service(second), "shared-migrations"] : service(second);
    case "cmd":
      if (second === "migrate-shared") return ["go", "shared-migrations"];
      if (second === "dev-secrets") return ["go", "script:flight-image-smoke"];
      if (second === "storage-init") return service("filesrv");
      if (["migrate-gen", "vapid-keygen"].includes(second)) return ["go"];
      return service(SERVICES.find(name => second === name || second.startsWith(`${name}-`)));
    case "deploy": {
      if (second === "reverse-proxy") return ["go", "gateway"];
      if (["k8s", "postgres", "sql", "compose.stack.example.yaml", "validate-timeline.sh"].includes(second)) return ["go"];
      const app = second.replace(/-web$/, "");
      if ((second.endsWith("-web") || second === "homepage") && app in repo.apps) return ["go", `app:${app}`];
      return service(second);
    }
    case "e2e":
      return second === "gateway" ? ["gateway"] : null;
    case "scripts":
      if (/^(flight-image|[a-z-]+-web)-smoke\.sh$/.test(second)) return [`script:${second.slice(0, -".sh".length)}`];
      if (/^flight-preview-(acceptance|catalog)\.sh$/.test(second)) return ["go", "script:flight-preview"];
      if (["real-mail-stack.sh", "test-external-browser.mjs"].includes(second)) return ["go"];
      if (second === "go-test-shard.sh") return ["script:go-test-shard"];
      if (["check-doc-links.sh", "normalize-generated-api.mjs"].includes(second)) return [];
      return null;
    case ".github":
      if (file === ".github/workflows/ci.yml") return ["every-job"];
      if (file === ".github/workflows/docker-publish.yml" || file === ".github/docker-images.json") return ["every-image"];
      return null;
    case ".dockerignore":
      return ["every-image", ...Object.keys(repo.imageInputs).map(name => `image:${name}`)];
    case "package.json":
    case "package-lock.json":
      return ["packages", ...allApps];
    case "go.mod":
    case "go.sum":
      return ["go", "go-shared"];
    case "Makefile":
    case "buf.yaml":
    case "buf.gen.yaml":
    case "compose.yaml":
    case "preview.jpg":
    case ".env.example":
    case ".gitignore":
    case ".oxlintrc.json":
      return [];
  }
  if (second === "" && top.endsWith(".md")) return [];
  const config = /^config\.([a-z]+)\.example\.yaml$/.exec(file);
  return config ? service(config[1]) : null;
}

// The jobs, applications and images a set of changed files needs. `null` files means "not known": everything.
export function scopeOf(files, repo) {
  const everything = reason => ({ reason, jobs: Object.keys(JOBS), apps: Object.keys(repo.apps), images: repo.images });
  if (files === null) return everything("a full run");

  const areas = new Set();
  for (const file of files) {
    const found = areasOf(file, repo);
    if (found === null) return everything(`${JSON.stringify(file)} belongs to no known area`);
    found.forEach(area => areas.add(area));
  }
  for (const [image, inputs] of Object.entries(repo.imageInputs)) {
    if (files.some(file => inputs.some(path => file === path || file.startsWith(`${path}/`)))) areas.add(`image:${image}`);
  }

  const everyJob = areas.has("every-job");
  return {
    reason: `${files.length} changed file(s)`,
    jobs: Object.keys(JOBS).filter(job => everyJob || JOBS[job].some(area => areas.has(area))),
    apps: Object.keys(repo.apps).filter(name => everyJob || areas.has(`app:${name}`)),
    images: repo.images.filter(({ image }) => areas.has("every-image") || areas.has(`image:${image}`)),
  };
}

// The changed files of the event, or null when they cannot be told. Renames count as both paths.
export function changedFiles({ event, before, root = ROOT }) {
  const git = (...args) => execFileSync("git", args, { cwd: root, encoding: "utf8", maxBuffer: 64 << 20, stdio: ["ignore", "pipe", "pipe"] });
  const diff = (from, to) => git("diff", "--name-only", "--no-renames", "-z", from, to, "--").split("\0").filter(Boolean);
  try {
    if (event === "pull_request") {
      git("rev-parse", "--verify", "--quiet", "HEAD^2"); // the merge commit GitHub checks out; anything else is not a comparison
      return diff("HEAD^1", "HEAD");
    }
    if (event === "push" && /^[0-9a-f]{40,64}$/.test(before ?? "") && !/^0+$/.test(before)) {
      git("merge-base", "--is-ancestor", before, "HEAD"); // a forced push has no usable previous commit
      return diff(before, "HEAD");
    }
  } catch (error) {
    console.error(`The change cannot be compared, running everything: ${error.message.split("\n")[0]}`);
  }
  return null;
}

// The matrix entries of docker-publish.yml: build arguments as the multi-line text the build action takes.
export const imageMatrix = images => images.map(({ image, suffix, dockerfile, build_args = [] }) => ({ image, suffix, dockerfile, build_args: build_args.join("\n") }));

function main([mode, ...args]) {
  const repo = readRepository();
  if (mode === "explain") {
    const { reason, jobs, apps, images } = scopeOf(args, repo);
    console.log(JSON.stringify({ reason, jobs, apps, images: images.map(({ image }) => image) }, null, 2));
    return;
  }
  if (mode !== "ci" && mode !== "images") throw new Error("usage: ci-scope.mjs ci | images | explain <file>...");

  const { EVENT: event, BEFORE: before, GITHUB_OUTPUT: output, GITHUB_STEP_SUMMARY: summary } = process.env;
  // Only a pull request builds some of the images: main and tags publish all of them under the same tags.
  const files = mode === "images" && event !== "pull_request" ? null : changedFiles({ event, before });
  const scope = scopeOf(files, repo);
  const list = names => names.join(", ") || "none";
  const outputs = mode === "ci" ? { jobs: scope.jobs, apps: frontendMatrix(scope.apps) } : { images: imageMatrix(scope.images) };
  const report =
    mode === "ci"
      ? [`Scope: ${scope.reason}.`, `Frontend applications: ${list(scope.apps)}.`, `Jobs: ${list(scope.jobs)}.`, `Skipped: ${list(Object.keys(JOBS).filter(job => !scope.jobs.includes(job)))}.`]
      : [`Scope: ${scope.reason}.`, `Images: ${list(scope.images.map(({ image }) => image))}.`];

  console.log(report.join("\n"));
  if (output) appendFileSync(output, Object.entries(outputs).map(([name, value]) => `${name}=${JSON.stringify(value)}\n`).join(""));
  if (summary) appendFileSync(summary, report.map(line => `- ${line}\n`).join(""));
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
