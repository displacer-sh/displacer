package engine

// DefaultHelperImage is the image displacer's own containers run unless
// DISPLACER_PROXY_IMAGE names another: proxies' stand-ins, volume helpers,
// and the container that stops a cancelled run. They see services'
// traffic, data and processes, so it is pinned by digest: a tag that
// moves, as :latest does, would run whatever was pushed under it last. It
// needs sh, socat, tr and grep. config.Runtime's envDefault repeats it,
// and a test checks they agree.
//
// To update it, read the digest of the new tag's index from the registry
// (the release skill shows how) and change both.
const DefaultHelperImage = "alpine/socat:1.8.1.3@sha256:9377a8c05fe81402d2f68885eb417d485c02c1456b9ca6b8b60ce09064252908"
