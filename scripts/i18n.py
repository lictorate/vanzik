#!/usr/bin/env python3
"""Check the Simplified Chinese documentation against its English source.

    python scripts/i18n.py check              fail on broken translations, warn on outdated ones
    python scripts/i18n.py status             list every document and its state
    python scripts/i18n.py review FILE...     record that FILE matches the English as it is now

English is the source. A translation is outdated when its English file is no
longer the one it was last reviewed against, which docs/zh-CN/i18n.json records
as a git blob id. Only `review`, with the files named, changes that record.

Outdated and missing translations are warnings, so they never hold up a
release. What fails `check` is a translation that is wrong whatever its age: a
dead link, a changed code example, a diagram with other nodes or edges.
Workflow, glossary and coverage: docs/zh-CN/TRANSLATING.md.
"""
import collections
import fnmatch
import functools
import hashlib
import json
import os
import posixpath
import re
import subprocess
import sys
import unicodedata
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ZH_DIR = "docs/zh-CN"
MANIFEST = f"{ZH_DIR}/i18n.json"
GUIDE = f"{ZH_DIR}/TRANSLATING.md"  # English, for maintainers; not a translation

# Every Markdown file is in one of these two lists, so a new one is noticed.
TRANSLATED = ["README.md", "SECURITY.md", "SUPPORT.md", "docs/*.md", "examples/*.md", "plugins/*/README.md"]
NOT_TRANSLATED = {
    "CHANGELOG.md": "release history",
    "docs/releases/*": "release history",
    "CODE_OF_CONDUCT.md": "the English text is the authoritative one",
    ".github/*": "contributor templates",
    "docs/archive/*": "retired documents",
    "pkg/*": "generated files and test data",
}


# --- files -------------------------------------------------------------------

def git(*args):
    run = subprocess.run(["git", "-C", str(ROOT), *args], capture_output=True)
    return run.stdout if run.returncode == 0 else None


@functools.lru_cache(maxsize=None)
def read(path):
    file = ROOT / path
    # Windows checkouts have CRLF; git stores LF.
    return file.read_bytes().decode("utf-8").replace("\r\n", "\n") if file.is_file() else None


def matches(path, patterns):
    # In fnmatch `*` crosses `/`; compare the depth where that matters.
    return any(fnmatch.fnmatchcase(path, p) and (p not in TRANSLATED or path.count("/") == p.count("/"))
               for p in patterns)


def markdown_files():
    listed = git("ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.md")
    if listed is None:
        sys.exit("i18n: this needs a git checkout")
    return sorted({p for p in listed.decode("utf-8").split("\0") if p and (ROOT / p).is_file()})


def zh_path(path):
    if path == "README.md":
        return "README.zh-CN.md"
    return f"{ZH_DIR}/{path[5:] if path.startswith('docs/') else path}"


def is_zh(path):
    return path == "README.zh-CN.md" or path.startswith(ZH_DIR + "/")


def blob_id(text):
    data = text.encode("utf-8")
    return hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest()


def load_manifest():
    return json.loads(read(MANIFEST) or '{"reviewed": {}}')["reviewed"]


# --- parsing -----------------------------------------------------------------

FENCE = re.compile(r"^([ >]*)(`{3,}|~{3,})(.*)$")
CODE = re.compile(r"(?<!`)(`+)(?!`)((?:(?!\n[ >]*\n).)+?)(?<!`)\1(?!`)", re.S)
LINK = re.compile(r'(?<=\]\()[^)\s]+(?=(?:\s+"[^"]*")?\))|(?<=\bhref=")[^"]+|(?<=\bsrc=")[^"]+|(?<=\bsrcset=")[^"]+')
SEMVER = re.compile(r"\d+\.\d+\.\d+")

Section = collections.namedtuple("Section", "level slug title text")
Doc = collections.namedtuple("Doc", "sections blocks prose")


def slugger():
    """GitHub's heading anchors."""
    seen = collections.Counter()

    def slug(title):
        text = re.sub(r"!?\[([^\]]*)\]\([^)]*\)", r"\1", title)
        if "`" not in text:
            text = re.sub(r"<[^>]+>", "", text)
        text = re.sub(r"\*\*|__|(?<!\w)\*(?=\S)|(?<=\S)\*(?!\w)", "", text).replace("`", "").strip().lower()
        text = "".join(c for c in text if c in " -_" or unicodedata.category(c)[0] in "LN"
                       or unicodedata.category(c) in ("Mn", "Mc", "Pc")).replace(" ", "-")
        seen[text] += 1
        return text if seen[text] == 1 else f"{text}-{seen[text] - 1}"
    return slug


