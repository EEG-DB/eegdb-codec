"""Verify local Markdown links, navigation and examples."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
FENCE = re.compile(r"^```(\w*)\n(.*?)^```[ \t]*$", re.M | re.S)
RUN = re.compile(r"^<!-- run(?:: ([^\n]+))? -->\n" + FENCE.pattern, re.M | re.S)


def check_links():
    files = [
        *ROOT.glob("README*.md"),
        *DOCS.rglob("*.md"),
        *(ROOT / "test/bench").glob("README*.md"),
    ]
    for path in files:
        source = FENCE.sub("", path.read_text())
        if DOCS / "en" in path.parents or path.name == "README.en.md":
            if re.search("[一-龥]", source.replace("[简体中文]", "")):
                raise SystemExit(f"Unexpected Chinese text in {path}")
        for lang, code in FENCE.findall(path.read_text()):
            if lang == "json":
                json.loads(code)
            if lang == "bash":
                subprocess.run(["bash", "-n"], input=code, text=True, check=True)
        for link in re.findall(r"\]\(([^)]+)\)", source):
            url = urlsplit(link)
            # Resolve sibling repositories when the workspace contains them.
            github = re.fullmatch(r"/EEG-DB/([A-Za-z0-9.-]+)/(?:blob|tree)/main/(.+)", url.path)
            if url.netloc == "github.com" and github:
                sibling = ROOT.parent / github[1]
                if (sibling / ".git").exists() and not (sibling / github[2]).exists():
                    raise SystemExit(f"{path}: missing sibling target {link}")
            if url.scheme or url.netloc:
                continue
            dest = path.parent / unquote(url.path) if url.path else path
            if not dest.exists():
                raise SystemExit(f"{path}: missing {link}")
            if url.fragment and dest.suffix == ".md":
                body = FENCE.sub("", dest.read_text())
                ids = set(re.findall(r'<a id="([^"]+)"', body))
                for title in re.findall(r"^#+ (.+)$", body, re.M):
                    ids.add(re.sub(r"[^\w -]", "", title.lower()).replace(" ", "-"))
                if unquote(url.fragment) not in ids:
                    raise SystemExit(f"{path}: missing anchor in {link}")
    print(f"Local links checked in {len(files)} files")


def check_navigation(path, other):
    body = path.read_text()
    switch = Path(os.path.relpath(other, path.parent)).as_posix()
    if f"]({switch})" not in body:
        raise SystemExit(f"Missing language switch in {path}")
    if path.parent == ROOT:
        return body
    # Chapter indexes belong to their parent index. Other pages belong to their chapter.
    parent = path.parent.parent if path.name == "README.md" else path.parent
    index = parent / "README.md"
    if parent in (DOCS / "en", DOCS / "zh-CN"):
        index = ROOT / ("README.en.md" if parent.name == "en" else "README.md")
    link = path.relative_to(index.parent).as_posix()
    if not index.exists() or f"]({link})" not in FENCE.sub("", index.read_text()):
        raise SystemExit(f"Missing navigation link to {link} in {index}")
    return body


def check_translations():
    en, zh = DOCS / "en", DOCS / "zh-CN"
    pages = {p.relative_to(en) for p in en.rglob("*.md")}
    missing = pages ^ {p.relative_to(zh) for p in zh.rglob("*.md")}
    if missing:
        raise SystemExit(f"Unpaired documents: {sorted(map(str, missing))}")
    tasks = []
    for rel in [Path("README.md"), *sorted(pages)]:
        names = rel.parent.parts if rel.name == "README.md" else (*rel.parent.parts, rel.stem)
        for name in names:
            if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name):
                raise SystemExit(f"Use lowercase names with hyphens: {rel}")
        if rel == Path("README.md"):
            english, chinese = ROOT / "README.en.md", ROOT / "README.md"
        else:
            english, chinese = en / rel, zh / rel
        a = check_navigation(english, chinese)
        b = check_navigation(chinese, english)
        examples = RUN.findall(a)
        if FENCE.findall(a) != FENCE.findall(b) or examples != RUN.findall(b):
            raise SystemExit(f"Divergent code or example markers in {rel}")
        for body in (a, b):
            if len(re.findall(r"^<!-- run", body, re.M)) != len(examples):
                raise SystemExit(f"Invalid example marker in {rel}")
        for expected, lang, code in examples:
            if lang != "go" or expected:
                raise SystemExit(f"Expected a standalone Go program in {rel}")
            tasks.append((english, code))
    print(f"{len(pages) + 1} bilingual page pairs checked")
    return tasks


def run_examples(tasks):
    if not tasks:
        raise SystemExit("Missing runnable Go examples")
    with TemporaryDirectory() as tmp:
        program = Path(tmp) / "main.go"
        for path, code in tasks:
            print(f"Running {path.relative_to(ROOT)}", flush=True)
            program.write_text(code)
            subprocess.run(["go", "run", str(program)], cwd=ROOT, check=True)


def check_ids():
    source = (ROOT / "pkg/wire/algo.go").read_text()
    ids = set(re.findall(r"(Algo\w+)\s+Algo\s*=\s*(0x\w+)", source))
    for language in ("zh-CN", "en"):
        body = (DOCS / language / "formats/README.md").read_text()
        documented = {(name, value) for value, name in re.findall(
            r"^\| (0x\w+) \| `(Algo\w+)`", body, re.M)}
        if not ids or documented != ids:
            raise SystemExit(f"{language} algorithm mismatch: {documented ^ ids}")
    print(f"{len(ids)} algorithm IDs checked")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--examples", action="store_true", help="run marked Go programs")
    args = parser.parse_args()
    check_links()
    check_ids()
    tasks = check_translations()
    if args.examples:
        run_examples(tasks)
