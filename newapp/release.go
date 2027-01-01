package newapp

import (
	"fmt"
	"runtime/debug"
	"strings"

	sharedcatalog "github.com/hollis-labs/manifold/catalog"
	"golang.org/x/mod/semver"
)

// GeneratorVersion follows a published CLI whether invoked directly or embedded
// by a host. Source builds and local replacements use the last tested public tool.
var GeneratorVersion = generatorVersion()

func generatorVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, m := range append([]*debug.Module{&info.Main}, info.Deps...) {
			if m.Path == "github.com/hollis-labs/manifold" && m.Replace == nil && semver.IsValid(m.Version) && semver.Prerelease(m.Version) == "" {
				return m.Version
			}
		}
	}
	return "v0.4.2"
}

// DeskRelease identifies the supported composition. Surface pins Go, npm and
// registry together. Apps without shared modules have no collection dependency.
type DeskRelease struct {
	Manifold    string `json:"manifold"`
	Scaffolding string `json:"scaffolding"`
	Folio       string `json:"folio"`
	Surface     string `json:"surface"`
	Substrate   string `json:"substrate"`
	Go          string `json:"go"`
	Collection  string `json:"collection,omitempty"`
}

func selectDesk(inputs map[string]any) (*DeskRelease, error) {
	line := &DeskRelease{Manifold: GeneratorVersion, Scaffolding: SurfacePackVersion, Folio: FolioVersion, Surface: SurfaceModVersion, Substrate: SubstrateVersion, Go: GoFloor}
	shared, _ := inputs["shared_modules"].(string)
	if shared != "" {
		line.Collection = CollectionVersion
		seen := map[string]bool{}
		for _, id := range strings.Split(shared, ",") {
			if _, found := sharedcatalog.FindModule(id); !found || seen[id] {
				return nil, &InputError{Field: "shared_modules", Message: fmt.Sprintf("unknown or repeated shared module %q. Choose a distinct ID from the selected collection.", id)}
			}
			seen[id] = true
		}
	}
	for _, pin := range []struct{ name, value string }{
		{"surface_version", SurfaceVersion}, {"manifold_version", line.Manifold}, {"go_version", line.Go}, {"collection_version", line.Collection},
	} {
		if pin.value != "" && inputs[pin.name] != pin.value {
			return nil, &InputError{Field: pin.name, Message: fmt.Sprintf("manifold-desk requires %s=%s for this release. Omit the override to use the supported set.", pin.name, pin.value)}
		}
	}
	return line, nil
}
