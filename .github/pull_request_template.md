## What this changes

<!-- What the change does and why. Link the issue it fixes, if there is one. -->

## How you checked it

<!-- The commands you ran, and the live check if the change needs one. -->

## Checklist

- [ ] Every commit is signed off (`git commit -s`), agreeing to the [Developer Certificate of Origin](https://developercertificate.org)
- [ ] `make fmt vet lint test` passes
- [ ] `make ui-check` passes, and `make e2e` for anything a page shows, if `ui/` changed
- [ ] `make app` builds, if `macos/` changed
- [ ] The live check in CONTRIBUTING.md passes, if the daemon, controller, node or tunnel changed
- [ ] Tests are added or updated for what changed
- [ ] Wire changes only add optional fields, and anything new has a feature name
- [ ] A new setting is documented in `.env.example`
