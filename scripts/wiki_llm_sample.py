#!/usr/bin/env python3
"""
wiki_llm_sample.py — DOC-07 sampling harness for the docs/wiki/ vault.

Produces 5 sampled-note text blobs ready for manual LLM standalone testing.
For each of the 5 source clusters (concepts/probes/apis/integrations/
troubleshooting) the script:

1. Picks one random atomic note from the cluster folder.
2. Parses its YAML frontmatter and extracts the `related:` list (one-level
   expansion only — NO transitive walk per RESEARCH §Validation Architecture).
3. Emits a single `.txt` blob containing the sampled note's body plus every
   `related:` note's body, plus the three standard DOC-07 questions
   (Q1 "what", Q2 "how", Q3 "when").

After running, paste each blob into a FRESH Claude or GPT session (no prior
context, no system prompt, no other notes loaded). Have the LLM answer Q1/Q2/
Q3 strictly from the loaded text. Judge yes/no per answer. Pass criterion is
15/15. Record outcomes in:
    .planning/phases/09.5-wiki-documentation/09.5-VERIFICATION.md

If any question fails: identify the missing concept; either add it as a
`related:` link in the source note's frontmatter OR expand the source note's
body to include the missing context; then re-run this script with the same
`--seed 42` to regenerate the failing blob; re-test.

Vault note: the canonical phase plan names "concepts" as one of the 5
sampling pools, but in this vault concept-type notes live under
`architecture/` (the `concepts/` folder is reserved but empty). This script
samples from `architecture/` when `concepts/` has no `.md` files — the
fallback is logged to stderr for transparency.

Usage:
    python3 scripts/wiki_llm_sample.py docs/wiki/
    python3 scripts/wiki_llm_sample.py docs/wiki/ --seed 42
    python3 scripts/wiki_llm_sample.py docs/wiki/ \
        --out-dir docs/wiki/_walkthroughs/llm_samples/ --seed 42

Exit codes:
    0  — success; 5 .txt blobs written
    1  — I/O error, vault parse error, or sampling failed (e.g., a required
         cluster folder is empty and has no fallback)
    2  — invocation error (bad args, missing vault dir)

Security mitigations (mirrors scripts/wiki_lint.py — D-13 minimalism allows
the small duplication):
    - YAML parsed with yaml.safe_load (T-09.5-09-01 — deserialization)
    - Output directory created with os.makedirs(exist_ok=True); no symlink
      following
    - Reads vault files only; no shell execution
"""

from __future__ import annotations

import argparse
import os
import random
import re
import sys
from pathlib import Path

try:
    import yaml
except ImportError:
    sys.stderr.write(
        "FATAL: PyYAML not installed. Install with: pip install pyyaml\n"
    )
    sys.exit(2)


# ---------------------------------------------------------------------------
# Constants
# ---------------------------------------------------------------------------

# The 5 sampling pools required by DOC-07. Each entry is a list of candidate
# folder names; the first folder with at least one .md file is used. This
# fallback handles the vault's actual layout where concept-type notes live
# under `architecture/` rather than `concepts/`.
SAMPLING_POOLS: list[tuple[str, list[str]]] = [
    ("concepts",        ["concepts", "architecture"]),
    ("probes",          ["probes"]),
    ("apis",            ["apis"]),
    ("integrations",    ["integrations"]),
    ("troubleshooting", ["troubleshooting"]),
]

# Wikilink regex (mirrors wiki_lint.py): [[id]], [[id|display]], [[folder/id]].
WIKILINK_RE = re.compile(r"\[\[([^\]|]+?)(?:\|[^\]]*)?\]\]")

# Filenames that should never be sampled (MOCs, templates, walkthroughs).
EXCLUDED_FILES = {
    "README.md",
    "CONVENTIONS.md",
}
EXCLUDED_DIRS = {"_templates", "_walkthroughs"}


# ---------------------------------------------------------------------------
# Helpers (small re-implementations of wiki_lint helpers — D-13 minimalism)
# ---------------------------------------------------------------------------

def parse_frontmatter(path: Path) -> dict | None:
    """Extract and parse the leading YAML frontmatter from a markdown file.

    Returns the parsed dict, or None if the file has no frontmatter or the
    YAML fails to parse. Uses yaml.safe_load (T-09.5-09-01 mitigation).
    """
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        return None
    if not text.startswith("---"):
        return None
    end = text.find("\n---", 4)
    if end < 0:
        return None
    body = text[4:end]
    try:
        data = yaml.safe_load(body)
    except yaml.YAMLError:
        return None
    return data if isinstance(data, dict) else None


