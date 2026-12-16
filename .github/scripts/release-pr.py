"""Check that a Release PR names exactly one new version in the changelog."""

from collections import Counter
import re
import subprocess
import sys


COMMIT_SHA = re.compile(r"[0-9a-f]{40}")
VERSION = re.compile(
    r"v(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)"
    r"(?:-rc\.(?:0|[1-9][0-9]*))?"
)
HEADING = re.compile(r"^## \[(v[^\]\r\n]*)\][ \t]*$", re.MULTILINE)


def git(*args):
    return subprocess.run(
        ("git", *args), capture_output=True, encoding="utf-8", check=True
    ).stdout


def versions(commit):
    if not git("ls-tree", "--name-only", commit, "--", "CHANGELOG.md"):
        return []
    return HEADING.findall(git("show", f"{commit}:CHANGELOG.md"))


def main():
    if len(sys.argv) != 4:
        sys.exit("Usage: release-pr.py BASE_SHA HEAD_SHA HEAD_BRANCH")
    base, head, branch = sys.argv[1:]
    if not all(COMMIT_SHA.fullmatch(sha) for sha in (base, head)):
        sys.exit("Expected full Git commit SHAs for the PR base and head.")

    try:
        common = git("merge-base", base, head).strip()
        before = Counter(versions(common))
        after = Counter(versions(head))
    except subprocess.CalledProcessError as error:
        sys.exit(f"Git {error.cmd[1]} failed (exit {error.returncode}).")

    if before - after:
        sys.exit("Existing release headings must be preserved.")
    added = after - before
    if not branch.startswith("release/"):
        if added:
            sys.exit("Add version headings from a release/<tag> branch.")
        print("No release version introduced.")
        return

    tag = branch.removeprefix("release/")
    if not VERSION.fullmatch(tag):
        sys.exit("Expected release/vMAJOR.MINOR.PATCH with an optional -rc.N.")
    if tag in before or added != Counter({tag: 1}):
        sys.exit("Add exactly one new changelog version matching the release branch.")
    print(f"Release PR introduces {tag}.")


if __name__ == "__main__":
    main()
