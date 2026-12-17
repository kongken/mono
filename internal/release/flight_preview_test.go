package release_test

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	bffconfig "github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/gateway"
	flightconfig "github.com/kongken/mono/internal/flight/config"
	"gopkg.in/yaml.v3"
)

// The flight preview (docs/flight/preview.md) is a set of files: an image recipe, a service configuration, a BFF
// overlay and a compose overlay. Nothing compiles them together, so these tests read the real files and check the
// properties the preview depends on: the image is built from flight's own code only and carries no data, the
// configuration passes the services' own validation, the BFF overlay switches on exactly flight, and the compose
// overlay publishes no port of flight.

func readFile(t *testing.T, rel string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot(t), rel))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// dockerCopies returns the source paths of the COPY instructions of the first (build) stage, and the instruction
// lines of the whole file.
func dockerCopies(t *testing.T, rel string) (buildSources []string, lines []string) {
	t.Helper()
	stage := 0
	sc := bufio.NewScanner(bytes.NewReader(readFile(t, rel)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
		fields := strings.Fields(line)
		switch strings.ToUpper(fields[0]) {
		case "FROM":
			stage++
		case "COPY":
			if stage == 1 && !strings.HasPrefix(fields[1], "--") {
				buildSources = append(buildSources, fields[1:len(fields)-1]...)
			}
		}
	}
	return buildSources, lines
}

func TestFlightImageIsBuiltFromFlightAndPlatformOnly(t *testing.T) {
	root := moduleRoot(t)
	sources, lines := dockerCopies(t, "deploy/flight/Dockerfile")
	for _, src := range sources {
		if _, err := os.Stat(filepath.Join(root, src)); err != nil {
			t.Errorf("the image copies %q, which is not in the repository", src)
		}
	}
	// The set of packages the isolated build compiles and tests (tests included) must lie inside what it copies.
	cmd := exec.Command("go", "list", "-buildvcs=false", "-deps", "-test", "-f", "{{.ImportPath}}", "./cmd/flight/...", "./internal/flight/...", "./internal/platform/...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	const module = "github.com/kongken/mono/"
	covered := func(pkg string) bool {
		for _, src := range sources {
			if pkg == src || strings.HasPrefix(pkg, strings.TrimSuffix(src, "/")+"/") {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	for _, imp := range strings.Fields(string(out)) {
		if !strings.HasPrefix(imp, module) {
			continue
		}
		pkg := strings.TrimPrefix(imp, module)
		if i := strings.Index(pkg, " ["); i >= 0 {
			pkg = pkg[:i]
		}
		pkg = strings.TrimSuffix(strings.TrimSuffix(pkg, ".test"), "_test")
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		if !covered(pkg) {
			t.Errorf("package %s is used by flight's isolated build but the image does not copy it", pkg)
		}
		for _, other := range []string{"bff", "tripmap", "timeline", "metro", "usersrv", "filesrv"} {
			if pkg == "internal/"+other || strings.HasPrefix(pkg, "internal/"+other+"/") || pkg == "cmd/"+other {
				t.Errorf("flight's isolated build reaches %s", pkg)
			}
		}
	}
	// No other business code, and no data or credential, is copied into the build.
	for _, src := range sources {
		base := filepath.ToSlash(filepath.Clean(src))
		for _, banned := range []string{"internal/bff", "internal/tripmap", "internal/timeline", "internal/metro", "internal/usersrv", "internal/filesrv", "cmd/bff", "apps", "packages", "deploy/secrets", "dev-secrets", "secrets"} {
			if base == banned || strings.HasPrefix(base, banned+"/") {
				t.Errorf("the flight image copies %q", src)
			}
		}
		lower := strings.ToLower(base)
		if strings.Contains(lower, "airports") || strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".env") {
			t.Errorf("the flight image copies data or a credential: %q", src)
		}
	}
	// Run time: the final stage takes the binary and nothing else, as a non-root user, with no build argument.
	final := false
	for _, line := range lines {
		fields := strings.Fields(line)
		switch strings.ToUpper(fields[0]) {
		case "FROM":
			final = strings.Contains(line, "distroless/static") && strings.Contains(line, "nonroot")
		case "COPY":
			if final && !strings.HasPrefix(line, "COPY --from=build /flight /flight") {
				t.Errorf("the final stage copies more than the binary: %s", line)
			}
		case "ARG":
			t.Errorf("the flight image takes no build argument (no address or secret is baked in): %s", line)
		}
	}
	if !final {
		t.Error("the final stage must be distroless static nonroot")
	}
}

func TestFlightPreviewServiceConfigIsValid(t *testing.T) {
	var cfg flightconfig.AppConfig
	if err := yaml.Unmarshal(readFile(t, "deploy/flight/config.flight.preview.example.yaml"), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.GRPC.Transport != "tls" || cfg.GRPC.CertFile == "" || cfg.GRPC.KeyFile == "" {
		t.Errorf("the preview serves signed gRPC over TLS by default: %+v", cfg.GRPC)
	}
	if cfg.InternalAuth.Audience != "flight" || cfg.InternalAuth.Issuer != "tripmap-bff" {
		t.Errorf("internal_auth drifted: %+v", cfg.InternalAuth)
	}
	for _, key := range cfg.InternalAuth.TrustedKeys {
		if key.PublicKey != "" || !strings.HasSuffix(key.PublicKeyFile, ".pub") {
			t.Errorf("trusted keys are public key files, never inline or private material: %+v", key)
		}
	}
	if !strings.HasPrefix(cfg.Catalog.Path, "/catalog/") {
		t.Errorf("the catalogue is a mounted file, not part of the image: %q", cfg.Catalog.Path)
	}
}

// The overlay is merged into the shipped BFF example the way an operator would: only flight becomes active, the
// result validates, the preview origin is an exact entry, and nothing else of the BFF changes.
func TestFlightPreviewBFFOverlayEnablesOnlyFlight(t *testing.T) {
	overlayRaw := readFile(t, "deploy/flight/config.bff.flight-preview.example.yaml")
	var shape map[string]any
	if err := yaml.Unmarshal(overlayRaw, &shape); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range shape {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != "cors_allowed_origins,grpc,upstreams" {
		t.Fatalf("the overlay touches %v; it may only add flight's upstream, gRPC service and origin", keys)
	}

	var base, overlay bffconfig.Config
	if err := yaml.Unmarshal(readFile(t, "config.bff.example.yaml"), &base); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(overlayRaw, &overlay); err != nil {
		t.Fatal(err)
	}
	if len(overlay.Upstreams) != 1 || overlay.Upstreams["flight"] == "" || len(overlay.GRPC.Services) != 1 || overlay.GRPC.Services["flight"].Address == "" {
		t.Fatalf("the overlay must configure flight and only flight: %v %v", overlay.Upstreams, overlay.GRPC.Services)
	}
	if base.Upstreams["flight"] != "" {
		t.Fatal("the BFF example must keep flight disabled")
	}
	before := len(gateway.Active(gateway.Services, base.Upstreams))

	merged := base
	merged.Upstreams = map[string]string{}
	for k, v := range base.Upstreams {
		merged.Upstreams[k] = v
	}
	merged.Upstreams["flight"] = overlay.Upstreams["flight"]
	merged.GRPC.Services = map[string]bffconfig.GRPCService{}
	for k, v := range base.GRPC.Services {
		merged.GRPC.Services[k] = v
	}
	merged.GRPC.Services["flight"] = overlay.GRPC.Services["flight"]
	merged.GRPC.CAFile = overlay.GRPC.CAFile
	merged.CORSAllowedOrigins = append(slices.Clone(base.CORSAllowedOrigins), overlay.CORSAllowedOrigins...)

	active := gateway.Active(gateway.Services, merged.Upstreams)
	if len(active) != before+1 || !slices.Contains(gateway.Names(active), "flight") {
		t.Fatalf("active services %v, want the example's plus flight only", gateway.Names(active))
	}
	if err := merged.Validate(gateway.Names(active)); err != nil {
		t.Fatal(err)
	}
	if err := merged.ValidateInternal(gateway.GRPCNames(active)); err != nil {
		t.Fatal(err)
	}
	if overlay.GRPC.CAFile != "/secrets/ca-bundle.pem" {
		t.Errorf("the overlay's ca_file names a NEW bundle file, never the existing CA file: %q", overlay.GRPC.CAFile)
	}
	flight := merged.GRPC.Services["flight"]
	if flight.Transport != "tls" || flight.ServerName == "" || merged.GRPC.CAFile == "" {
		t.Errorf("the preview verifies flight's certificate: %+v ca=%q", flight, merged.GRPC.CAFile)
	}
	if len(overlay.CORSAllowedOrigins) != 1 || overlay.CORSAllowedOrigins[0] != "https://flight.example.com" {
		t.Errorf("the overlay admits exactly one origin: %v", overlay.CORSAllowedOrigins)
	}
	for _, origin := range merged.CORSAllowedOrigins {
		if strings.Contains(origin, "*") || strings.HasSuffix(origin, "/") {
			t.Errorf("origins are exact: %q", origin)
		}
	}
}

type composeFile struct {
	Services map[string]struct {
		Image       string         `yaml:"image"`
		Ports       []any          `yaml:"ports"`
		Expose      []string       `yaml:"expose"`
		Volumes     []string       `yaml:"volumes"`
		DependsOn   any            `yaml:"depends_on"`
		Networks    []string       `yaml:"networks"`
		Environment map[string]any `yaml:"environment"`
		Build       struct {
			Context    string            `yaml:"context"`
			Dockerfile string            `yaml:"dockerfile"`
			Args       map[string]string `yaml:"args"`
		} `yaml:"build"`
	} `yaml:"services"`
}

func TestFlightPreviewComposeOverlayExposesNothing(t *testing.T) {
	var overlay, stack composeFile
	if err := yaml.Unmarshal(readFile(t, "deploy/flight/compose.preview.example.yaml"), &overlay); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(readFile(t, "deploy/compose.stack.example.yaml"), &stack); err != nil {
		t.Fatal(err)
	}
	for name := range stack.Services {
		if strings.Contains(name, "flight") {
			t.Fatalf("the base stack must not contain %q: the preview is opt-in", name)
		}
	}
	for _, name := range []string{"flight", "flight-web", "bff"} {
		if _, ok := overlay.Services[name]; !ok {
			t.Fatalf("the overlay has no %s service", name)
		}
	}
	if len(overlay.Services) != 3 {
		t.Errorf("the overlay changes only flight, flight-web and the BFF's CA mount: %d services", len(overlay.Services))
	}
	for _, name := range []string{"flight", "flight-web"} {
		if len(overlay.Services[name].Ports) != 0 {
			t.Errorf("%s publishes a host port: %v", name, overlay.Services[name].Ports)
		}
	}
	flight := overlay.Services["flight"]
	if flight.Image != "ghcr.io/kongken/mono-flight:main" || !slices.Equal(flight.Networks, []string{"internal"}) || !slices.Equal(flight.Expose, []string{"18092", "18093"}) {
		t.Errorf("flight is an internal-network service on the published image: %+v", flight)
	}
	if len(flight.Volumes) == 0 {
		t.Error("flight mounts its configuration, catalogue and keys")
	}
	catalog := false
	for _, v := range flight.Volumes {
		if !strings.HasSuffix(v, ":ro") {
			t.Errorf("flight's mount %q must be read-only", v)
		}
		catalog = catalog || strings.Contains(v, "airports.pilot.json:/catalog/airports.pilot.json:ro")
	}
	if !catalog {
		t.Error("the catalogue is a read-only mount")
	}
	// The BFF has ONE trust pool for all its TLS upstreams (grpc.ca_file): the overlay adds a bundle file and never
	// writes over the stack's existing CA mount.
	for _, v := range overlay.Services["bff"].Volumes {
		if strings.Contains(v, ":/secrets/ca.pem") {
			t.Errorf("the overlay must not replace the BFF's existing CA mount: %q", v)
		}
	}
	if overlay.Services["bff"].Volumes == nil || !strings.HasPrefix(overlay.Services["bff"].Volumes[0], "./secrets/ca-bundle.pem:/secrets/ca-bundle.pem") {
		t.Errorf("the BFF's extra mount is the CA bundle: %v", overlay.Services["bff"].Volumes)
	}
	if overlay.Services["bff"].DependsOn != nil {
		t.Error("the BFF must not depend on flight: an outage of flight must not stop the BFF or other products")
	}
	web := overlay.Services["flight-web"]
	if got := web.Build.Args["VITE_API_BASE_URL"]; !strings.HasPrefix(got, "https://") || !strings.Contains(got, "example.com") {
		t.Errorf("flight-web is built for an absolute https API address (a reserved example here): %q", got)
	}
	if web.Build.Dockerfile != "deploy/flight-web/Dockerfile" || web.Image != "" {
		t.Errorf("flight-web is built from its Dockerfile, not pulled: %+v", web)
	}
}
