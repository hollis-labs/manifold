package manifold

import "github.com/hollis-labs/surface/module"

// Plans: a change to an app, run on a sandbox copy with the real tools, shown as a diff and
// checks; apply opens a pull request where that is allowed.

// startPlans registers the plan routes and services at Start.
func (m *mod) startPlans(module.Host) {}

// stopPlans releases what startPlans holds.
func (m *mod) stopPlans() {}

// planTools are the plan agent tools.
func (m *mod) planTools() []module.Tool { return nil }

// planViews are the plan's desk views.
func planViews() []module.View { return nil }
