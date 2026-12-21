# displacer's helper image: ghcr.io/displacer-sh/helper. It runs the small
# containers displacer makes for itself: the stand-ins that hold a
# service's name and forward to the node (socat), the throwaway containers
# that copy volumes, and the one that stops a cancelled `displacer run`.
# Their scripts need sh, socat, printf, tr, grep and tar, which Alpine's
# busybox and its socat package provide.
#
# .github/workflows/helper-image.yml builds it for amd64 and arm64 when this
# file changes on main, tagged SOCAT-alpineALPINE, and attests where it was
# built. It refuses to publish a tag that exists, so a published tag never
# changes. displacer pins the image by digest (engine.DefaultHelperImage).
#
# To update: put the newest Alpine patch release and its index digest in
# ALPINE and ALPINE_DIGEST, and that release's socat package version in
# SOCAT (`apk info -v socat` in it). Then pin the new image's digest: the
# release skill says where.
#
#   docker build -t helper deploy/helper
ARG ALPINE=3.25.1
ARG ALPINE_DIGEST=sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
FROM alpine:${ALPINE}@${ALPINE_DIGEST}
ARG SOCAT=1.8.1.3-r1
RUN apk add --no-cache "socat=${SOCAT}"
