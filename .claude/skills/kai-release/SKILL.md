---
name: kai-release
description: Release steps for Kai. Use when preparing, tagging or checking a release.
---

# Release Kai

1. **Merge** the milestone's PRs. Done when the milestone has no open PR and every check on `main` is green.
2. **Test the candidate**, built from that `main` commit with `goreleaser release --snapshot --clean --skip=sign,sbom,publish`, on a disposable cluster. Done when every tool changed since the last tag gives the right result from the binary, and the image under `deploy/base` becomes ready, answers 401 without the token and answers an MCP call with it. A fix found here goes back to step 1.
3. **Tag** the tested commit with an annotated `vX.Y.Z` and push the tag. Its body opens the release notes: highlights, then what to do before upgrading. A major version gets `vX.0.0-rc.1` first; minor and patch versions are tagged directly.
4. **Check what was published**: the release run, the notes, both image registries and the MCP registry entry. Done when the downloaded binary and the published image pass step 2 again.

A published version stays as it is. When it has a fault, add a warning to its
release notes and fix it in the next version.
