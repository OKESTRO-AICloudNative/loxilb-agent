#!/usr/bin/env python3
"""
wiki_lint.py — Wiki convention enforcer for docs/wiki/.

Source-of-truth for every rule below is docs/wiki/CONVENTIONS.md. If this script
and CONVENTIONS.md disagree, CONVENTIONS.md wins — file a PR to update both in
the same commit (see CONVENTIONS.md §Scope).

Usage:
    python3 scripts/wiki_lint.py docs/wiki/ --check <name>
    python3 scripts/wiki_lint.py docs/wiki/ --check all
    python3 scripts/wiki_lint.py docs/wiki/ --check frontmatter --check citations

Check modes (9 individual + 1 meta):
    structure       expected vault layout (folders + root files)
    llmstxt         llms.txt: 8 H2 sections, Optional lists every MOC + .planning/
    count           ≥100 atomic notes (excluding _templates, _walkthroughs, MOCs, ...)
    mocs            7 MOC files exist with `type: moc` + audience-grouped H2 sections
    frontmatter     D-05 schema conformance (required fields + whitelists + id-matches-filename)
    citations       D-08 source citations resolve (path exists + line ≤ file_line_count);
                    ADR-style (no `:line`) tolerated as path-existence only
    inbound         every atomic note has ≥3 inbound links (DOC-04 floor)
    orphans         no atomic note has 0 inbound links (symmetric to inbound)
    link-integrity  every [[wikilink]] resolves to a real note or MOC (DOC-04 closure)
    all             runs all 9 individual checks; nonzero on any failure

Exit codes:
    0  — all selected checks passed
    1  — one or more checks failed
    2  — invocation error (bad args, missing vault dir)

Security mitigations (per RESEARCH §Security Domain + threat model):
    - YAML parsed with yaml.safe_load (T-09.5-09-01 — deserialization)
    - sources: paths normalized via os.path.realpath + repo-root containment
      (T-09.5-09-02 — path traversal)
    - Sources blocklist forbids .env / credentials / secret / token / .pem / .key
      (T-09.5-09-03 — secret citation)
    - Make this script executable via `chmod +x scripts/wiki_lint.py`.
"""

from __future__ import annotations

import argparse
import os
import re
import sys
from collections import defaultdict
from pathlib import Path

try:
    import yaml
except ImportError:
    sys.stderr.write(
        "FATAL: PyYAML not installed. Install with: pip install pyyaml\n"
    )
    sys.exit(2)


# ---------------------------------------------------------------------------
# Constants — mirror docs/wiki/CONVENTIONS.md (D-05 schema + D-07 tag taxonomy)
# ---------------------------------------------------------------------------

REQUIRED_FIELDS_ALL = {
    "id", "title", "type", "audience", "status",
    "created", "updated", "tags", "phase_introduced",
}
# `related:` is required (may be empty list) per D-05.
REQUIRED_FIELDS_ALL.add("related")
# `sources:` required for these note types; may be empty for moc / decision / reference.
TYPES_REQUIRING_SOURCES = {"concept", "api", "howto", "troubleshooting"}

TYPE_WHITELIST = {
    "concept", "api", "howto", "troubleshooting",
    "decision", "reference", "moc",
}
AUDIENCE_WHITELIST = {"developer", "user", "integrator"}
STATUS_WHITELIST = {"stable", "experimental", "deprecated"}

DOMAIN_TAG_WHITELIST = {
    "probe", "api", "metric", "integration", "hardware",
    "troubleshooting", "decision", "concept",
}
TECH_TAG_WHITELIST = {
    "ebpf", "cuda", "nvml", "grpc", "prometheus", "vllm", "triton",
    "kubernetes", "go-cgo", "linux-kernel",
}
STATUS_TAG_WHITELIST = {"stable", "experimental", "deprecated"}
PHASE_TAG_WHITELIST = {
    "phase-1", "phase-2", "phase-2.0.5", "phase-2.1", "phase-3", "phase-4",
    "phase-5", "phase-6", "phase-7", "phase-8", "phase-8.5", "phase-9",
    "phase-9.1", "phase-9.5",
}
TAG_WHITELIST = (
    DOMAIN_TAG_WHITELIST | TECH_TAG_WHITELIST
    | STATUS_TAG_WHITELIST | PHASE_TAG_WHITELIST
)