def is_selector(line):
    return "简体中文" in line and "English" in line and " | " in line


@functools.lru_cache(maxsize=None)
def parse(text):
    """Split a document into sections, code blocks and the prose outside them."""
    blocks, prose, fence = [], [], None
    for line in text.split("\n"):
        mark = FENCE.match(line)
        if fence:
            if mark and mark[2][0] == fence[1][0] and len(mark[2]) >= len(fence[1]) and not mark[3].strip():
                blocks.append((fence[2], "\n".join(fence[3])))
                fence = None
            else:
                indent = len(fence[0])
                fence[3].append((line[indent:] if not line[:indent].strip(" >") else line).rstrip())
            continue
        if mark:
            fence = (mark[1], mark[2], mark[3].strip(), [])
            prose.append("")
        elif not is_selector(line):
            prose.append(line)
    slug, sections, current = slugger(), [], [0, "", "(top)", []]
    for line in prose:
        head = re.match(r"^(#{1,6})\s+(.*?)\s*#*$", line)
        if head:
            sections.append(current)
            current = [len(head[1]), slug(head[2]), head[2], []]
        current[3].append(line)
    sections.append(current)
    return Doc([Section(a, b, c, "\n".join(d)) for a, b, c, d in sections], blocks, "\n".join(prose))


def inline_code(text):
    # A code span that wraps in the English source is one line in the Chinese,
    # so white space is not compared.
    text = re.sub(r"\n\s*(?:> ?)?", " ", text.replace("<code>", "`").replace("</code>", "`"))
    return {re.sub(r"\s+", "", m[2]) for m in CODE.finditer(text)}


def tables(text):
    shape, row = [], []
    for line in text.split("\n") + [""]:
        if line.lstrip().startswith("|"):
            row.append(len(re.findall(r"(?<!\\)\|", CODE.sub("x", line))) - 1)
        elif row:
            shape.append(row)
            row = []
    return shape


def links(text):
    return LINK.findall(CODE.sub("x", text))  # `[a](b)` in code is not a link


def diagram_structure(code):
    """A Mermaid diagram without its human-readable text."""
    out = []
    for line in code.split("\n"):
        line = re.sub(r"(accTitle|accDescr)\s*:.*", r"\1", line.strip())
        line = re.sub(r'"[^"]*"', '""', line)
        line = re.sub(r"\|[^|]*\|", "||", line)
        line = re.sub(r"^((?:participant|actor)\s+\w+\s+as)\s.*", r"\1", line)
        line = re.sub(r"^(loop|alt|else|opt|par|and|critical|option|break|title)\b.*", r"\1", line)
        if not re.match(r"(classDef|class|style|linkStyle)\b", line):
            # `a->>b: message`, `Note over a: text`, `s1 --> s2: label`, `s1: label`
            line = re.sub(r"^([^:\"]*\w)\s*:(?!:).*", r"\1:", line)
        if line:
            out.append(line)
    return out


def bold_breaks(prose):
    """`**` that CommonMark does not read as bold because of CJK punctuation."""
    found = []
    punctuation = lambda c: unicodedata.category(c)[0] in "PS"
    for line in prose.split("\n"):
        line = CODE.sub("x", line)
        for n, mark in enumerate(re.finditer(r"\*\*", line)):
            before, after = line[mark.start() - 1:mark.start()] or " ", line[mark.end():mark.end() + 1] or " "
            inside, outside = (after, before) if n % 2 == 0 else (before, after)
            if inside != "*" and punctuation(inside) and not (outside.isspace() or punctuation(outside)):
                found.append(line[max(0, mark.start() - 12):mark.end() + 12])
    return found


# --- comparison --------------------------------------------------------------

def anchors(path):
    text = read(path)
    return {s.slug for s in parse(text).sections} | set(re.findall(r'\b(?:id|name)="([^"]+)"', text))


def resolve(path, target):
    """(repository path, anchor) of a relative link, or None for an outside one."""
    if re.match(r"[a-z][a-z0-9+.-]*:|//", target, re.I):
        return None
    file, _, anchor = target.partition("#")
    return posixpath.normpath(posixpath.join(posixpath.dirname(path), file)) if file else path, anchor


