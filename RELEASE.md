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
   at that exact commit before creating a tag. Record the approved PR,
   commit, artifact digests, SBOM and vulnerability scan results.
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
