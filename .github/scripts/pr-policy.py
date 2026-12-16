"""Check DCO trailers and repository policy for pull request changes."""

import argparse
import re
import subprocess
import sys


COMMIT_SHA = re.compile(r"[0-9a-f]{40}")
SIGN_OFF = re.compile(
    r"Signed-off-by:\s*[^<>]+<([^<>\s]+)>", re.IGNORECASE
)
AI_CREDIT = re.compile(
    r"^Co-authored-by:.*\b(?:claude|copilot|codex|chatgpt|openai|anthropic|"
    r"gemini|cursor|aider)\b",
    re.IGNORECASE | re.MULTILINE,
)
SESSION_LINK = re.compile(
    r"https?://(?:chatgpt\.com/(?:c|share)/|chat\.openai\.com/(?:c|share)/|"
    r"claude\.ai/(?:chat|share)/|(?:www\.)?chatgpt\.com/codex/(?:tasks|sessions)/)",
    re.IGNORECASE,
)
PRIVATE_PATHS = (
    ".planning/",
    ".ralph-tui/",
    "docs-dev/",
    "docs/internal/",
)


def git(*args, input_text=None):
    return subprocess.run(
        ("git", *args),
        input=input_text,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        encoding="utf-8",
        errors="replace",
        check=True,
    ).stdout


def check_dco(commits):
    passed = True
    for commit in commits:
        author = git("show", "--no-patch", "--format=%ae", commit).strip()
        message = git("show", "--no-patch", "--format=%B", commit)
        trailers = git("interpret-trailers", "--parse", input_text=message)
        signatures = [
            match.group(1).casefold()
            for line in trailers.splitlines()
            if (match := SIGN_OFF.fullmatch(line))
        ]
        if not author or author.casefold() not in signatures:
            print(f"Commit {commit} needs a Signed-off-by trailer matching its author.")
            passed = False
    return passed


def check_hygiene(base, head, commits):
    passed = True
    for commit in commits:
        message = git("show", "--no-patch", "--format=%B", commit)
        if AI_CREDIT.search(message) or SESSION_LINK.search(message):
            print(f"Commit {commit} contains an AI credit or session URL.")
            passed = False

    paths = git(
        "diff", "--name-only", "--no-renames", "--diff-filter=AMT", "-z",
        f"{base}...{head}",
    )
    for path in paths.split("\0"):
        if path.casefold().startswith(PRIVATE_PATHS):
            print(f"PR change includes a private workspace path: {path!r}")
            passed = False
    return passed


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("check", choices=("dco", "hygiene"))
    parser.add_argument("base")
    parser.add_argument("head")
    args = parser.parse_args()
    if not all(COMMIT_SHA.fullmatch(sha) for sha in (args.base, args.head)):
        parser.error("base and head must each be a full Git commit SHA")

    try:
        git("merge-base", args.base, args.head)
        commits = git("rev-list", f"{args.base}..{args.head}").splitlines()
        if args.check == "dco":
            passed = check_dco(commits)
        else:
            passed = check_hygiene(args.base, args.head, commits)
    except subprocess.CalledProcessError as error:
        print(f"Git {error.cmd[1]} failed (exit {error.returncode}).", file=sys.stderr)
        return 2

    if passed:
        print(f"{args.check} passed for {len(commits)} PR commits.")
    return 0 if passed else 1


if __name__ == "__main__":
    sys.exit(main())
