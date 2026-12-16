# Releasing LoxiLB Agent

LoxiLB Agent uses SemVer. Release tags use `vMAJOR.MINOR.PATCH` for stable
releases and `vMAJOR.MINOR.PATCH-rc.N` for release candidates. Only the
repository Admin publishes releases.

## Prepare a Release PR

1. Open a PR from `release/<tag>` into `main`. Use the exact proposed tag
   as the branch suffix, for example `release/v0.1.0-rc.1`.
2. Add one `## [<tag>]` heading to [CHANGELOG.md](CHANGELOG.md) and put
   the release notes under it. Keep the Unreleased heading and previous
   version headings. Describe customer-visible behavior under Added,
   Changed or Fixed. Link public evidence and summarize how to revert or
   upgrade without exposing internal deployment details.
3. Record the intended Linux architectures and artifacts, the tested
   revision, the build and test results, and any unsupported configurations.
   Linux AMD64 is the first candidate architecture. Each additional
   architecture needs build and runtime evidence.
4. Obtain two approvals from developers other than the PR author and pass
   all required checks against the current base. The hygiene check verifies
   that the branch suffix matches the one newly added version heading.
   A normal PR may edit Unreleased notes.

## Tag and publish

1. After merge, the repository Admin confirms the PR is merged into
   `main`, records its merge commit, and confirms that commit is in the
   current `origin/main` history. Build and verify the release artifacts
   at that exact commit before creating a tag. Follow [the native artifact
   checks](#check-native-artifacts-before-tagging) for the Linux AMD64 build.
   Record the approved PR, commit, artifact digests, SBOM and vulnerability
   scan results.
2. Verify that the proposed tag does not exist on the remote. Create an
   annotated tag at the approved merge commit and push only that ref.
   The `v*` rulesets limit creation to repository Admins and protect
   existing tags from updates and deletion. A wrong or incomplete tag
   requires a new version and a new Release PR.
3. Create a draft GitHub Release using the existing tag. Attach the
   reviewed release notes, binaries and checksums, along with the SBOM
   and metadata for any selected container images. Verify the digests
   before publishing. Publish an RC as a prerelease. Only a verified
   stable release may advance the stable image channel.

The Release PR and publication checks are part of the release operator's
procedure. The tag rules govern Git refs. They do not validate whether
an Admin-created tag corresponds to an approved PR or restrict publication
of a GitHub Release that uses an existing tag. Keep the tag-and-publish
procedure manual until a dedicated publishing workflow is approved.

If a published release is defective, document the issue, advise users
which verified version to use, and publish a corrective version through
a new Release PR. Keep the original tag and release evidence available.

## Check native artifacts before tagging

Run `make security` on the Linux AMD64 system you use for verification,
from the same clean checkout immediately after the reproducible build.
This command scans the existing binary and the eBPF objects without
running them. It also checks Go source with the default build tags.
No project SSH alias, shared runner or GPU is required.

Use Bash, GNU coreutils, Python 3, binutils, Go and the following tools on
`PATH`. Verify release archives before extracting them.

| Tool | Linux AMD64 input | SHA-256 or installation command |
| --- | --- | --- |
| Syft | [1.57.2](https://github.com/anchore/syft/releases/tag/v1.57.2) tar.gz | `ad92bd3ec1b94a3df01d4d0aec199afa9c42b72e86da436ff5f837914d32706b` |
| Grype | [0.122.1](https://github.com/anchore/grype/releases/tag/v0.122.1) tar.gz | `f1ba7e2917ee1395618de20a98da0aa7c0fb1788927797651047c50502a37538` |
| govulncheck | Go module | `go install golang.org/x/vuln/cmd/govulncheck@v1.11.0` |

Use a clean scanner configuration with access to the public vulnerability
databases. Set `TMPDIR` to a private location outside the checkout with
room for a copy of the artifacts. Compare `SHA256SUMS` with the independent
build before using the SPDX JSON. The script records the binary, source
and Grype exit codes in that order. Keep the full report directory private
under [SECURITY.md](SECURITY.md). The reviewed SBOM is a release attachment.

Stop on an incomplete scan, a Go source or binary finding or a High or Critical
Grype match. Review binary findings against the exact source before
drawing conclusions about reachability. The SBOM covers the staged files
and detected packages. Review vendored static libbpf and runtime libraries
separately. Any container image needs its own digest-bound inventory and
scan. This command does not tag, upload or publish anything.
