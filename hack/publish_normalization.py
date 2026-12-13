"""Write generated dependency data atomically, without executing any PR content."""
import argparse
import base64
import json
import os
from pathlib import Path
import re

from automation_lib import GitHub, SHA, trusted_dependabot
from normalize_dependencies import GENERATED, GO_FROM, GO_VERSION, version


def validate_files(files, originals):
    if len(files) > 15 or sum(len(s.encode()) for s in files.values()) > 2_000_000:
        raise ValueError("oversized normalization data")
    for path, content in files.items():
        if not isinstance(content, str) or "\0" in content:
            raise ValueError("invalid file content")
        docker = path in {"Dockerfile", "Dockerfile.builder", "Dockerfile.uploader", "Dockerfile.provisioner",
                          "Dockerfile.provider-aws", "Dockerfile.provider-azure", "Dockerfile.provider-gcp",
                          "Dockerfile.provider-openstack", "Dockerfile.provider-vsphere", "templates/provider/Dockerfile"}
        if path not in GENERATED and not docker:
            raise ValueError("path outside normalization allow-list: " + path)
        original = originals[path]
        if docker:
            if len(GO_FROM.findall(original)) != 1 or len(GO_FROM.findall(content)) != 1:
                raise ValueError("unexpected Go image reference")
            if GO_FROM.sub("GO_FROM", original) != GO_FROM.sub("GO_FROM", content):
                raise ValueError("normalization may only change the Go FROM reference")
            if version(GO_FROM.search(content)[2]) < version(GO_FROM.search(original)[2]):
                raise ValueError("normalization cannot downgrade Go")
        if path.endswith("go.mod"):
            before = re.search(r"(?m)^module (.+)$", original).group(1)
            after = re.search(r"(?m)^module (.+)$", content).group(1)
            if before != after:
                raise ValueError("module identity cannot change")
            if version(GO_VERSION.search(content)[1]) < version(GO_VERSION.search(original)[1]):
                raise ValueError("normalization cannot downgrade the Go directive")
            special = lambda s: [line for line in s.splitlines() if line.startswith(('replace ', 'exclude ', 'toolchain '))]
            if special(content) != special(original):
                raise ValueError("normalization cannot alter replacement or toolchain directives")
        if path == "NOTICE" and not content.startswith("VM Image Builder — Third-Party Software Notices\n"):
            raise ValueError("invalid NOTICE header")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("payload", type=Path)
    a = p.parse_args()
    if a.payload.stat().st_size > 2_100_000:
        raise ValueError("oversized artifact")
    data = json.loads(a.payload.read_text())
    if data["number"] != int(os.environ["PR_NUMBER"]) or not SHA.fullmatch(data["sha"]):
        raise ValueError("artifact identity mismatch")
    gh = GitHub()
    pr = gh.api(f"pulls/{data['number']}")
    if not trusted_dependabot(pr) or pr["head"]["sha"] != data["sha"]:
        raise ValueError("PR identity or head changed")
    # Reject paths BEFORE using them in API requests, including traversal and workflows.
    placeholders = {p: s for p, s in data["files"].items()}
    allowed = GENERATED | {"Dockerfile", "Dockerfile.builder", "Dockerfile.uploader", "Dockerfile.provisioner",
                           "Dockerfile.provider-aws", "Dockerfile.provider-azure", "Dockerfile.provider-gcp",
                           "Dockerfile.provider-openstack", "Dockerfile.provider-vsphere", "templates/provider/Dockerfile"}
    if set(placeholders) - allowed:
        raise ValueError("unexpected normalization path")
    originals = {}
    for path in placeholders:
        blob = gh.api(f"contents/{path}?ref={data['sha']}")
        originals[path] = base64.b64decode(blob["content"]).decode()
    validate_files(placeholders, originals)
    changed = {p: s for p, s in placeholders.items() if s != originals[p]}
    if changed:
        commit = gh.api(f"git/commits/{data['sha']}")
        tree = gh.api("git/trees", "POST", {"base_tree": commit["tree"]["sha"], "tree": [
            {"path": p, "mode": "100644", "type": "blob", "content": s} for p, s in changed.items()]})
        new = gh.api("git/commits", "POST", {"message": "chore(deps): synchronize Go toolchains and license notices",
                                              "tree": tree["sha"], "parents": [data["sha"]]})
        gh.api("git/refs/heads/" + pr["head"]["ref"], "PATCH", {"sha": new["sha"], "force": False})
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        output.write("changed=" + str(bool(changed)).lower() + "\n")


if __name__ == "__main__":
    main()
