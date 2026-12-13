"""Validate complete release artifacts, signatures and chart digest pins."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import tarfile

from automation_lib import DIGEST, TAG, command

ROOT = Path(__file__).resolve().parent.parent


def inventory():
    return json.loads((ROOT / "hack/images.json").read_text())


def digest_set(directory):
    expected = {i["name"] for i in inventory() if i["group"] == "core"}
    result = {}
    for path in directory.glob("*.json"):
        value = json.loads(path.read_text())
        if value["name"] in result or not DIGEST.fullmatch(value["digest"]):
            raise ValueError("duplicate or invalid image digest")
        result[value["name"]] = value["digest"]
    if set(result) != expected:
        raise ValueError("release digest set is incomplete or contains unexpected images")
    return result


def export_digests(directory):
    result = digest_set(directory)
    spec = importlib.util.spec_from_file_location("chart_digests", ROOT / "hack/update-release-chart-digests.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    with open(os.environ["GITHUB_ENV"], "a") as output:
        for repository, key in module.DIGEST_ENV_BY_REPOSITORY.items():
            output.write(key + "=" + result[repository.removeprefix("ghcr.io/anwendt/imagebuilder-")] + "\n")


def image_index(name, tag):
    repo = "ghcr.io/anwendt/imagebuilder-" + name
    description = command(["docker", "buildx", "imagetools", "inspect", repo + ":" + tag])
    digest = re.search(r"(?m)^Digest:\s+(sha256:[0-9a-f]{64})$", description).group(1)
    # Inspect the immutable digest, not a second potentially changed tag lookup.
    raw = json.loads(command(["docker", "buildx", "imagetools", "inspect", "--raw", repo + "@" + digest]))
    platforms = {m.get("platform", {}).get("os", "") + "/" + m.get("platform", {}).get("architecture", "")
                 for m in raw.get("manifests", []) if m.get("platform", {}).get("os") == "linux"}
    if platforms != {"linux/amd64", "linux/arm64"}:
        raise ValueError(f"incorrect platforms for {name}: {platforms}")
    workflow = name.removeprefix("provider-") + "-provider-release.yml" if name.startswith("provider-") else "core-images-release.yml"
    identity = f"https://github.com/anwendt/imagebuilder/.github/workflows/{workflow}@refs/tags/{tag}"
    signatures = json.loads(command(["cosign", "verify", "--certificate-identity", identity,
                                    "--certificate-oidc-issuer", "https://token.actions.githubusercontent.com", repo + "@" + digest]))
    if not signatures or any(s["critical"]["image"]["docker-manifest-digest"] != digest for s in signatures):
        raise ValueError("missing or incorrect signature: " + name)
    return {"ref": repo + ":" + tag, "digest": digest, "identity": identity,
            "platforms": sorted(platforms), "signatures": len(signatures)}


def validate_chart(package, tag, images):
    with tarfile.open(package) as archive:
        metadata = archive.extractfile("imagebuilder/Chart.yaml").read().decode()
        values = archive.extractfile("imagebuilder/values.yaml").read().decode().splitlines()
    fields = {k: v.strip().strip("\"'") for k, v in (s.split(":", 1) for s in metadata.splitlines()
                                                      if s.startswith(("version:", "appVersion:")))}
    if fields != {"version": tag[1:], "appVersion": tag}:
        raise ValueError("chart version does not match the release")
    pins = {}
    for name, image in images.items():
        if name.startswith("provider-"):
            continue
        repository = image["ref"].rsplit(":", 1)[0]
        locations = [i for i, line in enumerate(values) if line.strip() == "repository: " + repository]
        if len(locations) != 1:
            raise ValueError("missing/duplicate chart repository: " + name)
        following = [line.strip() for line in values[locations[0] + 1:locations[0] + 4]]
        if f'tag: "{tag}"' not in following or f'digest: "{image["digest"]}"' not in following:
            raise ValueError("chart image pin mismatch: " + name)
        pins[name] = image["digest"]
    if len(pins) != 8:
        raise ValueError("incomplete chart pins")
    return {"metadata": fields, "pins": pins, "sha256": hashlib.sha256(package.read_bytes()).hexdigest()}


def verify(tag, directory):
    if not TAG.fullmatch(tag):
        raise ValueError("stable release tag required")
    directory.mkdir(parents=True, exist_ok=True)
    images = {}
    for image in inventory():
        images[image["name"]] = image_index(image["name"], tag)
        print("Verified " + image["name"], flush=True)
    command(["helm", "pull", "oci://ghcr.io/anwendt/charts/imagebuilder", "--version", tag[1:], "--destination", str(directory)])
    chart = validate_chart(directory / f"imagebuilder-{tag[1:]}.tgz", tag, images)
    evidence = {"tag": tag, "images": images, "chart": chart}
    (directory / "verification.json").write_text(json.dumps(evidence, indent=2) + "\n")
    return evidence


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("operation", choices=["export-digests", "verify"])
    parser.add_argument("--directory", type=Path, required=True)
    parser.add_argument("--tag")
    args = parser.parse_args()
    if args.operation == "export-digests":
        export_digests(args.directory)
    else:
        verify(args.tag, args.directory)
