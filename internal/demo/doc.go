// Package demo is a daemon that isn't one: a made-up world served through
// the daemon's own socket handlers, so `displacer ui-demo` shows every page
// of the app without a real daemon, machines or containers. It changes
// nothing.
//
// A [World] is a scenario's state as a daemon would report it, and [Open]
// builds one by name. The default world ([Daemon], from [New]) is team acme
// with five machines, twenty projects and five coding agents at work, and
// its Problem and HubDown scenarios take machines down. The alone worlds
// (Solo, Two, TeamServer, NoProject, Empty) are one person with little or
// nothing else, for first-run and sparse states. The lone worlds (Lone,
// LoneMoved) are one laptop's project shaped like a real daemon's report,
// with nothing made up, and so is Hubbed: a laptop, a hub and two empty
// machines reached through it.
//
// [Backend] wraps a world as the daemon's handlers take it. Optional
// interfaces add each page's other sources (team, pins, machine vendors,
// settings, history), and a world without one gets an empty answer. The
// one change the demo keeps is in memory: when the person looked at
// Activity, and settings or agent setup tried on their pages.
package demo
