#!/usr/bin/env python3
"""Build a minimal platform wheel for eegdb-codec using only the stdlib."""

from __future__ import annotations

import base64
import csv
import hashlib
import io
import os
import sys
import sysconfig
import zipfile
from pathlib import Path

NAME = "eegdb-codec"
DIST = "eegdb_codec"
VERSION = "0.1.0"


def main() -> int:
    if len(sys.argv) != 3:
        print("usage: build-codec-wheel.py PY_ROOT WHEELHOUSE", file=sys.stderr)
        return 2
    py_root = Path(sys.argv[1]).resolve()
    wheelhouse = Path(sys.argv[2]).resolve()
    pkg_dir = py_root / "eegdb_codec"
    if not pkg_dir.is_dir():
        print(f"package directory not found: {pkg_dir}", file=sys.stderr)
        return 1

    platform_tag = sysconfig.get_platform().replace("-", "_").replace(".", "_")
    wheel_name = f"{DIST}-{VERSION}-py3-none-{platform_tag}.whl"
    wheel_path = wheelhouse / wheel_name
    dist_info = f"{DIST}-{VERSION}.dist-info"
    license_names = ["LICENSE", "NOTICE", "WAVPACK-LICENSE"]

    wheelhouse.mkdir(parents=True, exist_ok=True)
    records: list[tuple[str, str, str]] = []

    with zipfile.ZipFile(wheel_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for path in sorted(pkg_dir.iterdir()):
            if path.name == "__pycache__" or path.suffix == ".pyc":
                continue
            if path.is_file() and (path.suffix in {".py", ".so", ".dylib", ".dll"}):
                arcname = f"eegdb_codec/{path.name}"
                write_file(zf, path, arcname, records)

        write_text(
            zf,
            f"{dist_info}/METADATA",
            "\n".join(
                [
                    "Metadata-Version: 2.4",
                    f"Name: {NAME}",
                    f"Version: {VERSION}",
                    "Summary: Native read codec for EEGDB compressed TCP batches",
                    "Requires-Python: >=3.9",
                    "Requires-Dist: numpy>=1.23",
                    "License-Expression: Apache-2.0",
                    *[f"License-File: {name}" for name in license_names],
                    "",
                ]
            ),
            records,
        )
        for name in license_names:
            license_path = py_root / name
            if not license_path.is_file():
                raise FileNotFoundError(f"license file not found: {license_path}")
            write_file(zf, license_path, f"{dist_info}/licenses/{name}", records)
        write_text(
            zf,
            f"{dist_info}/WHEEL",
            "\n".join(
                [
                    "Wheel-Version: 1.0",
                    "Generator: eegdb-codec stdlib builder",
                    "Root-Is-Purelib: false",
                    f"Tag: py3-none-{platform_tag}",
                    "",
                ]
            ),
            records,
        )
        write_text(zf, f"{dist_info}/top_level.txt", "eegdb_codec\n", records)
        record_name = f"{dist_info}/RECORD"
        records.append((record_name, "", ""))
        zf.writestr(record_name, render_record(records))

    print(wheel_path)
    return 0


def write_file(zf: zipfile.ZipFile, path: Path, arcname: str, records: list[tuple[str, str, str]]) -> None:
    data = path.read_bytes()
    zf.writestr(arcname, data)
    records.append((arcname, digest(data), str(len(data))))


def write_text(
    zf: zipfile.ZipFile,
    arcname: str,
    text: str,
    records: list[tuple[str, str, str]],
) -> None:
    data = text.encode("utf-8")
    zf.writestr(arcname, data)
    records.append((arcname, digest(data), str(len(data))))


def digest(data: bytes) -> str:
    h = hashlib.sha256(data).digest()
    encoded = base64.urlsafe_b64encode(h).decode("ascii").rstrip("=")
    return f"sha256={encoded}"


def render_record(records: list[tuple[str, str, str]]) -> str:
    out = io.StringIO()
    writer = csv.writer(out, lineterminator="\n")
    writer.writerows(records)
    return out.getvalue()


if __name__ == "__main__":
    raise SystemExit(main())
