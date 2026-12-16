# The displacer agent's image for a Kubernetes cluster. Releases publish it
# as ghcr.io/displacer-sh/displacer:VERSION for amd64 and arm64, built from
# the signed release binaries (.github/workflows/image.yml). To build one
# yourself, put a Linux binary for each platform here first:
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o deploy/kubernetes/displacer-linux-amd64 ./cmd/displacer
#   docker build --platform linux/amd64 -t REGISTRY/displacer:TAG deploy/kubernetes
# BuildKit sets TARGETARCH from --platform. Docker's older builder doesn't:
# add --build-arg TARGETARCH=amd64 there.
FROM alpine:3.22
ARG TARGETARCH
RUN apk add --no-cache ca-certificates git
COPY displacer-linux-${TARGETARCH} /usr/local/bin/displacer
ENTRYPOINT ["/usr/local/bin/displacer", "agent"]
