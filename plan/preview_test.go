package plan

import (
	"github.com/hollis-labs/manifold/inventory"
	"testing"
)

func TestPreviewDoesNotEnableApply(t *testing.T) {
	app := inventory.App{Manifest: "manifold.yaml", HeadSHA: "def"}
	line := inventory.Line{Surface: "v0.41.0"}
	c, err := PreviewLine(app, line)
	if err != nil || c.Surface != "v0.41.0" {
		t.Fatalf("preview: %+v, %v", c, err)
	}
	if _, err = Normalize(app, line, []Change{c}); err == nil {
		t.Fatal("read-only preview enabled an unsupported edit")
	}
	app.HeadSHA = ""
	if _, err = PreviewLine(app, line); err == nil {
		t.Fatal("preview accepted missing source revision")
	}
}
