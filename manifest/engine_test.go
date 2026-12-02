package manifest

import (
	"strings"
	"testing"

	gen "github.com/hollis-labs/surface/generate"
)

func TestLegacyEngineRejectsUnsupportedRequestsBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name string
		app  gen.App
		opts gen.Options
		want string
	}{
		{name: "home", app: gen.App{Home: "owned"}, want: "home/menu/dev_only"},
		{name: "menu", app: gen.App{Menu: &gen.Menu{}}, want: "home/menu/dev_only"},
		{name: "dev views", app: gen.App{DevOnly: []string{"surface.gallery"}}, want: "home/menu/dev_only"},
		{name: "bare collection alias", app: gen.App{Modules: []gen.Module{{ID: "shared", Web: "@collection/modules/shared"}}}, want: "explicit relative web entry"},
		{name: "skip substrate", opts: gen.Options{SkipSubstrate: true}, want: "cannot skip Substrate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := legacyEngine(t.Context(), &Result{Root: t.TempDir(), File: "not-created", App: tc.app}, tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}