def expected_target(en, target, translated):
    """Where the Chinese copy of an English link has to point."""
    where = resolve(en, target)
    if where is None:
        return target
    file, anchor = where
    if file in translated:
        if anchor:
            ours, theirs = parse(read(file)).sections, parse(read(zh_path(file))).sections
            anchor = next((z.slug for e, z in zip(ours, theirs) if e.slug == anchor), anchor)
        file = zh_path(file)
    else:
        stem, ext = posixpath.splitext(file)
        if (ROOT / f"{stem}.zh-CN{ext}").is_file():
            file = f"{stem}.zh-CN{ext}"
    return file, anchor


def broken_links(path):
    text = read(path)
    for target in links("\n".join([line for line in text.split("\n") if is_selector(line)] + [parse(text).prose])):
        where = resolve(path, target)
        if where is None:
            continue
        file, anchor = where
        if not (ROOT / file).exists():
            yield f"broken link {target}"
        elif anchor and file.endswith(".md") and anchor not in anchors(file):
            yield f"broken anchor {target}"


def differences(en, english, chinese, translated):
    """What makes the Chinese text structurally different from this English text."""
    a, b = parse(english), parse(chinese)
    out = []
    if [lang for lang, _ in a.blocks] != [lang for lang, _ in b.blocks]:
        out.append(f"code blocks differ in number or language ({len(a.blocks)} in English, {len(b.blocks)} in Chinese)")
    else:
        for n, ((lang, old), (_, new)) in enumerate(zip(a.blocks, b.blocks), 1):
            if lang == "mermaid":
                if diagram_structure(old) != diagram_structure(new):
                    out.append(f"code block {n}: the Mermaid diagram has other nodes, edges, grouping or styling")
            elif old != new:
                line = next((i for i, (x, y) in enumerate(zip(old.split("\n"), new.split("\n")), 1) if x != y), "last")
                out.append(f"code block {n} ({lang or 'text'}): changed at its line {line}")
    if [s.level for s in a.sections] != [s.level for s in b.sections]:
        out.append(f"headings differ in number or level ({len(a.sections) - 1} in English, {len(b.sections) - 1} in Chinese)")
        return out
    for old, new in zip(a.sections, b.sections):
        lost, added = inline_code(old.text) - inline_code(new.text), inline_code(new.text) - inline_code(old.text)
        if lost or added:
            out.append(f"'{new.title}': inline code differs, missing {sorted(lost)}, extra {sorted(added)}")
        if tables(old.text) != tables(new.text):
            out.append(f"'{new.title}': table rows or columns differ")
        want = collections.Counter(expected_target(en, t, translated) for t in links(old.text))
        have = collections.Counter(resolve(zh_path(en), t) or t for t in links(new.text))
        if want != have:
            out.append(f"'{new.title}': links differ, missing {list(want - have)}, extra {list(have - want)}")
    if collections.Counter(SEMVER.findall(english)) != collections.Counter(SEMVER.findall(chinese)):
        out.append("version numbers differ")
    return out


Result = collections.namedtuple("Result", "state errors warnings")


def inspect(en, reviewed, translated):
    zh, english = zh_path(en), read(en)
    if en not in translated:
        return Result("missing", [], [f"not translated yet: {zh} does not exist"])
    chinese = read(zh)
    errors = list(broken_links(zh))
    errors += [f"bold text will not render, add a space outside the **: …{b}…" for b in bold_breaks(parse(chinese).prose)]
    selectors = [t for line in chinese.split("\n") if is_selector(line) for t in LINK.findall(line)]
    if not any(resolve(zh, t) == (en, "") for t in selectors):
        errors.append(f"the language selector does not link to {en}")
    if not any("简体中文" in line and (zh in line or posixpath.relpath(zh, posixpath.dirname(en) or ".") in line)
               for line in english.split("\n")[:12]):
        errors.append(f"{en} has no language selector linking to this file")

    now = differences(en, english, chinese, translated)
    blob = reviewed.get(en)
    if blob is None:
        return Result("not reviewed", errors + now, [f"never reviewed: python scripts/i18n.py review {en}"])
    if blob == blob_id(english):
        return Result("current", errors + now, [])

    # The English moved on, so differing from it is expected. The translation
    # is still wrong if it matches neither the new text nor the reviewed one.
    old = git("cat-file", "blob", blob)
    old = old.decode("utf-8").replace("\r\n", "\n") if old is not None else None
    if old is not None and SEMVER.sub("V", old) == SEMVER.sub("V", english) and not now:
        return Result("current", errors, [])  # only a version bump, made in both languages
    hint = f"git diff {blob[:12]} -- {en}" if old is not None else f"git log -p -- {en}"
    warnings = [f"outdated: {en} changed since the last review; see `{hint}`"]
    if now and old is not None:
        known = set(parse(english).blocks) | set(parse(old).blocks)
        shapes = [diagram_structure(code) for lang, code in known if lang == "mermaid"]
        for n, (lang, code) in enumerate(parse(chinese).blocks, 1):
            if (diagram_structure(code) not in shapes) if lang == "mermaid" else ((lang, code) not in known):
                errors.append(f"code block {n} ({lang or 'text'}) is in neither the current nor the reviewed English")
    return Result("outdated", errors, warnings + [f"differs from the current English: {d}" for d in now])