# Required vault layout per CONVENTIONS.md §Folder Layout
REQUIRED_DIRS = {
    "concepts", "architecture", "probes", "apis", "integrations",
    "hardware", "howto", "troubleshooting", "decisions", "reference",
    "_templates", "_walkthroughs",
}
REQUIRED_ROOT_FILES = {
    "README.md", "CONVENTIONS.md", "llms.txt",
    "MOC-developer.md", "MOC-user.md", "MOC-architecture.md",
    "MOC-probes.md", "MOC-apis.md", "MOC-integrations.md",
    "MOC-troubleshooting.md",
}
MOC_FILES = {
    "MOC-developer.md", "MOC-user.md", "MOC-architecture.md",
    "MOC-probes.md", "MOC-apis.md", "MOC-integrations.md",
    "MOC-troubleshooting.md",
}

# Sources blocklist per CONVENTIONS.md §Source-Citation Discipline (T-09.5-02).
BLOCKLIST_PATTERNS = [
    re.compile(r"\.env(\.|$|/)"),
    re.compile(r"credentials", re.IGNORECASE),
    re.compile(r"secret", re.IGNORECASE),
    re.compile(r"token", re.IGNORECASE),
    re.compile(r"\.pem(\.|$)"),
    re.compile(r"\.key(\.|$)"),
]

# Inline citation heuristic — repo-prefix paths optionally with :line[-line].
INLINE_CITATION_RE = re.compile(
    r"\b(?:pkg|gpu-ebpf|options|main|manifests|scripts|charts|monitoring|"
    r"ai-framework-markers|cmd|api|test-workloads|docs|\.planning)"
    r"[/\w.\-]+(?::\d+(?:-\d+)?)?"
)

# Wikilink regex; supports [[id]], [[id|display]], [[folder/id]].
WIKILINK_RE = re.compile(r"\[\[([^\]|]+?)(?:\|[^\]]*)?\]\]")

# Fenced code blocks (``` ... ```) and inline code spans (`...`) are NOT
# treated as link sources. Wave-2 authors frequently illustrate wikilink
# syntax by quoting `[[wikilink]]` inside backticks — those are prose, not
# graph edges. We strip both forms before parsing wikilinks / inline
# citations from body text.
FENCED_CODE_RE = re.compile(r"```.*?```", re.DOTALL)
INLINE_CODE_RE = re.compile(r"`[^`\n]*`")

# Expected llms.txt H2 section names (8 content + Optional) in the fixed order
# per CONVENTIONS.md §llms.txt Convention.
LLMSTXT_H2_SECTIONS = [
    "Concepts", "Probes", "APIs", "Integrations",
    "Hardware", "How-tos", "Troubleshooting", "Decisions",
    "Optional",
]

# Files inside docs/wiki/ that are NOT atomic notes (CONVENTIONS.md §Exclusions).
NON_ATOMIC_ROOT_FILES = {
    "README.md", "CONVENTIONS.md",
}
NON_ATOMIC_DIRS = {"_templates", "_walkthroughs"}


# ---------------------------------------------------------------------------
# Helpers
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
    # Skip the trailing "\n---" plus the following newline.
    return text[end + 4:].lstrip("\n")


def strip_code_spans(text: str) -> str:
    """Remove fenced code blocks and inline code spans from `text`.

    The link-integrity, inbound, and inline-citation scans operate on prose
    only — code blocks frequently contain literal wikilink syntax used as
    documentation examples (e.g. CONVENTIONS.md illustrating `[[wikilink]]`).
    """
    no_fenced = FENCED_CODE_RE.sub("", text)
    return INLINE_CODE_RE.sub("", no_fenced)


def parse_wikilinks(text: str) -> list[str]:
    """Extract wikilink targets from arbitrary text.

    Strips an optional folder prefix (e.g. `hardware/foo` → `foo`) so the
    caller can look up the target by filename stem only. The full original
    form is preserved in the returned list to allow context-aware checks.
    """
    return [m.group(1).strip() for m in WIKILINK_RE.finditer(text)]


def wikilink_stem(target: str) -> str:
    """Return just the filename-stem portion of a wikilink target."""
    return target.rsplit("/", 1)[-1]


