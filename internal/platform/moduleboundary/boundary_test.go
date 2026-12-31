package moduleboundary_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var businessTrees = []string{"bff", "tripmap", "timeline", "metro", "usersrv", "filesrv", "flight", "mail", "billing"}

// Each service binary must only depend on its own business tree and platform:
// no business tree may reach into another, and the BFF reaches products only
// through their proto contracts.
var boundaries = forbidOtherTrees(map[string]string{
	"bff":      "bff",
	"tripmap":  "tripmap",
	"metro":    "metro",
	"usersrv":  "usersrv",
	"timeline": "timeline",
	"filesrv":  "filesrv",
	"mail":     "mail",
	"billing":  "billing",
	// The flight service and its offline catalog tools (airport importer, airline seed checker) share one business tree.
	"flight":                    "flight",
	"flight-import-airports":    "flight",
	"flight-import-ourairports": "flight",
	"flight-airportdb":          "flight",
	"flight-check-airlines":     "flight",
	// The offline route-resilience PoC (internal/flight/poc) is a standalone subpackage of the flight tree.
	"flight-poc": "flight",
	// The operator tool is part of the usersrv image tree and has the same limits.
	"usersrv-admin": "usersrv",
	// The storage bootstrap tool reads filesrv's configuration and nothing else.
	"storage-init": "filesrv",
})

// forbidOtherTrees maps every cmd/<name> to the business trees it must not reach:
// all trees but its own.
func forbidOtherTrees(own map[string]string) map[string][]string {
	trees := businessTrees
	out := map[string][]string{}
	for cmd, tree := range own {
		var forbidden []string
		for _, other := range trees {
			if other != tree {
				forbidden = append(forbidden, "github.com/kongken/mono/internal/"+other)
			}
		}
		out["github.com/kongken/mono/cmd/"+cmd] = forbidden
	}
	return out
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func TestServiceImportBoundaries(t *testing.T) {
	root := moduleRoot(t)
	checked := 0
	for entry, forbiddenTrees := range boundaries {
		// Service images only copy their own cmd/ and business tree, so the other
		// service's entry point is absent there; the image build itself enforces
		// the boundary in that case.
		dir := filepath.Join(root, "cmd", filepath.Base(entry))
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		checked++
		cmd := exec.Command("go", "list", "-buildvcs=false", "-deps", "-f", "{{.ImportPath}}", entry)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			var stderr []byte
			if ee, ok := err.(*exec.ExitError); ok {
				stderr = ee.Stderr
			}
			t.Fatalf("go list -deps %s: %v\n%s", entry, err, stderr)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			for _, forbidden := range forbiddenTrees {
				if line == forbidden || strings.HasPrefix(line, forbidden+"/") {
					t.Fatalf("%s must not import %s (found %s)", entry, forbidden, line)
				}
			}
		}
	}
	if checked == 0 {
		t.Skip("no service entry point present")
	}
}

// depsOf lists the import paths a package pattern depends on (tests excluded).
func depsOf(t *testing.T, pattern string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-buildvcs=false", "-deps", "-f", "{{.ImportPath}}", pattern)
	cmd.Dir = moduleRoot(t)
	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = ee.Stderr
		}
		t.Fatalf("go list -deps %s: %v\n%s", pattern, err, stderr)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

func hasTree(path, tree string) bool {
	root := "github.com/kongken/mono/internal/" + tree
	return path == root || strings.HasPrefix(path, root+"/")
}

// hasDir reports whether a slash-separated path relative to the module root exists.
func hasDir(root, pattern string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(pattern)))
	return err == nil
}

// presentPatterns returns the package patterns whose directory this build context
// actually has. Service images copy only their own cmd/ and business tree, so the
// metro image has no cmd/metro-osm-build and the flight image has no cmd/metro; a
// full checkout has every one of them.
func presentPatterns(t *testing.T, patterns ...string) []string {
	t.Helper()
	root := moduleRoot(t)
	out := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		if hasDir(root, strings.TrimPrefix(pattern, "./")) {
			out = append(out, pattern)
		}
	}
	if len(out) == 0 {
		t.Skip("none of the named packages is in this build context")
	}
	return out
}

// depsOfPresent is depsOf for a pattern that may be absent from a pruned build
// context: an absent directory yields no dependencies instead of failing go list.
func depsOfPresent(t *testing.T, pattern string) []string {
	t.Helper()
	if !hasDir(moduleRoot(t), strings.TrimPrefix(pattern, "./")) {
		return nil
	}
	return depsOf(t, pattern)
}

