#!/usr/bin/env python3
"""Audit balanced PCM estimates on every EDF/BDF below a directory."""
from __future__ import annotations

import argparse
import csv
import json
import math
import os
import re
import subprocess
import tempfile
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from benchmark import ROOT, capture, sha256


class Errors:
    def __init__(self):
        self.absolute = self.actual = self.signed = 0
        self.relative = []

    def add(self, candidate):
        actual = candidate["Actual"]
        error = candidate["Estimated"] - actual
        self.absolute += abs(error)
        self.actual += actual
        self.signed += error
        self.relative.append(abs(error) / actual)

    def report(self):
        n = len(self.relative)
        return dict(count=n, wape_pct=100 * self.absolute / self.actual,
                    bias_pct=100 * self.signed / self.actual,
                    p95_pct=100 * sorted(self.relative)[math.ceil(.95 * n) - 1])


class Decisions:
    def __init__(self):
        self.errors = Errors()
        self.top1 = self.top2 = self.selected_hit = 0
        self.best = self.selected = self.first = 0
        self.extra = self.no_gain = self.plan = self.competition = 0

    def add(self, row):
        ranked = sorted(row["Candidates"], key=lambda c: c["Estimated"])
        self.errors.add(ranked[0])
        best = min(c["Actual"] for c in ranked)
        selected = next(c["Actual"] for c in ranked if c["Family"] == row["Selected"])
        self.best += best
        self.selected += selected
        self.first += ranked[0]["Actual"]
        self.top1 += ranked[0]["Actual"] == best
        self.top2 += any(c["Actual"] == best for c in ranked[:2])
        self.selected_hit += selected == best
        self.plan += row["PlanNS"]
        self.competition += row["CompetitionNS"]
        # Count extra attempts that do not beat the smallest payload seen so far.
        previous = math.inf
        for c in sorted((c for c in ranked if c["Attempt"]), key=lambda c: c["Attempt"]):
            self.extra += c["Attempt"] > 1
            self.no_gain += c["Actual"] >= previous
            previous = min(previous, c["Actual"])

    def report(self):
        result = self.errors.report()
        n = result["count"]
        return dict(**result, top1_pct=100 * self.top1 / n, top2_pct=100 * self.top2 / n,
                    selected_hit_pct=100 * self.selected_hit / n,
                    first_loss_pct=100 * (self.first - self.best) / self.best,
                    selected_loss_pct=100 * (self.selected - self.best) / self.best,
                    best_bytes=self.best, selected_bytes=self.selected,
                    extra_attempts=self.extra, no_gain=self.no_gain,
                    plan_time_pct=100 * self.plan / max(1, self.plan + self.competition))


def save(path, rows):
    with path.open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)


def summarize(output, files):
    groups = defaultdict(Decisions)
    families = defaultdict(Errors)
    trials, no_gain, selected, excess = Counter(), Counter(), Counter(), Counter()
    for item in files:
        with (output / item["detail"]).open() as stream:
            for line in stream:
                row = json.loads(line)
                for key in ("all", "dataset/" + item["dataset"], "file/" + item["name"],
                            "folder/" + str(Path(item["name"]).parent),
                            "seconds/" + str(row["Seconds"]), "split/" + item["split"]):
                    groups[key].add(row)
                best = min(c["Actual"] for c in row["Candidates"])
                previous = math.inf
                for c in sorted(row["Candidates"], key=lambda c: c["Attempt"]):
                    family = c["Family"]
                    families[family].add(c)
                    if family == row["Selected"]:
                        selected[family] += 1
                        excess[family] += c["Actual"] - best
                    if c["Attempt"]:
                        trials[family] += c["Attempt"] > 1
                        no_gain[family] += c["Actual"] >= previous
                        previous = min(previous, c["Actual"])
    save(output / "summary.csv", [dict(group=k, **v.report()) for k, v in sorted(groups.items())])
    save(output / "families.csv", [
        dict(family=k, **v.report(), selected=selected[k], excess_bytes=excess[k],
             extra_attempts=trials[k], no_gain=no_gain[k])
        for k, v in sorted(families.items())])
    print(json.dumps(groups["all"].report(), indent=2))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--edf-dir", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--validation", help="regex matching held-out relative paths")
    parser.add_argument("--jobs", type=int, default=1)
    args = parser.parse_args()
    root = args.edf_dir.resolve()
    paths = sorted(p for p in root.rglob("*") if p.is_file() and p.suffix.lower() in (".edf", ".bdf"))
    if not paths or args.jobs < 1:
        parser.error("supply EDF/BDF files and a positive job count")
    output = args.output.resolve()
    files = []
    for i, p in enumerate(paths):
        name = p.relative_to(root).as_posix()
        split = "all"
        if args.validation:
            split = "validation" if re.search(args.validation, name) else "calibration"
        files.append(dict(name=name, dataset=name.split("/")[0] if "/" in name else root.name,
                          sha256=sha256(p), split=split, detail=f"{i:04d}.jsonl"))
    if args.validation and len({f["split"] for f in files}) != 2:
        parser.error("validation regex must match some but not all inputs")
    output.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "accuracy"
        subprocess.run(["go", "test", "-c", "-o", binary, "./test/bench"], cwd=ROOT, check=True)
        flags = ["-test.run=^$", "-test.bench=^BenchmarkEstimateAccuracy$", "-test.benchtime=1x", "-test.cpu=1"]
        metadata = dict(files=files, commit=capture("git", "rev-parse", "HEAD"),
                        dirty=bool(capture("git", "status", "--porcelain")),
                        go=capture("go", "version"), flags=flags, jobs=args.jobs)
        (output / "metadata.json").write_text(json.dumps(metadata, indent=2))

        def run(item):
            detail = output / item["detail"]
            env = dict(os.environ, GOMAXPROCS="1", EEGDB_BENCH_INPUT=str(root / item["name"]),
                       EEGDB_ESTIMATE_JSONL=str(detail))
            with detail.with_suffix(".log").open("w") as log:
                subprocess.run([binary, *flags], env=env, cwd=ROOT, stdout=log,
                               stderr=subprocess.STDOUT, check=True)

        with ThreadPoolExecutor(args.jobs) as pool:
            list(pool.map(run, files))
    summarize(output, files)


if __name__ == "__main__":
    main()