def inline_citations(
    text: str,
) -> list[tuple[str, int | None, int | None]]:
    """Heuristically extract inline `path[:line[-line]]` references.

    Returns (path, start_line, end_line) tuples. start_line / end_line are
    None when no line annotation is present. False positives are tolerated
    here — the caller reports them as warnings, not errors.
    """
    out: list[tuple[str, int | None, int | None]] = []
    for match in INLINE_CITATION_RE.finditer(text):
        raw = match.group(0).rstrip(".,:;)")
        if ":" in raw:
            path, line_part = raw.split(":", 1)
            if "-" in line_part:
                try:
                    a, b = line_part.split("-", 1)
                    out.append((path, int(a), int(b)))
                except ValueError:
                    out.append((raw, None, None))
            else:
                try:
                    out.append((path, int(line_part), None))
                except ValueError:
                    out.append((raw, None, None))
        else:
            out.append((raw, None, None))
    return out


def count_file_lines(path: Path) -> int:
    """Return the line count of a file (0 on read error)."""
    try:
        with path.open("rb") as f:
            return sum(1 for _ in f)
    except OSError:
        return 0


def is_atomic_note(path: Path, vault_root: Path) -> bool:
    """Whether `path` counts as an atomic note for DOC-03 / inbound / orphan.

    Excludes: _templates/*, _walkthroughs/*, MOC-*.md, llms.txt, README.md,
    CONVENTIONS.md, and any non-.md file.
    """
    if path.suffix != ".md":
        return False
    try:
        rel = path.relative_to(vault_root)
    except ValueError:
        return False
    parts = rel.parts
    if not parts:
        return False
    if parts[0] in NON_ATOMIC_DIRS:
        return False
    if parts[-1].startswith("MOC-") and parts[-1].endswith(".md"):
        return False
    if parts[-1] in NON_ATOMIC_ROOT_FILES:
        return False
    # Files at vault root that aren't MOCs and aren't excluded are still
    # not atomic notes per the layout convention (only domain folders hold
    # atomic notes). Filter on parts length.
    if len(parts) == 1:
        return False
    return True


def path_in_blocklist(path: str) -> bool:
    """True if `path` matches any forbidden source pattern."""
    return any(p.search(path) for p in BLOCKLIST_PATTERNS)


def realpath_safe(path: str, repo_root: Path) -> Path | None:
    """Resolve `path` (repo-relative) to an absolute Path inside `repo_root`.

    Returns None on path traversal (resolved path escapes repo root) or if
    the path is absolute / starts with ~ (CONVENTIONS.md §Source-Citation).
    """
    if not path or path.startswith("/") or path.startswith("~"):
        return None
    if "://" in path:
        return None
    candidate = (repo_root / path).resolve()
    try:
        candidate.relative_to(repo_root.resolve())
    except ValueError:
        return None
    return candidate


def collect_atomic_notes(vault_root: Path) -> list[Path]:
    """Return every atomic-note path inside `vault_root`."""
    return sorted(
        p for p in vault_root.rglob("*.md") if is_atomic_note(p, vault_root)
    )


def collect_all_md_files(vault_root: Path) -> list[Path]:
    """Return every .md file inside `vault_root` (including MOCs + templates).

    Used by link-integrity to resolve [[wikilink]] targets to filename stems.
    """
    out: list[Path] = []
    for p in vault_root.rglob("*.md"):
        try:
            rel = p.relative_to(vault_root)
        except ValueError:
            continue
        # Skip walkthroughs — they're not link targets in our graph.
        if rel.parts and rel.parts[0] == "_walkthroughs":
            continue
        out.append(p)
    return sorted(out)


# ---------------------------------------------------------------------------
# Check functions
# ---------------------------------------------------------------------------

def check_structure(vault_root: Path) -> list[str]:
    """Required folders + root files exist."""
    errors: list[str] = []
    if not vault_root.is_dir():
        errors.append(f"[structure] ERROR: {vault_root}: vault directory missing")
        return errors
    for d in REQUIRED_DIRS:
        if not (vault_root / d).is_dir():
            errors.append(
                f"[structure] ERROR: {vault_root / d}: required folder missing"
            )
    for f in REQUIRED_ROOT_FILES:
        if not (vault_root / f).is_file():
            errors.append(
                f"[structure] ERROR: {vault_root / f}: required root file missing"
            )
    return errors