// TestMetroImageBoundaryChecksRunInThePrunedContext is the guard on the guard. The metro
// image copies cmd/metro, internal/metro and internal/platform but not cmd/metro-osm-build,
// so TestMetroOSMBuildIsOffline must skip exactly that command and still run everything else.
// This builds a temporary tree shaped like the metro image and runs the same checks against
// it, so a future change that turns the skip into a blanket pass — or that starts needing a
// directory the image does not have — fails here instead of in the image build.
func TestMetroImageBoundaryChecksRunInThePrunedContext(t *testing.T) {
	root := moduleRoot(t)
	// What deploy/metro/Dockerfile copies, relative to the module root.
	copied := []string{
		"cmd/metro", "internal/metro", "internal/platform", "pkg",
		"migrations/timeline", "migrations/tripmap", "migrations/metro",
	}
	for _, dir := range copied {
		if !hasDir(root, dir) {
			t.Skipf("a full checkout has %s; this context does not", dir)
		}
	}
	pruned, err := os.MkdirTemp("", "metro-image-context-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(pruned)
	for _, dir := range copied {
		if err := copyTree(filepath.Join(root, filepath.FromSlash(dir)), filepath.Join(pruned, filepath.FromSlash(dir))); err != nil {
			t.Fatalf("stage %s: %v", dir, err)
		}
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pruned, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The extractor's command is what the metro image does not have.
	if hasDir(pruned, "cmd/metro-osm-build") {
		t.Fatal("the staged context must not contain cmd/metro-osm-build")
	}
	// The package it needs is copied, so the checks that read it must still run.
	if !hasDir(pruned, "internal/metro/osmgeo") {
		t.Fatal("the staged context should contain internal/metro/osmgeo")
	}
	cmd := exec.Command("go", "test", "-count=1", "-run", "^TestMetroOSMBuildIsOffline$", "./internal/platform/moduleboundary/")
	cmd.Dir = pruned
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the metro image context must pass the boundary test: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ok") && !strings.Contains(string(out), "SKIP") {
		t.Fatalf("the boundary test did not report a result:\n%s", out)
	}
}

// copyTree copies a directory tree, keeping file modes.
func copyTree(from, to string) error {
	return filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// A business tree never imports another business tree, in any of its packages,
// not only along the path to its entry point: services reach each other through
// generated proto contracts only.
func TestBusinessTreesDoNotImportEachOther(t *testing.T) {
	root := moduleRoot(t)
	for _, tree := range businessTrees {
		dir := filepath.Join(root, "internal", tree)
		if _, err := os.Stat(dir); err != nil {
			continue // service images copy only their own tree
		}
		for _, dep := range depsOf(t, "./internal/"+tree+"/...") {
			for _, other := range businessTrees {
				if other != tree && hasTree(dep, other) {
					t.Errorf("internal/%s must not import internal/%s (found %s)", tree, other, dep)
				}
			}
		}
	}
}

// Inside the BFF the packages of the products do not import each other either. Payments are shared by the
// products that sell something: they may import internal/bff/billing, which knows none of them.
func TestBFFProductsDoNotImportEachOther(t *testing.T) {
	root := moduleRoot(t)
	const shared = "billing"
	products := []string{"tripmap", "metro", "timeline", "flight", "mail", shared}
	for _, product := range products {
		if _, err := os.Stat(filepath.Join(root, "internal", "bff", product)); err != nil {
			continue // service images copy only their own tree
		}
		for _, dep := range depsOf(t, "./internal/bff/"+product+"/...") {
			for _, other := range products {
				if other != product && other != shared && hasTree(dep, "bff/"+other) {
					t.Errorf("internal/bff/%s must not import internal/bff/%s (found %s)", product, other, dep)
				}
			}
		}
	}
}

// The offline route-resilience PoC (docs/flight/poc.md) stays a standalone
// leaf: internal/flight/poc and cmd/flight-poc use the standard library only
// (plus each other), and none of the flight service's entry points links the PoC,
// so the isolated flight image and its dependency set do not change.
func TestFlightPOCIsStandalone(t *testing.T) {
	root := moduleRoot(t)
	const pocPkg = "github.com/kongken/mono/internal/flight/poc"
	const pocCmd = "github.com/kongken/mono/cmd/flight-poc"
	if _, err := os.Stat(filepath.Join(root, "internal", "flight", "poc")); err != nil {
		t.Skip("no flight PoC package")
	}
	allowed := map[string]map[string]bool{
		"./internal/flight/poc": {pocPkg: true},
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", "flight-poc")); err == nil {
		allowed["./cmd/flight-poc"] = map[string]bool{pocPkg: true, pocCmd: true}
	}
	for pattern, ok := range allowed {
		for _, dep := range depsOf(t, pattern) {
			first, _, _ := strings.Cut(dep, "/")
			if strings.Contains(first, ".") && !ok[dep] {
				t.Errorf("%s must use the standard library only (found %s)", pattern, dep)
			}
		}
	}
	for _, entry := range []string{"flight", "flight-import-airports", "flight-check-airlines"} {
		if _, err := os.Stat(filepath.Join(root, "cmd", entry)); err != nil {
			continue
		}
		for _, dep := range depsOf(t, "./cmd/"+entry) {
			if dep == pocPkg {
				t.Errorf("cmd/%s must not depend on the offline PoC (found %s)", entry, dep)
			}
		}
	}
}

// The full OurAirports importer owns an independent offline format. Neither
// the existing catalog tools nor flight's runtime may acquire this dependency.
func TestOurAirportsIsStandalone(t *testing.T) {
	root := moduleRoot(t)
	const pkg = "github.com/kongken/mono/internal/flight/ourairports"
	const cmd = "github.com/kongken/mono/cmd/flight-import-ourairports"
	if _, err := os.Stat(filepath.Join(root, "internal", "flight", "ourairports")); err != nil {
		t.Skip("no full OurAirports importer")
	}
	for _, pattern := range []string{"./internal/flight/ourairports", "./cmd/flight-import-ourairports"} {
		// Service images copy only the online sources, so a pruned build
		// context may lack the offline command (or package) directory.
		// A full checkout has both and is still fully checked.
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pattern))); err != nil {
			continue
		}
		for _, dep := range depsOf(t, pattern) {
			first, _, _ := strings.Cut(dep, "/")
			if strings.Contains(first, ".") && dep != pkg && dep != cmd {
				t.Errorf("%s must use only the standard library and its offline package (found %s)", pattern, dep)
			}
		}
	}
	for _, entry := range []string{"flight", "flight-import-airports", "flight-check-airlines", "flight-poc"} {
		if _, err := os.Stat(filepath.Join(root, "cmd", entry)); err != nil {
			continue
		}
		for _, dep := range depsOf(t, "./cmd/"+entry) {
			if dep == pkg {
				t.Errorf("cmd/%s must not link the full offline importer", entry)
			}
		}
	}
}