def survey():
    files = markdown_files()
    sources = [p for p in files if matches(p, TRANSLATED) and not is_zh(p)]
    translated = {p for p in sources if (ROOT / zh_path(p)).is_file()}
    results = {p: inspect(p, load_manifest(), translated) for p in sources}
    expected = {zh_path(p) for p in sources} | {GUIDE}
    general_errors = [(p, "orphaned: its English source is gone") for p in files if is_zh(p) and p not in expected]
    general_errors += [(p, e) for p in sources for e in broken_links(p)]
    general_warnings = [(p, "in neither list at the top of scripts/i18n.py: translate it or exclude it")
                        for p in files if not is_zh(p) and p not in sources and not matches(p, NOT_TRANSLATED)]
    return results, general_errors, general_warnings


# --- commands ----------------------------------------------------------------

def report(kind, path, message):
    print(f"{kind}: {path}: {message}")
    if os.environ.get("GITHUB_ACTIONS"):
        print(f"::{kind} file={path}::{message}")


def check():
    results, errors, warnings = survey()
    errors += [(zh_path(p), e) for p, r in results.items() for e in r.errors]
    warnings += [(zh_path(p), w) for p, r in results.items() for w in r.warnings]
    for path, message in warnings:
        report("warning", path, message)
    for path, message in errors:
        report("error", path, message)
    count = collections.Counter(r.state for r in results.values())
    print(f"i18n: {len(results)} documents, " + ", ".join(f"{n} {s}" for s, n in count.most_common())
          + f"; {len(errors)} errors, {len(warnings)} warnings")
    return 1 if errors else 0


def status():
    results, _, warnings = survey()
    for path, result in results.items():
        print(f"{result.state:13} {path}  ->  {zh_path(path)}" + (f"  ({len(result.errors)} errors)" if result.errors else ""))
    for path, message in warnings:
        print(f"{'unlisted':13} {path}")
    total, done = len(results), sum(r.state != "missing" for r in results.values())
    current = sum(r.state == "current" for r in results.values())
    print(f"\nTranslated {done} of {total} ({100 * done // max(total, 1)}%), {current} up to date")
    return 0


def review(names):
    if not names:
        sys.exit("i18n: name the files you reviewed, for example: python scripts/i18n.py review docs/API.md")
    results, _, _ = survey()
    by_zh = {zh_path(p): p for p in results}
    reviewed, failed = load_manifest(), False
    for name in names:
        path = posixpath.normpath(name.replace("\\", "/"))
        path = by_zh.get(path, path)
        if path not in results or results[path].state == "missing":
            print(f"error: {name}: not a translated document")
            failed = True
            continue
        translated = {p for p, r in results.items() if r.state != "missing"}
        problems = differences(path, read(path), read(zh_path(path)), translated) + list(broken_links(zh_path(path)))
        if problems:
            failed = True
            for problem in problems:
                print(f"error: {zh_path(path)}: {problem}")
            continue
        reviewed[path] = blob_id(read(path))
        print(f"reviewed: {zh_path(path)}")
    kept = {p: reviewed[p] for p in sorted(reviewed) if p in results}
    (ROOT / MANIFEST).write_text(json.dumps({"reviewed": kept}, indent=2) + "\n", encoding="utf-8", newline="\n")
    return 1 if failed else 0


if __name__ == "__main__":
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")
    command, rest = (sys.argv[1] if len(sys.argv) > 1 else ""), sys.argv[2:]
    if command == "review":
        sys.exit(review(rest))
    if command not in ("check", "status") or rest:
        sys.exit(__doc__)
    sys.exit(check() if command == "check" else status())