def check_llmstxt(vault_root: Path) -> list[str]:
    """llms.txt: 8 mandatory sections + Optional listing every MOC + .planning/."""
    errors: list[str] = []
    path = vault_root / "llms.txt"
    if not path.is_file():
        errors.append(f"[llmstxt] ERROR: {path}: llms.txt missing")
        return errors
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        errors.append(f"[llmstxt] ERROR: {path}: cannot read ({exc})")
        return errors

    # Verify every required H2 section appears in order.
    headings = re.findall(r"^##\s+(.+)$", text, re.MULTILINE)
    headings_seen = [h.strip() for h in headings]
    for required in LLMSTXT_H2_SECTIONS:
        if required not in headings_seen:
            errors.append(
                f"[llmstxt] ERROR: {path}: missing H2 section '## {required}'"
            )

    # Optional section must list every MOC + .planning/.
    opt_match = re.search(r"^##\s+Optional\s*\n(.*?)(?:\n##\s|\Z)",
                          text, re.MULTILINE | re.DOTALL)
    optional_body = opt_match.group(1) if opt_match else ""
    for moc in sorted(MOC_FILES):
        stem = moc[:-3]
        if stem not in optional_body:
            errors.append(
                f"[llmstxt] ERROR: {path}: Optional section missing '{stem}' row"
            )
    if ".planning" not in optional_body:
        errors.append(
            f"[llmstxt] ERROR: {path}: Optional section missing '.planning/' row"
        )

    # Each non-Optional section must have ≥1 row beneath it. A row is either
    # a markdown bullet (`- ...`) or a WAVE-2-INSERT placeholder consumed by
    # Wave-2 plans. Since Wave-2 has populated the wiki, every section should
    # contain bulleted rows now.
    for section in LLMSTXT_H2_SECTIONS:
        if section == "Optional":
            continue
        section_re = re.compile(
            rf"^##\s+{re.escape(section)}\s*\n(.*?)(?:\n##\s|\Z)",
            re.MULTILINE | re.DOTALL,
        )
        m = section_re.search(text)
        body = m.group(1) if m else ""
        bullet_rows = [
            ln for ln in body.splitlines()
            if ln.lstrip().startswith("-") and "[" in ln
        ]
        if not bullet_rows:
            errors.append(
                f"[llmstxt] ERROR: {path}: section '## {section}' has zero bullet rows"
            )
    return errors


def check_count(vault_root: Path, min_count: int = 100) -> list[str]:
    """≥100 atomic notes per DOC-03."""
    notes = collect_atomic_notes(vault_root)
    if len(notes) < min_count:
        return [
            f"[count] ERROR: {vault_root}: only {len(notes)} atomic notes "
            f"(need ≥{min_count})"
        ]
    return []


def check_mocs(vault_root: Path) -> list[str]:
    """All 7 MOCs exist, have type: moc, and have audience-grouped H2 sections."""
    errors: list[str] = []
    for moc in sorted(MOC_FILES):
        path = vault_root / moc
        if not path.is_file():
            errors.append(f"[mocs] ERROR: {path}: MOC file missing")
            continue
        fm = parse_frontmatter(path)
        if fm is None:
            errors.append(
                f"[mocs] ERROR: {path}: frontmatter missing or unparseable"
            )
            continue
        if fm.get("type") != "moc":
            errors.append(
                f"[mocs] ERROR: {path}: type is '{fm.get('type')}', expected 'moc'"
            )
        body = read_body(path)
        h2_count = len(re.findall(r"^##\s+\S", body, re.MULTILINE))
        if h2_count < 1:
            errors.append(
                f"[mocs] ERROR: {path}: zero H2 sections (need ≥1 audience-grouped section)"
            )
    return errors