// The global airport directory reads the importer's published files, not its code: the
// artifact format is the only interface between the two (docs/flight/airport-directory.md).
// The service may link the reader but never the CSV importer, and the reader's runtime
// dependencies stay the standard library.
func TestAirportDirectoryReadsTheArtifactOnly(t *testing.T) {
	root := moduleRoot(t)
	const importer = "github.com/kongken/mono/internal/flight/ourairports"
	const reader = "github.com/kongken/mono/internal/flight/airportdir"
	if _, err := os.Stat(filepath.Join(root, "internal", "flight", "airportdir")); err != nil {
		t.Skip("no global airport directory")
	}
	for _, dep := range depsOf(t, "./internal/flight/airportdir") {
		first, _, _ := strings.Cut(dep, "/")
		if strings.Contains(first, ".") && dep != reader {
			t.Errorf("internal/flight/airportdir must use the standard library only (found %s)", dep)
		}
	}
	linked := false
	for _, dep := range depsOf(t, "./cmd/flight") {
		if dep == importer {
			t.Errorf("cmd/flight must not link the CSV importer (found %s)", dep)
		}
		linked = linked || dep == reader
	}
	if !linked {
		t.Error("cmd/flight should link the airport directory reader")
	}
	for _, entry := range []string{"flight-import-airports", "flight-check-airlines", "flight-import-ourairports", "flight-poc"} {
		if _, err := os.Stat(filepath.Join(root, "cmd", entry)); err != nil {
			continue
		}
		for _, dep := range depsOf(t, "./cmd/"+entry) {
			if dep == reader {
				t.Errorf("cmd/%s must not link the directory reader", entry)
			}
		}
	}
}

