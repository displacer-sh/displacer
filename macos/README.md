# The Mac app

`Displacer.app` is a menu bar app for macOS 15 or newer. Its panel shows what
needs you, what coding agents are doing, your machines and your projects, and
its window shows the app's UI from [`ui/`](../ui/). It's a thin client of the
same daemon as the CLI: everything it shows and does goes through the
daemon's socket in your config directory (`~/.config/displacer/ctl.sock`, or
`$DISPLACER_CONFIG_DIR`). See [The Mac app](https://displacer.sh/docs/mac-app/)
for what it does.

It's plain SwiftUI built with the Swift Package Manager. There's no Xcode
project.

## Build

You need macOS with the Xcode command-line tools, and Node (the version in
`ui/.nvmrc`) for the UI. From the repository root:

```bash
make app        # builds the UI and displacer, then bin/Displacer.app
open bin/Displacer.app
```

`make app` runs `macos/build.sh`, which builds the package in release mode,
copies in the icon, the fonts and `ui/dist`, stamps the version into
`Info.plist` and signs the bundle ad hoc. To sign it for other Macs, see
[Signing and notarizing](#signing-and-notarizing). `macos/build.sh
--bundle-cli` also copies `bin/displacer` into the app. Without it, the app uses the
`displacer` next to it (`bin/displacer`), then `~/.local/bin`, then your
`PATH`.

To compile the Swift code alone while you work on it:

```bash
swift build --package-path macos
```

The unit tests in `Tests/DisplacerTests` use Swift Testing. They cover
decoding the daemon's answers, the app's routes and the daemon log. Run
them from the repo root:

```bash
make macos-test
```

That runs `swift test` in `macos/`. With only the Command Line Tools and no
Xcode selected, `swift test` can't find the testing macros on its own, so
`make macos-test` adds their plugin path for you. By hand it's:

```bash
swift test --package-path macos -Xswiftc -plugin-path \
  -Xswiftc /Library/Developer/CommandLineTools/usr/lib/swift/host/plugins/testing
```

For anything the tests don't cover, build the app and run it against a
daemon. To keep it away from a daemon you already have running, start it
with a scratch config directory:

```bash
DISPLACER_CONFIG_DIR=/tmp/dx-cli bin/displacer daemon &
DISPLACER_CONFIG_DIR=/tmp/dx-cli bin/Displacer.app/Contents/MacOS/Displacer
```

Set `DISPLACER_UI_DIR` to a built `ui/dist` and the window serves the UI from
there instead of the bundle. A `make ui` then shows up without rebuilding
the app.

## Signing and notarizing

An app built on your Mac runs there signed ad hoc. Gatekeeper won't open it
on anyone else's Mac until it has a Developer ID signature and Apple's
notarization. The macOS `displacer` binaries in a release need
the same.

You need, once:

- A **Developer ID Application** certificate and its private key in your
  login keychain, from an Apple Developer Program account. Make it in Xcode
  (Settings, Accounts, Manage Certificates) or upload a request from
  Keychain Access at developer.apple.com. Apple's Developer ID G2
  intermediate certificate must be there too.
  `security find-identity -v -p codesigning` should list it.
- Notary credentials in your keychain, from an App Store Connect API key
  with the Developer role:

  ```bash
  xcrun notarytool store-credentials displacer-notary \
    --key AuthKey_KEYID.p8 --key-id KEYID --issuer ISSUER-UUID
  ```

Then:

```bash
export SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)"
export NOTARY_PROFILE=displacer-notary
make app-dist      # bin/Displacer.zip: the app for both architectures, notarized and stapled
make release ...   # also the signed darwin binaries, sent to Apple, and the app's Sparkle feed
make notary-status # Apple's answer for those binaries
```

`make app` builds for this Mac's architecture alone. `app-dist` builds for
Apple silicon and Intel (`UNIVERSAL=1` to `build.sh`) and puts in the
`displacer` that `make app-cli` builds from `RELEASE_SRC`. macOS 15 still
runs on some Intel Macs, so the app ships for both.

`SIGN_IDENTITY` takes the certificate's name or its SHA-1. With it set,
`make app` signs with it too, without notarizing. `sign.sh` signs with the
hardened runtime and a secure timestamp, which notarization requires.
`notarize.sh` sends each path to the notary service. For an app it waits,
prints Apple's log if it's rejected, and staples the ticket. A bare binary
can't hold a ticket, so Gatekeeper looks it up online the first time a
downloaded copy runs. `notarize.sh` only submits binaries, and `make release`
goes on without waiting (`NOTARY_WAIT=1` waits). Until Apple accepts a
binary, a copy downloaded with a browser won't open. Installs with curl or
Homebrew don't get the quarantine mark, so Gatekeeper doesn't check them.
`make notary-status` reports Apple's answer: run it before announcing a
release. If Apple rejects a binary, it prints the log, and the fix is a new
release.

## Updates

The app tells people about new releases and installs them when they ask.
The daemon decides what to offer: it reads the release channel's signed
manifest (`DISPLACER_UPDATE_URL`) and answers `GET /app/v1/update?app=`
with the app's version weighed against it (`release.Suggest`). A new minor
or major version is suggested, with the notes in `releases/` for every
minor in between. A patch is only marked where the app shows its version.
A dev build is offered nothing.

When a person clicks Update, `Updater.swift` has Sparkle install from the
feed the manifest names. Sparkle checks the download's EdDSA signature and
Developer ID, swaps the app and relaunches it. It never checks on its own
and shows no windows: `UpdateDriver.swift` passes each step to the UI as an
`appUpdate` message.

The app versions are plain X.Y.Z. A dev build shows its version without the
pre-release or commit and keeps the full one in `DisplacerVersion`.

Sparkle's EdDSA key pair is made once, on the Mac that builds releases:

```bash
macos/.build/artifacts/sparkle/Sparkle/bin/generate_keys     # after swift package resolve
```

It keeps the private key in your login keychain and prints the public key.
Commit that public key as `macos/sparkle.pub`. `make app-dist` puts it in
the app, and a build without it never installs updates. Back up the private
key (`generate_keys -x FILE`) with the certificate: a release signed with a
different key can't update the apps already out there.

The Homebrew cask installs the same app and links the CLI it carries onto
PATH. It's marked `auto_updates`, so `brew upgrade` leaves the app to
Sparkle. The linked CLI moves with it.

## Where things are

- `Sources/Displacer/`: the app. `DisplacerApp.swift` is the entry point,
  `MenuPanel.swift` the menu bar panel and `WebController.swift` the window
  that hosts the UI.
- `AppScheme.swift` and `AppRoutes.swift` serve the UI and forward its API
  calls to the daemon. A route the UI calls must be on the allow list in
  `AppRoutes.swift`. The contract between the UI and its host is in
  [`ui/src/host/README.md`](../ui/src/host/README.md).
- `icon/make-icon.sh` regenerates `AppIcon.icns` from the mark in
  `Mark.swift`. `icon/gen-glyphs.py` regenerates `Glyphs.swift` from the
  Go icon tables. Both outputs are committed, so a normal build needs
  neither.

## Conventions

Follow the Swift API Design Guidelines. Keep the app thin: anything that
decides something belongs in the daemon, and the app asks the daemon for it.