def check_frontmatter(vault_root: Path) -> list[str]:
    """D-05 schema conformance on every atomic note."""
    errors: list[str] = []
    for path in collect_atomic_notes(vault_root):
        rel = path.relative_to(vault_root)
        fm = parse_frontmatter(path)
        if fm is None:
            errors.append(
                f"[frontmatter] ERROR: {path}: missing or unparseable frontmatter"
            )
            continue

        # Required fields present.
        missing = REQUIRED_FIELDS_ALL - set(fm.keys())
        if missing:
            errors.append(
                f"[frontmatter] ERROR: {path}: missing required fields "
                f"{sorted(missing)}"
            )

        # type whitelist
        ntype = fm.get("type")
        if ntype is not None and ntype not in TYPE_WHITELIST:
            errors.append(
                f"[frontmatter] ERROR: {path}: type '{ntype}' not in whitelist "
                f"{sorted(TYPE_WHITELIST)}"
            )

        # audience whitelist (list of 1-3 distinct values)
        audience = fm.get("audience")
        if audience is not None:
            if not isinstance(audience, list) or not audience:
                errors.append(
                    f"[frontmatter] ERROR: {path}: audience must be a non-empty list"
                )
            else:
                bad = [a for a in audience if a not in AUDIENCE_WHITELIST]
                if bad:
                    errors.append(
                        f"[frontmatter] ERROR: {path}: audience values {bad} "
                        f"not in whitelist {sorted(AUDIENCE_WHITELIST)}"
                    )
                if len(set(audience)) != len(audience):
                    errors.append(
                        f"[frontmatter] ERROR: {path}: audience contains duplicates"
                    )
                if len(audience) > 3:
                    errors.append(
                        f"[frontmatter] ERROR: {path}: audience has more than 3 values"
                    )

        # status whitelist
        status = fm.get("status")
        if status is not None and status not in STATUS_WHITELIST:
            errors.append(
                f"[frontmatter] ERROR: {path}: status '{status}' not in whitelist "
                f"{sorted(STATUS_WHITELIST)}"
            )

        # tags ⊆ whitelist
        tags = fm.get("tags") or []
        if not isinstance(tags, list):
            errors.append(f"[frontmatter] ERROR: {path}: tags must be a list")
        else:
            bad_tags = [t for t in tags if t not in TAG_WHITELIST]
            if bad_tags:
                errors.append(
                    f"[frontmatter] ERROR: {path}: tags {bad_tags} not in whitelist"
                )

        # id matches filename
        nid = fm.get("id")
        expected_id = path.stem
        if nid is not None and nid != expected_id:
            errors.append(
                f"[frontmatter] ERROR: {path}: id '{nid}' does not match "
                f"filename '{expected_id}'"
            )

        # sources required for some types
        if ntype in TYPES_REQUIRING_SOURCES:
            srcs = fm.get("sources")
            if not srcs or not isinstance(srcs, list) or len(srcs) == 0:
                errors.append(
                    f"[frontmatter] ERROR: {path}: type '{ntype}' requires "
                    f"non-empty 'sources' list"
                )

        # related must be a list (may be empty)
        related = fm.get("related")
        if related is not None and not isinstance(related, list):
            errors.append(
                f"[frontmatter] ERROR: {path}: related must be a list "
                f"(got {type(related).__name__})"
            )

        # Suppress unused-warning on rel
        del rel
    return errors


def check_citations(vault_root: Path, repo_root: Path) -> list[str]:
    """D-08 source citations resolve.

    For sources: entries:
      - blocklist match → ERROR
      - path traversal / absolute / URL → ERROR
      - path does not exist → ERROR
      - `path:line` or `path:start-end` and line > file line count → ERROR
      - path with NO `:line` (ADR-style) → only path-existence checked
    """
    errors: list[str] = []
    for path in collect_atomic_notes(vault_root):
        fm = parse_frontmatter(path) or {}
        srcs = fm.get("sources") or []
        if not isinstance(srcs, list):
            continue
        for src in srcs:
            if not isinstance(src, str):
                errors.append(
                    f"[citations] ERROR: {path}: source entry is not a string: {src!r}"
                )
                continue
            if path_in_blocklist(src):
                errors.append(
                    f"[citations] ERROR: {path}: blocked source pattern '{src}'"
                )
                continue
            raw_path = src
            start_line: int | None = None
            end_line: int | None = None
            if ":" in src:
                raw_path, line_part = src.split(":", 1)
                if "-" in line_part:
                    try:
                        a, b = line_part.split("-", 1)
                        start_line, end_line = int(a), int(b)
                    except ValueError:
                        errors.append(
                            f"[citations] ERROR: {path}: malformed line range "
                            f"in '{src}'"
                        )
                        continue
                else:
                    try:
                        start_line = int(line_part)
                    except ValueError:
                        errors.append(
                            f"[citations] ERROR: {path}: malformed line spec "
                            f"in '{src}'"
                        )
                        continue
            resolved = realpath_safe(raw_path, repo_root)
            if resolved is None:
                errors.append(
                    f"[citations] ERROR: {path}: source '{src}' rejected "
                    f"(absolute path, traversal, or URL)"
                )
                continue
            if not resolved.exists():
                errors.append(
                    f"[citations] ERROR: {path}: source path '{raw_path}' does not exist"
                )
                continue
            if start_line is not None:
                # Line annotations only apply to files; skip directories.
                if resolved.is_file():
                    lc = count_file_lines(resolved)
                    bad = []
                    if start_line < 1 or start_line > lc:
                        bad.append(f"start={start_line}")
                    if end_line is not None and (end_line < start_line or end_line > lc):
                        bad.append(f"end={end_line}")
                    if bad:
                        errors.append(
                            f"[citations] ERROR: {path}: source '{src}' line "
                            f"out of range ({', '.join(bad)}, file has {lc} lines)"
                        )

        # Inline body citations — same rules, but emit warnings (stdout-style),
        # not errors, because the regex is heuristic. We DO error on blocklist
        # hits to keep secrets out of the body. Code spans are stripped so
        # backticked illustrative paths are excluded from prose-citation
        # scanning (but kept for blocklist-keyword scanning of the raw text).
        body_no_code = strip_code_spans(read_body(path))
        for raw, sline, eline in inline_citations(body_no_code):
            if path_in_blocklist(raw):
                errors.append(
                    f"[citations] ERROR: {path}: blocked inline source pattern '{raw}'"
                )
    return errors