// The PostgreSQL airport directory (docs/flight/airport-directory-postgres.md) has a read side the
// service links and a write side only the operator tool links, so the privileges of the two database
// roles match the code that uses them. Neither side links the CSV importer; the service never links
// the write side.
func TestAirportDatabaseSeparatesReadAndWrite(t *testing.T) {
	root := moduleRoot(t)
	const (
		importer = "github.com/kongken/mono/internal/flight/ourairports"
		reader   = "github.com/kongken/mono/internal/flight/airportdb"
		writer   = "github.com/kongken/mono/internal/flight/airportdbimport"
	)
	if _, err := os.Stat(filepath.Join(root, "internal", "flight", "airportdb")); err != nil {
		t.Skip("no PostgreSQL airport directory")
	}
	for _, dep := range depsOf(t, "./cmd/flight") {
		switch dep {
		case writer:
			t.Errorf("cmd/flight must not link the database import/publish code (found %s)", dep)
		case importer:
			t.Errorf("cmd/flight must not link the CSV importer (found %s)", dep)
		}
	}
	for _, dep := range depsOf(t, "./internal/flight/airportdb") {
		if dep == writer || dep == importer {
			t.Errorf("internal/flight/airportdb is read-only and must not import %s", dep)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", "flight-airportdb")); err == nil {
		for _, dep := range depsOf(t, "./cmd/flight-airportdb") {
			if dep == importer {
				t.Errorf("cmd/flight-airportdb reads the published artifact format and must not link the CSV importer (found %s)", dep)
			}
		}
	}
	// No other entry point links the database code.
	entries, err := os.ReadDir(filepath.Join(root, "cmd"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "flight" || e.Name() == "flight-airportdb" {
			continue
		}
		for _, dep := range depsOf(t, "./cmd/"+e.Name()) {
			if dep == reader || dep == writer {
				t.Errorf("cmd/%s must not link the airport directory database code (found %s)", e.Name(), dep)
			}
		}
	}
	// The read side holds no statement that changes data or schema.
	files, err := filepath.Glob(filepath.Join(root, "internal", "flight", "airportdb", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("airportdb sources: %v", err)
	}
	write := regexp.MustCompile(`(?i)\b(insert\s+into|update\s+\w+\s+set|delete\s+from|truncate|alter\s+table|drop\s+table|create\s+table|copy\s+\w+\s+from)\b`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := write.Find(b); m != nil {
			t.Errorf("%s contains a data-changing statement (%q); the read side must only SELECT", filepath.Base(f), m)
		}
	}
}

// internal/platform is shared by every service and so depends on none of them.
func TestPlatformDoesNotDependOnBusinessTrees(t *testing.T) {
	if _, err := os.Stat(filepath.Join(moduleRoot(t), "internal", "platform")); err != nil {
		t.Skip("no platform tree")
	}
	for _, dep := range depsOf(t, "./internal/platform/...") {
		for _, tree := range businessTrees {
			if hasTree(dep, tree) {
				t.Errorf("internal/platform must not import internal/%s (found %s)", tree, dep)
			}
		}
	}
}

// The S3 client lives in internal/platform/blobstore and is held by the file
// service and the storage bootstrap tool only (ADR 0003). Every other service
// entry point (tripmap, timeline, the BFF, ...) holds opaque file references and
// must not reach the S3 client or the AWS SDK.
var s3Holders = map[string]bool{
	"cmd/filesrv":      true,
	"cmd/storage-init": true,
}

func TestOnlyFileServiceAndStorageInitDependOnS3(t *testing.T) {
	root := moduleRoot(t)
	entries, err := os.ReadDir(filepath.Join(root, "cmd"))
	if err != nil {
		t.Skip("no cmd tree")
	}
	checked := 0
	for _, e := range entries {
		if !e.IsDir() || s3Holders["cmd/"+e.Name()] {
			continue
		}
		checked++
		for _, dep := range depsOf(t, "./cmd/"+e.Name()) {
			if dep == "github.com/kongken/mono/internal/platform/blobstore" {
				t.Errorf("cmd/%s must not depend on the platform S3 client (found %s)", e.Name(), dep)
			}
		}
	}
	if checked == 0 {
		t.Skip("no service entry points to check")
	}
}

// Nothing in the repository imports the AWS SDK directly except the platform
// S3 client and the storage bootstrap tool (the SDK also appears transitively
// through framework dependencies, so only direct imports are meaningful).
func TestAWSSDKImportedOnlyByBlobstoreAndStorageInit(t *testing.T) {
	root := moduleRoot(t)
	cmd := exec.Command("go", "list", "-buildvcs=false", "-f",
		"{{.ImportPath}}|{{join .Imports \" \"}}", "./internal/...", "./cmd/...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	allowed := map[string]bool{
		"github.com/kongken/mono/internal/platform/blobstore": true,
		"github.com/kongken/mono/cmd/storage-init":            true,
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, imports, _ := strings.Cut(line, "|")
		if allowed[pkg] {
			continue
		}
		for _, imp := range strings.Fields(imports) {
			if strings.HasPrefix(imp, "github.com/aws/aws-sdk-go") {
				t.Errorf("%s must not import the AWS SDK directly (found %s)", pkg, imp)
			}
		}
	}
}

// The flight catalog is released by the BFF (docs/flight/catalog-release.md): filesrv stores the
// versions and the BFF relays one into flight over flight's own signed RPC. flight therefore never
// holds a filesrv client or contract, nor any object-store code, and filesrv never holds flight's.
func TestFlightAndFilesrvDoNotKnowEachOthersContracts(t *testing.T) {
	root := moduleRoot(t)
	forbidden := map[string][]string{
		"cmd/flight":  {"github.com/kongken/mono/pkg/proto/filesrv", "github.com/kongken/mono/internal/platform/blobstore"},
		"cmd/filesrv": {"github.com/kongken/mono/pkg/proto/flight"},
	}
	for cmd, prefixes := range forbidden {
		if _, err := os.Stat(filepath.Join(root, cmd)); err != nil {
			continue
		}
		for _, dep := range depsOf(t, "./"+cmd) {
			for _, prefix := range prefixes {
				if dep == prefix || strings.HasPrefix(dep, prefix+"/") {
					t.Errorf("%s must not depend on %s (found %s)", cmd, prefix, dep)
				}
			}
		}
	}
}

// The metro geographic extractor (docs/metro/osm-geo.md) is an offline tool of the metro
// business tree: it reads .osm.pbf files and writes a directory. It never links the metro
// service's runtime — no database, no RPC, no generated contract — because the package it
// produces is published to an object store and joined to the catalog only in the browser.
// Its own direct imports stay limited to the standard library and the OSM PBF reader, so
// nothing else can creep into a tool that runs outside every service image.
//
// A service image copies only its own cmd/ and business tree, so the metro image has neither
// the extractor's command nor the flight image's, and cmd/metro is absent from every other
// product's context. Each check therefore names the directory it reads and is skipped when
// that directory is not in the build context; a full checkout has them all and is checked in
// full. TestMetroImageBoundaryChecksRunInThePrunedContext proves the skip is the only reason
// this test can pass without them, so a pruned image cannot hide a real violation.
func TestMetroOSMBuildIsOffline(t *testing.T) {
	root := moduleRoot(t)
	const pkg = "github.com/kongken/mono/internal/metro/osmgeo"
	const tool = "github.com/kongken/mono/cmd/metro-osm-build"
	if !hasDir(root, "internal/metro/osmgeo") {
		t.Skip("no metro OSM extractor")
	}
	forbidden := []string{
		"github.com/kongken/mono/internal/metro/app",
		"github.com/kongken/mono/internal/metro/application",
		"github.com/kongken/mono/internal/metro/ent",
		"github.com/kongken/mono/internal/platform/blobstore",
		"github.com/kongken/mono/pkg/proto/metro",
	}
	for _, pattern := range []string{"./internal/metro/osmgeo", "./cmd/metro-osm-build"} {
		for _, dep := range depsOfPresent(t, pattern) {
			for _, prefix := range forbidden {
				if dep == prefix || strings.HasPrefix(dep, prefix+"/") {
					t.Errorf("%s must not depend on %s (found %s)", pattern, prefix, dep)
				}
			}
		}
	}
	// Direct imports: the standard library, the extractor itself and the OSM reader.
	patterns := presentPatterns(t, "./internal/metro/osmgeo", "./cmd/metro-osm-build")
	args := append([]string{"list", "-buildvcs=false", "-f",
		"{{.ImportPath}}|{{join .Imports \" \"}}"}, patterns...)
	list := exec.Command("go", args...)
	list.Dir = root
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	allowed := map[string]bool{
		pkg:                              true,
		tool:                             true,
		"github.com/paulmach/osm":        true,
		"github.com/paulmach/osm/osmpbf": true,
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name, imports, _ := strings.Cut(line, "|")
		for _, imp := range strings.Fields(imports) {
			first, _, _ := strings.Cut(imp, "/")
			if !strings.Contains(first, ".") {
				continue // standard library
			}
			if !allowed[imp] {
				t.Errorf("%s imports %s; the extractor may import only the standard library and the OSM reader", name, imp)
			}
		}
	}
	// The service never links the extractor, so the metro image does not grow a PBF reader.
	for _, dep := range depsOfPresent(t, "./cmd/metro") {
		if dep == pkg {
			t.Errorf("cmd/metro must not link the offline OSM extractor (found %s)", dep)
		}
	}
}