def read_body(path: Path) -> str:
    """Return the post-frontmatter body of a markdown file (empty on error)."""
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        return ""
    if not text.startswith("---"):
        return text
    end = text.find("\n---", 4)
    if end < 0:
        return text
    return text[end + 4:].lstrip("\n")


def wikilink_stem(target: str) -> str:
    """Return just the filename-stem portion of a wikilink target."""
    return target.rsplit("/", 1)[-1]


def parse_related(fm: dict) -> list[str]:
    """Extract the `related:` list from frontmatter, normalised to stems.

    Accepts entries in `[[wikilink]]` form or plain id form. Returns a list
    of unique stems in order of first appearance.
    """
    raw = fm.get("related") or []
    if not isinstance(raw, list):
        return []
    seen: set[str] = set()
    out: list[str] = []
    for entry in raw:
        if not isinstance(entry, str):
            continue
        # Strip [[ ... ]] if present.
        m = WIKILINK_RE.search(entry)
        target = m.group(1).strip() if m else entry.strip()
        stem = wikilink_stem(target)
        if stem and stem not in seen:
            seen.add(stem)
            out.append(stem)
    return out


def build_id_index(vault_root: Path) -> dict[str, Path]:
    """Scan the vault and return {note-id (stem) -> path}.

    Excludes _templates/ and _walkthroughs/. The id-to-filename map allows
    resolving `related:` entries (which use ids, not paths) to source files.
    """
    index: dict[str, Path] = {}
    for path in vault_root.rglob("*.md"):
        rel = path.relative_to(vault_root)
        if rel.parts and rel.parts[0] in EXCLUDED_DIRS:
            continue
        if path.name in EXCLUDED_FILES:
            continue
        stem = path.stem
        # Prefer the first occurrence; warn on duplicate stems (rare).
        if stem in index and index[stem] != path:
            sys.stderr.write(
                f"WARN: duplicate note id {stem!r} — keeping "
                f"{index[stem].relative_to(vault_root)}, ignoring "
                f"{rel}\n"
            )
            continue
        index[stem] = path
    return index


def collect_pool(vault_root: Path, candidates: list[str]) -> list[Path]:
    """Return atomic-note paths in the first non-empty candidate folder."""
    for folder in candidates:
        folder_path = vault_root / folder
        if not folder_path.is_dir():
            continue
        notes: list[Path] = []
        for path in sorted(folder_path.iterdir()):
            if path.suffix != ".md":
                continue
            if path.name.startswith("MOC-"):
                continue
            if path.name in EXCLUDED_FILES:
                continue
            # Only sample notes that have parseable frontmatter — skip stubs.
            if parse_frontmatter(path) is None:
                continue
            notes.append(path)
        if notes:
            if folder != candidates[0]:
                sys.stderr.write(
                    f"INFO: pool {candidates[0]!r} is empty; falling back "
                    f"to {folder!r} ({len(notes)} notes)\n"
                )
            return notes
    return []


def format_blob(
    sampled: Path,
    sampled_fm: dict,
    sampled_body: str,
    related_pairs: list[tuple[str, Path | None, str]],
    vault_root: Path,
) -> str:
    """Build the .txt blob for one sampled note + its related expansion."""
    note_id = sampled_fm.get("id") or sampled.stem
    title = sampled_fm.get("title") or note_id
    rel_path = sampled.relative_to(vault_root)

    lines: list[str] = []
    lines.append(f"=== SAMPLED NOTE: {note_id} ===")
    lines.append(f"Title: {title}")
    lines.append(f"Source: docs/wiki/{rel_path}")
    lines.append(f"Type: {sampled_fm.get('type', '?')} | "
                 f"Audience: {sampled_fm.get('audience', '?')}")
    lines.append("")
    lines.append(sampled_body.rstrip())
    lines.append("")
    lines.append("")
    lines.append("=== RELATED NOTES (one-level expansion) ===")
    if not related_pairs:
        lines.append("(no related notes — sampled note's `related:` is empty)")
    for stem, path, body in related_pairs:
        lines.append("")
        lines.append(f"--- {stem} ---")
        if path is None:
            lines.append(f"(UNRESOLVED — `related:` entry "
                         f"{stem!r} did not match any vault note)")
            continue
        rel = path.relative_to(vault_root)
        lines.append(f"Source: docs/wiki/{rel}")
        lines.append("")
        lines.append(body.rstrip())
    lines.append("")
    lines.append("")
    lines.append("=== QUESTIONS ===")
    lines.append(f'Q1 ("what"): What is {title}?')
    lines.append(f'Q2 ("how"): How does {title} work?')
    lines.append(f'Q3 ("when"): When would I use {title} '
                 f"versus alternatives?")
    lines.append("")
    lines.append(
        "INSTRUCTIONS: Paste this entire blob into a FRESH Claude or GPT "
        "session (no prior context, no other notes loaded). Have the LLM "
        "answer Q1/Q2/Q3 strictly from the text above. Judge each answer "
        "PASS if it is correct AND fully derivable from the loaded text. "
        "Record outcomes in .planning/phases/09.5-wiki-documentation/"
        "09.5-VERIFICATION.md."
    )
    lines.append("")
    return "\n".join(lines)


# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description=(
            "DOC-07 sampling harness: produce 5 sampled-note text blobs "
            "for manual LLM standalone testing."
        ),
    )
    parser.add_argument(
        "vault",
        help="Path to the vault root (e.g. docs/wiki/)",
    )
    parser.add_argument(
        "--out-dir",
        default="docs/wiki/_walkthroughs/llm_samples/",
        help=(
            "Output directory for the .txt blobs "
            "(default: docs/wiki/_walkthroughs/llm_samples/)"
        ),
    )
    parser.add_argument(
        "--seed",
        type=int,
        default=None,
        help=(
            "Optional random seed for deterministic sampling "
            "(default: time-based)"
        ),
    )
    args = parser.parse_args(argv)

    vault_root = Path(args.vault).resolve()
    if not vault_root.is_dir():
        sys.stderr.write(f"FATAL: vault root {args.vault!r} is not a directory\n")
        return 2

    out_dir = Path(args.out_dir).resolve()
    try:
        out_dir.mkdir(parents=True, exist_ok=True)
    except OSError as exc:
        sys.stderr.write(f"FATAL: could not create {out_dir}: {exc}\n")
        return 1

    rng = random.Random(args.seed)

    try:
        index = build_id_index(vault_root)
    except OSError as exc:
        sys.stderr.write(f"FATAL: could not scan vault: {exc}\n")
        return 1

    sampled_summary: list[tuple[str, str, str]] = []  # (pool, note_id, path)
    errors: list[str] = []

    for pool_name, candidates in SAMPLING_POOLS:
        pool = collect_pool(vault_root, candidates)
        if not pool:
            errors.append(
                f"pool {pool_name!r} (candidates {candidates}) is empty"
            )
            continue
        sampled = rng.choice(pool)
        fm = parse_frontmatter(sampled)
        if fm is None:
            errors.append(
                f"sampled note {sampled} has no parseable frontmatter"
            )
            continue
        body = read_body(sampled)

        # Resolve related: one-level expansion.
        related_stems = parse_related(fm)
        related_pairs: list[tuple[str, Path | None, str]] = []
        for stem in related_stems:
            rpath = index.get(stem)
            if rpath is None:
                related_pairs.append((stem, None, ""))
                continue
            rbody = read_body(rpath)
            related_pairs.append((stem, rpath, rbody))

        blob = format_blob(sampled, fm, body, related_pairs, vault_root)
        note_id = fm.get("id") or sampled.stem
        out_path = out_dir / f"{note_id}.txt"
        try:
            out_path.write_text(blob, encoding="utf-8")
        except OSError as exc:
            errors.append(f"could not write {out_path}: {exc}")
            continue
        rel = sampled.relative_to(vault_root)
        sampled_summary.append((pool_name, note_id, f"docs/wiki/{rel}"))

    if errors:
        sys.stderr.write("FATAL: sampling errors:\n")
        for err in errors:
            sys.stderr.write(f"  - {err}\n")
        return 1

    # Summary report on stdout for the human.
    print("Sampled 5 notes for DOC-07 LLM standalone test:")
    print()
    for pool, note_id, source in sampled_summary:
        print(f"  [{pool:>15}] {note_id}  ({source})")
    print()
    print(f"Wrote 5 .txt blobs to: {out_dir}")
    print()
    print("Next step:")
    print(
        "  For each .txt, paste into a fresh Claude or GPT session and "
        "judge 15/15."
    )
    print(
        "  Record outcomes in "
        ".planning/phases/09.5-wiki-documentation/09.5-VERIFICATION.md."
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
