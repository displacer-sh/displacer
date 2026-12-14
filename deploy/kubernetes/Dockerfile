# The displacer agent image for a cluster. Build the binary first:
#   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o deploy/kubernetes/displacer ./cmd/displacer
#   docker build -t displacer-agent deploy/kubernetes
FROM alpine:3.22
RUN apk add --no-cache ca-certificates git
COPY displacer /usr/local/bin/displacer
ENTRYPOINT ["/usr/local/bin/displacer", "agent"]
