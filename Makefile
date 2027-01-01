# displacer. `make help` lists the targets.

# Semver from git (scripts/version.sh): X.Y.Z on a tag vX.Y.Z, else a
# pre-release like 0.1.1-dev.4+gabc1234. From a `git archive` export with no
# .git, pass VERSION=... (or let the script read what git archive wrote).
VERSION    ?= $(shell scripts/version.sh 2>/dev/null || echo 0.0.0-dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
# The release public keys agents trust, built in: the key lines of
# deploy/release/*.pub, comma separated. Never the private key.
RELEASE_KEYS ?= $(shell cat deploy/release/*.pub 2>/dev/null | grep -v '^untrusted comment' | paste -sd, -)
PKG        := displacer.sh/displacer/internal/version
RELPKG     := displacer.sh/displacer/internal/release
LDVARS     := -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).BuildDate=$(BUILD_DATE) -X $(RELPKG).builtinKeys=$(RELEASE_KEYS)
LDFLAGS    := -ldflags "$(LDVARS)"

# What `make release` builds, and where. RELEASE_SRC is the module whose
# ./cmd/displacer a release ships and the app carries: this one, unless a
# build that adds to the open core names its own.
# MAC=0 releases Linux alone: no Mac binaries, app, appcast or Homebrew
# formula, so nothing waits on Apple's notary service.
MAC               ?= 1
ifeq ($(MAC),0)
RELEASE_PLATFORMS := linux-amd64 linux-arm64
else
RELEASE_PLATFORMS := darwin-amd64 darwin-arm64 linux-amd64 linux-arm64
endif
RELEASE_SRC       ?= .
MAC_ARCHS         := arm64 amd64
APP_CLI_FROM      ?=
DIST              := dist/$(VERSION)
NFPM              := go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2
# Where a release's files are published: its GitHub release, tagged vVERSION.
# Agents follow releases/latest/download/manifest.json, which GitHub sends
# to the newest one.
RELEASE_URL       ?= https://github.com/displacer-sh/displacer/releases/download/v$(VERSION)
MINISIGN          := go run aead.dev/minisign/cmd/minisign
# How shipped binaries are built: no local paths (-trimpath), no symbol table
# or DWARF (-s -w), and no git details of the tree they came from
# (-buildvcs=false). The build stamp in LDVARS still says the version and commit.
RELEASE_GOFLAGS   := -trimpath -buildvcs=false
RELEASE_LDFLAGS   := -s -w $(LDVARS)
# The Mac binaries' notary submission IDs, which make notary-status checks.
# Outside DIST, so it's never uploaded with the release.
NOTARY_LOG        := dist/notary-$(VERSION).txt
# Sparkle's public EdDSA key, which the app checks updates with, and its
# tools, which SwiftPM fetches with the package.
SPARKLE_PUBLIC_KEY ?= $(shell cat macos/sparkle.pub 2>/dev/null)
SPARKLE_BIN       := macos/.build/artifacts/sparkle/Sparkle/bin

.DEFAULT_GOAL := help
.PHONY: help build install build-linux release release-check release-build release-mac release-finish app app-dist app-cli notary-status packages apt-repo ui ui-dev ui-types ui-check e2e macos-test run test test-short test-race coverage lint fmt vet tidy check clean version test-remote

help: ## list the targets
	@grep -hE '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-12s %s\n", $$1, $$2}'

build: ## build displacer for this machine into bin/
	go build $(LDFLAGS) -o bin/displacer ./cmd/displacer

install: build ## build, then put displacer in ~/.local/bin (coding agents' .mcp.json and hook run it from PATH)
	install -d $(HOME)/.local/bin
	install -m755 bin/displacer $(HOME)/.local/bin/displacer
	@case ":$$PATH:" in *":$(HOME)/.local/bin:"*) ;; *) echo "add $(HOME)/.local/bin to PATH";; esac

build-linux: ## the same for Linux servers (arm64 and amd64), static
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build $(LDFLAGS) -o bin/displacer-linux-arm64 ./cmd/displacer
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build $(LDFLAGS) -o bin/displacer-linux-amd64 ./cmd/displacer

# A release is three steps, so that CI can give a Mac only the one that
# needs it: release-build compiles every platform's binary, release-mac signs
# the Mac's and makes the app, and release-finish writes and signs the
# manifest and makes the packages. Each works on what the last left in dist/.
release: release-check ## every platform's binary, the Mac app, a manifest and its minisign signature in dist/VERSION (RELEASE_KEY=the secret key's path, RELEASE_URL=where it's published (default: its GitHub release), SIGN_IDENTITY and NOTARY_PROFILE for the Mac, MAC=0 for Linux alone)
	@test -n "$(RELEASE_KEY)" || { echo "set RELEASE_KEY to the minisign secret key's path"; exit 1; }
ifneq ($(MAC),0)
	@test -n "$(SIGN_IDENTITY)" -a -n "$(NOTARY_PROFILE)" || { echo "set SIGN_IDENTITY and NOTARY_PROFILE: the Mac binaries are signed and notarized"; exit 1; }
endif
	$(MAKE) release-build
ifneq ($(MAC),0)
	$(MAKE) release-mac
endif
	$(MAKE) release-finish

release-check:
	@test -n "$(RELEASE_URL)" || { echo "set RELEASE_URL to where dist/VERSION is published (the app's feed names its download there)"; exit 1; }
	@test -n "$(RELEASE_KEYS)" || { echo "no public key in deploy/release/*.pub: agents built now could verify nothing"; exit 1; }
	@test ! -f site/public/install.sh || for k in $$(echo "$(RELEASE_KEYS)" | tr , ' '); do \
		grep -qF -- "$$k" site/public/install.sh || { echo "site/public/install.sh doesn't trust $$k: add it to KEYS"; exit 1; }; \
	done
	@case "$(VERSION)" in *dirty*) echo "$(VERSION): commit first"; exit 1;; esac
	@go run ./cmd/release check-version $(if $(PRERELEASE),-allow-prerelease) $(VERSION)

release-build: release-check ## a release's first step, on any machine: every platform's binary, unsigned, in dist/VERSION
	rm -rf $(DIST) && mkdir -p $(DIST)
	@for p in $(RELEASE_PLATFORMS); do \
		echo "building displacer-$(VERSION)-$$p"; \
		(cd $(RELEASE_SRC) && GOOS=$${p%-*} GOARCH=$${p#*-} CGO_ENABLED=0 go build $(RELEASE_GOFLAGS) -ldflags "$(RELEASE_LDFLAGS)" \
			-o $(CURDIR)/$(DIST)/displacer-$(VERSION)-$$p ./cmd/displacer) || exit 1; \
	done

release-mac: ## a release's second step, on a Mac, with no Go: sign and submit the Mac binaries, make the app that carries them, and its Sparkle feed
	@test -n "$(SIGN_IDENTITY)" -a -n "$(NOTARY_PROFILE)" || { echo "set SIGN_IDENTITY and NOTARY_PROFILE"; exit 1; }
	@for a in $(MAC_ARCHS); do \
		test -x $(DIST)/displacer-$(VERSION)-darwin-$$a || { echo "$(DIST)/displacer-$(VERSION)-darwin-$$a: run make release-build"; exit 1; }; \
	done
	SIGN_IDENTITY="$(SIGN_IDENTITY)" macos/sign.sh $(DIST)/displacer-$(VERSION)-darwin-*
	: >$(NOTARY_LOG)
	NOTARY_PROFILE="$(NOTARY_PROFILE)" NOTARY_LOG=$(NOTARY_LOG) macos/notarize.sh $(DIST)/displacer-$(VERSION)-darwin-*
	$(MAKE) app-dist APP_CLI_FROM=$(DIST)/displacer-$(VERSION)-darwin
	cp bin/Displacer.zip $(DIST)/Displacer-$(VERSION).zip
	$(SPARKLE_BIN)/generate_appcast $(if $(SPARKLE_KEY_FILE),--ed-key-file "$(SPARKLE_KEY_FILE)") --download-url-prefix "$(RELEASE_URL)/" $(DIST)

# This target only reads the release key, and never makes one. minisign asks
# for its password, or reads it from RELEASE_KEY_PASSWORD when that's set, as
# a release built in CI does. SPARKLE_KEY_FILE, which release-mac takes, is
# Sparkle's private key (generate_keys -x); without it generate_appcast takes
# it from the keychain.
release-finish: ## a release's last step, on any machine: the manifest, its signature (RELEASE_KEY) and the packages
	@test -n "$(RELEASE_KEY)" || { echo "set RELEASE_KEY to the minisign secret key's path"; exit 1; }
	go run ./cmd/release manifest -version $(VERSION) -out $(DIST)/manifest.json -notes releases $(if $(filter 0,$(MAC)),,-appcast appcast.xml) \
		$(foreach p,$(RELEASE_PLATFORMS),$(p)=$(DIST)/displacer-$(VERSION)-$(p))
	@if [ -n "$${RELEASE_KEY_PASSWORD:-}" ]; then \
		printf '%s\n' "$$RELEASE_KEY_PASSWORD" | $(MINISIGN) -S -s "$(RELEASE_KEY)" -t "displacer $(VERSION)" -x $(DIST)/manifest.json.minisig -m $(DIST)/manifest.json; \
	else \
		$(MINISIGN) -S -s "$(RELEASE_KEY)" -t "displacer $(VERSION)" -x $(DIST)/manifest.json.minisig -m $(DIST)/manifest.json; \
	fi
	go run ./cmd/release verify -keys "$(RELEASE_KEYS)" $(DIST)/manifest.json
	$(MAKE) packages
ifneq ($(MAC),0)
	go run ./cmd/release brew -version $(VERSION) -url "$(RELEASE_URL)" -dist $(DIST) -out $(DIST)/homebrew
endif

# Apple checks the Mac binaries after make release has moved on. Until it
# accepts them, a copy downloaded with a browser won't open (curl and
# Homebrew installs aren't affected).
notary-status: ## Apple's answer for dist/VERSION's Mac binaries (NOTARY_PROFILE); exits 2 while one is In Progress
	@test -n "$(NOTARY_PROFILE)" || { echo "set NOTARY_PROFILE"; exit 1; }
	NOTARY_PROFILE="$(NOTARY_PROFILE)" macos/notary-status.sh $(NOTARY_LOG)

# Linux packages of the release's binaries: a .deb and an .rpm for each
# architecture, with the agent's and hub's systemd units (deploy/linux/package).
packages: ## the .deb and .rpm of dist/VERSION's Linux binaries (make release runs it)
	@for a in amd64 arm64; do \
		test -x $(DIST)/displacer-$(VERSION)-linux-$$a || { echo "$(DIST)/displacer-$(VERSION)-linux-$$a: run make release"; exit 1; }; \
	done
	mkdir -p $(DIST)/pkg/units
	for u in deploy/linux/*.service; do sed -e 's#/usr/local/bin/displacer#/usr/bin/displacer#g' -e 's#%h/bin/displacer#/usr/bin/displacer#g' $$u > $(DIST)/pkg/units/$${u##*/}; done
	@for a in amd64 arm64; do \
		sed -e 's#@VERSION@#$(VERSION)#' -e "s#@ARCH@#$$a#" -e "s#@BIN@#$(DIST)/displacer-$(VERSION)-linux-$$a#" \
			-e 's#@UNITS@#$(DIST)/pkg/units#' deploy/linux/package/nfpm.yaml > $(DIST)/pkg/nfpm-$$a.yaml; \
		for p in deb rpm; do $(NFPM) package -f $(DIST)/pkg/nfpm-$$a.yaml -p $$p -t $(DIST)/ || exit 1; done; \
	done

# The apt repository is a checkout of its own repo (served at
# apt.displacer.sh). This adds the release's .debs, rewrites the indices and
# signs them; pushing the checkout publishes it.
apt-repo: ## add dist/VERSION's .debs to the apt repository at APT_REPO, signed with APT_KEY
	@test -n "$(APT_REPO)" -a -n "$(APT_KEY)" || { echo "set APT_REPO (the apt repo's checkout) and APT_KEY (go run ./cmd/release apt-key makes one)"; exit 1; }
	go run ./cmd/release apt -repo "$(APT_REPO)" -key "$(APT_KEY)" $(wildcard $(DIST)/*.deb)

# The CLI the app carries: RELEASE_SRC's, for both Mac architectures in one
# file. With APP_CLI_FROM it's put together from the binaries already built
# at APP_CLI_FROM-arm64 and -amd64, as a release's are.
app-cli: ## RELEASE_SRC's displacer for Apple silicon and Intel, as one binary in bin/app/
	@rm -rf bin/app/thin && mkdir -p bin/app/thin
ifneq ($(APP_CLI_FROM),)
	@for a in $(MAC_ARCHS); do cp $(APP_CLI_FROM)-$$a bin/app/thin/displacer-$$a || exit 1; done
else
	@for a in $(MAC_ARCHS); do \
		(cd $(RELEASE_SRC) && GOOS=darwin GOARCH=$$a CGO_ENABLED=0 go build $(RELEASE_GOFLAGS) -ldflags "$(RELEASE_LDFLAGS)" \
			-o $(CURDIR)/bin/app/thin/displacer-$$a ./cmd/displacer) || exit 1; \
	done
endif
	lipo -create -output bin/app/displacer bin/app/thin/displacer-arm64 bin/app/thin/displacer-amd64

app: ui build ## the macOS menu bar app, bin/Displacer.app, with the UI (Swift; needs the Xcode command-line tools and Node)
	SIGN_IDENTITY="$(SIGN_IDENTITY)" macos/build.sh $(VERSION)

app-dist: ## the app to hand out, for Apple silicon and Intel: displacer (RELEASE_SRC's) inside, signed with SIGN_IDENTITY, notarized with NOTARY_PROFILE, zipped as bin/Displacer.zip
	@test -n "$(SIGN_IDENTITY)" -a -n "$(NOTARY_PROFILE)" || { echo "set SIGN_IDENTITY and NOTARY_PROFILE"; exit 1; }
	@test -n "$(SPARKLE_PUBLIC_KEY)" || { echo "no macos/sparkle.pub: the app couldn't check its updates"; exit 1; }
	$(MAKE) ui app-cli
	UNIVERSAL=1 DISPLACER_CLI=bin/app/displacer SIGN_IDENTITY="$(SIGN_IDENTITY)" SPARKLE_PUBLIC_KEY="$(SPARKLE_PUBLIC_KEY)" \
		macos/build.sh --bundle-cli $(VERSION)
	NOTARY_PROFILE="$(NOTARY_PROFILE)" macos/notarize.sh bin/Displacer.app

run: ## run the daemon from source in the foreground
	go run $(LDFLAGS) ./cmd/displacer daemon

# -count=1 always: the instance tests drive real git repositories, which the
# test cache can't see change.
test: ## every test, uncached
	go test -count=1 ./...

test-remote: ## go vet and every test in the check service, wherever displacer runs it
	displacer run check sh -c 'go vet ./... && go test -count=1 ./...'

test-short: ## the tests that need no git
	go test -short -count=1 ./...

datastore-test: ## each datastore engine's conformance suite against its real image (needs Docker)
	DISPLACER_DATASTORE_TEST=1 go test -count=1 -timeout 30m ./internal/datastore/...

test-race: ## every test under the race detector
	go test -race -count=1 ./...

coverage: ## coverage per package, then the total
	go test -count=1 -coverprofile=coverage.out ./... | grep -v "no test files"
	go tool cover -func=coverage.out | tail -1

lint: ## golangci-lint with the linters in .golangci.yml
	golangci-lint run ./...

fmt: ## fail if any file is not gofmt'd and goimports'd
	@out="$$(gofmt -l . ; goimports -l -local displacer.sh/displacer .)"; test -z "$$out" || { echo "needs formatting:"; echo "$$out" | sort -u; exit 1; }

vet: ## go vet
	go vet ./...

tidy: ## go mod tidy, and fail if it changed anything
	go mod tidy
	git diff --exit-code go.mod go.sum

# The app's UI (ui/): a Svelte app built into ui/dist, which build.sh puts
# in the app's bundle. Only `make app` needs it, so `make build` needs no Node.
TYGO := go run github.com/gzuidhof/tygo@v0.2.21

ui/node_modules/.package-lock.json: ui/package.json ui/package-lock.json
	cd ui && npm ci --no-audit --no-fund

ui: ui/node_modules/.package-lock.json ## build the app's UI into ui/dist (needs Node, ui/.nvmrc)
	cd ui && npm run build

ui-dev: ui/node_modules/.package-lock.json ## the UI with hot reload, over `displacer ui-demo --app ui/dist` on 127.0.0.1:7599 (DISPLACER_SOCKET: a daemon's instead)
	cd ui && npm run dev

ui-types: ## generate the UI's TypeScript types from the API's Go types
	$(TYGO) generate --config ui/tygo.yaml

ui-icons: ## generate the UI's icon module from internal/icons
	go run ./internal/icons/gen/uiicons -out ui/src/icons

ui-check: ui/node_modules/.package-lock.json ## type-check, format-check and unit-test the UI, and fail if its generated types are stale
	@$(TYGO) generate --config ui/tygo.yaml && git diff --exit-code -- ui/src/api/gen || { echo "ui/src/api/gen is stale: run make ui-types"; exit 1; }
	@go run ./internal/icons/gen/uiicons -out ui/src/icons && git diff --exit-code -- ui/src/icons/gen.ts ui/src/icons/brands.ts || { echo "ui/src/icons is stale: run make ui-icons"; exit 1; }
	cd ui && npm run check && npm run format:check && npm test

e2e: ui build ## the UI's end-to-end tests: Playwright (WebKit, Chromium) against ui-demo (once: cd ui && npx playwright install webkit chromium)
	cd ui && npm run e2e

check: fmt vet lint test ui-check ## everything CI would run

# The Mac app's unit tests use Swift Testing. With only the Command Line
# Tools selected, swift test can't find its macros without this plugin path.
CLT_TESTING      := /Library/Developer/CommandLineTools/usr/lib/swift/host/plugins/testing
SWIFT_TEST_FLAGS := $(if $(and $(wildcard $(CLT_TESTING)),$(findstring CommandLineTools,$(shell xcode-select -p 2>/dev/null))),-Xswiftc -plugin-path -Xswiftc $(CLT_TESTING))

macos-test: ## the Mac app's unit tests (Swift 6, from Xcode or the Command Line Tools)
	cd macos && swift test $(SWIFT_TEST_FLAGS)

clean: ## remove build output
	rm -rf bin dist coverage.out macos/.build ui/dist/assets ui/dist/index.html ui/test-results ui/playwright-report

version: ## print what build would stamp
	@echo "$(VERSION) ($(COMMIT), $(BUILD_DATE))"

# The monorepo adds its cloud/ targets here. The export leaves cloud/ out.
-include cloud/cloud.mk
