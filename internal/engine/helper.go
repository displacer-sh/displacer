package engine

// DefaultHelperImage is the image displacer's own containers run unless
// DISPLACER_PROXY_IMAGE names another: proxies' stand-ins, volume helpers,
// and the container that stops a cancelled run. They see services'
// traffic, data and processes, so it is pinned by digest: a tag that
// moves, as :latest does, would run whatever was pushed under it last. It
// needs sh, socat, tr and grep. config.Runtime's envDefault repeats it,
// and a test checks they agree.
//
// It is built from deploy/helper/Dockerfile and published by the
// helper-image workflow, whose summary prints the reference to pin here.
// The release skill says how to update it.
const DefaultHelperImage = "ghcr.io/displacer-sh/helper:1.8.1.3-r1-alpine3.25.1@sha256:f6611b89cd95f3fa68a1491f6b1d4a803a6c7fb8ab2e7c2640722c50887e079c"
