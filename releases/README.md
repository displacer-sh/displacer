# Release notes

One file per minor release, named for it: `0.4.md` for 0.4.0 and its
patches. The Mac app's What's new shows them when it suggests an update, so
write them for people using displacer, not for people working on it.

```markdown
# displacer 0.4

## Machines move with you
Shift a whole project to a server in one step. Its names and ports stay
put, so nothing that talks to it notices.

## Faster relays
Links that go through the hub start sooner and carry more.
```

Each `## ` line is a headline, and the lines under it are its body: a
sentence or two, with a blank line between paragraphs. The `# ` title and
anything before the first headline are left out. Keep it to the few
changes a person would notice, newest ideas first.

`make release` puts every minor's notes up to the one it builds into the
signed manifest (`cmd/release manifest -notes releases`). The app shows the
notes of every minor between its version and the new one. A patch has no
notes of its own: the app never announces one, and only marks it where it
shows its version.
