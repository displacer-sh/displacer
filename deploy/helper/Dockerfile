# displacer's helper image: ghcr.io/displacer-sh/helper. It runs the small
# containers displacer makes for itself: the stand-ins that hold a
# service's name and forward to the node (socat), the throwaway containers
# that copy volumes, the one that stops a cancelled `displacer run`, and
# the ones that keep a synced source's copy (displacer-source, built here
# from cmd/displacer-source). The scripts need sh, socat, printf, tr, grep
# and tar, which Alpine's busybox and its socat package provide.
#
# .github/workflows/helper-image.yml builds it for amd64 and arm64 when
# this file or displacer-source's code changes on main, tagged
# SOCAT-alpineALPINE-sourceSOURCE, and attests where it was built. It
# refuses to publish a tag that exists, so a published tag never changes:
# raise SOURCE with any change to displacer-source. displacer pins the
# image by digest (engine.DefaultHelperImage).
#
# To update: put the newest Alpine patch release and its index digest in
# ALPINE and ALPINE_DIGEST, and that release's socat package version in
# SOCAT (`apk info -v socat` in it). Then pin the new image's digest: the
# release skill says where.
#
# Its build context is the repository's top:
#
#   docker build -f deploy/helper/Dockerfile -t helper .
ARG ALPINE=3.25.1
ARG ALPINE_DIGEST=sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
ARG GO=1.27.4
ARG GO_DIGEST=sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280

FROM --platform=$BUILDPLATFORM golang:${GO}-alpine@${GO_DIGEST} AS source
ARG TARGETOS TARGETARCH
WORKDIR /src
# displacer-source needs only the standard library, so nothing downloads.
COPY go.mod go.sum ./
COPY cmd/displacer-source cmd/displacer-source
COPY internal/sourcefs internal/sourcefs
COPY internal/wire internal/wire
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOFLAGS=-mod=mod \
	go build -trimpath -ldflags=-s -o /displacer-source ./cmd/displacer-source

FROM alpine:${ALPINE}@${ALPINE_DIGEST}
ARG SOCAT=1.8.1.3-r1
ARG SOURCE=1
RUN apk add --no-cache "socat=${SOCAT}"
COPY --from=source /displacer-source /usr/local/bin/displacer-source
