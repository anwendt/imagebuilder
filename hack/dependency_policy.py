"""Constrain automated merges to dependency data, image references and action pins."""
import re

from normalize_dependencies import GENERATED

DOCKERFILES = {"Dockerfile", "Dockerfile.builder", "Dockerfile.uploader", "Dockerfile.provisioner",
               "Dockerfile.provider-aws", "Dockerfile.provider-azure", "Dockerfile.provider-gcp",
               "Dockerfile.provider-openstack", "Dockerfile.provider-vsphere", "templates/provider/Dockerfile"}


def dependency_changes_only(files):
    for f in files:
        path = f["filename"]
        if f["status"] != "modified":
            return False
        if path in GENERATED:
            continue
        patch = f.get("patch", "")
        if not patch:
            return False
        removed = [s[1:] for s in patch.splitlines() if s.startswith("-") and not s.startswith("---")]
        added = [s[1:] for s in patch.splitlines() if s.startswith("+") and not s.startswith("+++")]
        if len(removed) != len(added) or not added:
            return False
        for old, new in zip(removed, added):
            if path in DOCKERFILES:
                a, b = old.split(), new.split()
                if not a or not b or a[0] != "FROM" or b[0] != "FROM":
                    return False
                i = 2 if a[1].startswith("--platform=") else 1
                if len(b) <= i:
                    return False
                if a[:i] != b[:i] or a[i + 1:] != b[i + 1:]:
                    return False
                if not re.fullmatch(r"[A-Za-z0-9./:_@-]+", b[i]):
                    return False
                if a[i].split("@", 1)[0].rsplit(":", 1)[0] != b[i].split("@", 1)[0].rsplit(":", 1)[0]:
                    return False
            elif re.fullmatch(r"\.github/workflows/[A-Za-z0-9_-]+\.yml", path):
                pattern = r"(\s*(?:- )?uses: [A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@)[0-9a-f]{40}(?:\s*#.*)?"
                a, b = re.fullmatch(pattern, old), re.fullmatch(pattern, new)
                if not a or not b or a[1] != b[1]:
                    return False
            else:
                return False
    return bool(files)
