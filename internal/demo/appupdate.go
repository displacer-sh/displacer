package demo

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/daemon"
	rel "displacer.sh/displacer/internal/release"
)

// demoRelease is the release the demo world's channel offers, with two
// minors of notes, so the app's update notice and What's new have
// something to show.
var demoRelease = rel.Manifest{
	Version: "0.4.1",
	Appcast: "https://get.displacer.sh/demo/appcast.xml",
	Notes: []rel.Notes{
		{Version: "0.4", Items: []rel.Note{
			{Title: "Machines move with you", Body: "Shift a whole project to a server in one step. Its names and ports stay put, so nothing that talks to it notices."},
			{Title: "Faster relays", Body: "Links that go through the hub start sooner and carry more."},
		}},
		{Version: "0.3", Items: []rel.Note{
			{Title: "Sealed environments", Body: "Keep a project's secrets with the project, encrypted for the people and machines that need them."},
			{Title: "Worktree databases", Body: "Each worktree gets its own copy of the base's database, on the same server."},
		}},
	},
}

// demoApp is the version the demo world's app is on when the page doesn't
// say: a page in a plain browser has no app to ask.
const demoApp = "0.2.3"

// AppUpdate offers the demo release to whatever version the app is.
func (b *Backend) AppUpdate(_ context.Context, app string, _ bool) daemon.AppUpdate {
	if app == "" {
		app = demoApp
	}
	return daemon.AppUpdate{
		Offer:   rel.Suggest(app, demoRelease),
		Channel: true,
		Appcast: demoRelease.Appcast,
		Checked: time.Now().Truncate(time.Minute),
	}
}