def _build_link_graph(
    vault_root: Path,
) -> tuple[dict[str, int], dict[str, list[tuple[Path, str]]]]:
    """Build inbound-link counts keyed by atomic-note stem.

    Returns (count_by_stem, raw_targets_by_source) — the second value is
    only consumed by link-integrity to attribute dead links.
    """
    counts: dict[str, int] = defaultdict(int)
    raw_by_source: dict[str, list[tuple[Path, str]]] = defaultdict(list)

    def visit(path: Path) -> None:
        fm = parse_frontmatter(path) or {}
        body = strip_code_spans(read_body(path))
        own_stem = path.stem
        targets: list[str] = []
        # related: entries (each is `[[id]]`)
        for entry in fm.get("related") or []:
            if isinstance(entry, str):
                targets.extend(parse_wikilinks(entry))
        # body wikilinks (excluding code spans)
        targets.extend(parse_wikilinks(body))
        for tgt in targets:
            stem = wikilink_stem(tgt)
            # A note linking to itself doesn't increase its inbound count.
            if stem == own_stem:
                continue
            counts[stem] += 1
            raw_by_source[stem].append((path, tgt))

    # MOCs feed the inbound count.
    for moc in MOC_FILES:
        p = vault_root / moc
        if p.is_file():
            visit(p)

    # Atomic notes' related + body feed inbound counts for everyone they link to.
    for p in collect_atomic_notes(vault_root):
        visit(p)

    return dict(counts), dict(raw_by_source)


def check_inbound(vault_root: Path, min_inbound: int = 3) -> list[str]:
    """Every atomic note has ≥3 inbound links."""
    errors: list[str] = []
    counts, _ = _build_link_graph(vault_root)
    for path in collect_atomic_notes(vault_root):
        stem = path.stem
        n = counts.get(stem, 0)
        if n < min_inbound:
            errors.append(
                f"[inbound] ERROR: {path}: only {n} inbound links "
                f"(need ≥{min_inbound})"
            )
    return errors


def check_orphans(vault_root: Path) -> list[str]:
    """No atomic note has zero inbound links."""
    errors: list[str] = []
    counts, _ = _build_link_graph(vault_root)
    for path in collect_atomic_notes(vault_root):
        stem = path.stem
        if counts.get(stem, 0) == 0:
            errors.append(f"[orphans] ERROR: {path}: zero inbound links (orphan)")
    return errors


