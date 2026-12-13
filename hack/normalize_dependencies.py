"""Normalize dependency data in an unprivileged checkout; never needs a write token."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import urllib.request

GO_FROM = re.compile(r"(?m)^(FROM (?:--platform=\$BUILDPLATFORM )?golang:)(\d+\.\d+\.\d+)(-alpine@sha256:[0-9a-f]{64})( AS \w+)$")
GO_VERSION = re.compile(r"(?m)^go (\d+\.\d+(?:\.\d+)?)$")
MODULES = ["go.mod", "templates/provider/go.mod"]
GENERATED = {"go.mod", "go.sum", "templates/provider/go.mod", "templates/provider/go.sum", "NOTICE"}


def go_files(root):
    return sorted([*root.glob("Dockerfile*"), root / "templates/provider/Dockerfile"])


def version(v):
    numbers = tuple(map(int, v.split(".")))
    return numbers + (0,) * (3 - len(numbers))


def check(root):
    versions = [GO_VERSION.search((root / p).read_text()).group(1) for p in MODULES]
    versions += [m.group(2) for p in go_files(root) for m in GO_FROM.finditer(p.read_text())]
    if len(versions) != 12 or len(set(versions)) != 1:
        raise ValueError(f"Go toolchain references must agree: {versions}")


def run(args, root, env):
    subprocess.run(args, cwd=root, env=env, check=True)


def normalize(root, makefile):
    versions = [GO_VERSION.search((root / p).read_text()).group(1) for p in MODULES]
    versions += [m.group(2) for p in go_files(root) for m in GO_FROM.finditer(p.read_text())]
    minor = max(map(version, versions))[:2]
    with urllib.request.urlopen("https://go.dev/dl/?mode=json&include=all", timeout=30) as response:
        releases = json.load(response)
    eligible = [r["version"][2:] for r in releases if r["stable"]
                and re.fullmatch(r"go\d+\.\d+\.\d+", r["version"])
                and version(r["version"][2:])[:2] == minor]
    if not eligible:
        raise ValueError("no stable official Go patch for the requested minor")
    target = max(eligible, key=version)
    result = subprocess.check_output(["docker", "buildx", "imagetools", "inspect", f"golang:{target}-alpine"], text=True)
    digest = re.search(r"(?m)^Digest:\s+(sha256:[0-9a-f]{64})$", result).group(1)
    for p in go_files(root):
        original = p.read_text()
        updated = GO_FROM.sub(lambda m: m[1] + target + "-alpine@" + digest + m[4], original)
        if original != updated:
            p.write_text(updated)
    env = dict(os.environ, GOTOOLCHAIN="go" + target)
    for directory in [root, root / "templates/provider"]:
        run(["go", "mod", "edit", "-go=" + target], directory, env)
        run(["go", "mod", "tidy"], directory, env)
    # Use the Makefile from the trusted base checkout, not PR-supplied commands.
    run(["make", "-f", str(makefile), "license-report"], root, env)
    check(root)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--root", type=Path, default=Path.cwd())
    p.add_argument("--makefile", type=Path)
    p.add_argument("--output", type=Path)
    p.add_argument("--check", action="store_true")
    a = p.parse_args()
    root = a.root.resolve()
    if a.check:
        check(root)
        return
    if not a.makefile or not a.output:
        p.error("normalization requires --makefile and --output")
    normalize(root, a.makefile.resolve())
    changed = subprocess.check_output(["git", "diff", "--name-only"], cwd=root, text=True).splitlines()
    allowed = GENERATED | {str(p.relative_to(root)) for p in go_files(root)}
    if set(changed) - allowed:
        raise ValueError("normalization changed unexpected paths")
    payload = {"sha": os.environ["PR_SHA"], "number": int(os.environ["PR_NUMBER"]),
               "files": {p: (root / p).read_text() for p in changed}}
    a.output.write_text(json.dumps(payload))


if __name__ == "__main__":
    main()