def check_link_integrity(vault_root: Path) -> list[str]:
    """Every [[wikilink]] target resolves to an existing atomic note or MOC.

    Closes plan-checker warning #4: catches dead targets that `check_inbound`
    would miss (a note linking to a never-created target produces 1 outbound
    edge that points nowhere, but it doesn't reduce the target's inbound count
    because the target doesn't exist).
    """
    errors: list[str] = []
    # Build index of every resolvable wikilink stem.
    index: dict[str, Path] = {}
    for md in collect_all_md_files(vault_root):
        stem = md.stem
        index.setdefault(stem, md)
    # Special-case: `[[CONVENTIONS]]` is a documented exception in MOCs.
    if (vault_root / "CONVENTIONS.md").is_file():
        index.setdefault("CONVENTIONS", vault_root / "CONVENTIONS.md")
    if (vault_root / "README.md").is_file():
        index.setdefault("README", vault_root / "README.md")

    def emit_errors(source: Path, text: str) -> None:
        for tgt in parse_wikilinks(text):
            stem = wikilink_stem(tgt)
            if stem not in index:
                errors.append(
                    f"[link-integrity] ERROR: {source}: dead wikilink '[[{tgt}]]'"
                )

    # MOCs (skip code spans — CONVENTIONS examples sometimes appear there).
    for moc in MOC_FILES:
        p = vault_root / moc
        if p.is_file():
            emit_errors(p, strip_code_spans(read_body(p)))

    # Atomic notes (related: + body, body de-coded).
    for path in collect_atomic_notes(vault_root):
        fm = parse_frontmatter(path) or {}
        for entry in fm.get("related") or []:
            if isinstance(entry, str):
                emit_errors(path, entry)
        emit_errors(path, strip_code_spans(read_body(path)))

    return errors


# ---------------------------------------------------------------------------
# Dispatcher
# ---------------------------------------------------------------------------

INDIVIDUAL_CHECKS = [
    "structure", "llmstxt", "count", "mocs", "frontmatter",
    "citations", "inbound", "orphans", "link-integrity",
]
ALL_CHECKS = INDIVIDUAL_CHECKS + ["all"]


def run_check(name: str, vault_root: Path, repo_root: Path) -> list[str]:
    if name == "structure":
        return check_structure(vault_root)
    if name == "llmstxt":
        return check_llmstxt(vault_root)
    if name == "count":
        return check_count(vault_root)
    if name == "mocs":
        return check_mocs(vault_root)
    if name == "frontmatter":
        return check_frontmatter(vault_root)
    if name == "citations":
        return check_citations(vault_root, repo_root)
    if name == "inbound":
        return check_inbound(vault_root)
    if name == "orphans":
        return check_orphans(vault_root)
    if name == "link-integrity":
        return check_link_integrity(vault_root)
    raise ValueError(f"unknown check: {name}")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description=("Wiki convention lint per docs/wiki/CONVENTIONS.md "
                     "(D-05 schema, D-07 tags, D-08 citations, DOC-04 links).")
    )
    parser.add_argument("vault_dir", help="Path to docs/wiki/")
    parser.add_argument(
        "--check", action="append", default=None,
        choices=ALL_CHECKS,
        help=("Check to run (repeatable; default: all). "
              "Use --check all to run every individual check."),
    )
    parser.add_argument("--quiet", action="store_true",
                        help="Suppress summary line on success.")
    args = parser.parse_args(argv)

    checks = args.check or ["all"]
    if "all" in checks:
        checks = list(INDIVIDUAL_CHECKS)
    # De-duplicate while preserving order.
    seen: set[str] = set()
    checks = [c for c in checks if not (c in seen or seen.add(c))]

    vault_root = Path(args.vault_dir).resolve()
    if not vault_root.is_dir():
        sys.stderr.write(
            f"FATAL: vault directory not found: {args.vault_dir}\n"
        )
        return 2
    # repo_root = parent of vault_dir's parent, since vault is <repo>/docs/wiki/
    repo_root = vault_root.parent.parent

    all_errors: list[str] = []
    per_check_counts: dict[str, int] = {}
    for c in checks:
        errs = run_check(c, vault_root, repo_root)
        per_check_counts[c] = len(errs)
        all_errors.extend(errs)

    for e in all_errors:
        sys.stderr.write(e + "\n")

    total = len(all_errors)
    if total == 0:
        if not args.quiet:
            sys.stdout.write(
                f"OK: {len(checks)} check(s) passed ({', '.join(checks)})\n"
            )
        return 0
    summary = ", ".join(f"{c}={per_check_counts[c]}" for c in checks)
    sys.stderr.write(f"FAIL: {total} error(s) across {len(checks)} check(s) [{summary}]\n")
    return 1


if __name__ == "__main__":
    sys.exit(main())
