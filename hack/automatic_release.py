"""Release only a successful, current main commit; resume drafts without moving tags."""
import datetime as dt
import json
import os
from pathlib import Path
import re
import time

from automation_lib import CHECKS, GitHub, REPOSITORY, SHA, TAG, next_patch, successful_checks
from release_artifacts import verify

WORKFLOWS = ["core-images-release.yml", *[n + "-provider-release.yml" for n in ["aws", "azure", "gcp", "openstack", "vsphere"]]]
MARKER = "<!-- imagebuilder-automatic-release sha={} -->"


def run_marker():
    run_id = os.environ.get("GITHUB_RUN_ID")
    if run_id is not None and not run_id.isdecimal():
        raise ValueError("invalid workflow run ID")
    return f"<!-- imagebuilder-automatic-release run={run_id} -->" if run_id else ""


def timestamp(value):
    return dt.datetime.fromisoformat(value.replace("Z", "+00:00"))


def release_due(head, previous_sha, published_at, scheduled, force, now):
    return force or head != previous_sha or (scheduled and now - timestamp(published_at) >= dt.timedelta(days=7))


def checked_main(gh, event, kind):
    head = gh.api("git/ref/heads/main")["object"]["sha"]
    if not SHA.fullmatch(head):
        raise ValueError("invalid main SHA")
    if kind == "workflow_run":
        run = event["workflow_run"]
        if (run["conclusion"] != "success" or run["head_branch"] != "main" or run["head_sha"] != head
                or run["head_repository"]["full_name"] != REPOSITORY or run["path"] != ".github/workflows/ci.yml"
                or run["event"] not in {"push", "schedule", "workflow_dispatch"}):
            return None
    else:
        if os.environ.get("GITHUB_REF") != "refs/heads/main":
            raise ValueError("manual release controller must run on main")
        runs = gh.api("actions/workflows/ci.yml/runs?branch=main&status=success&per_page=100")["workflow_runs"]
        if not any(r["head_sha"] == head and r["event"] in {"push", "schedule", "workflow_dispatch"} for r in runs):
            raise ValueError("current main has no successful CI run")
    # CodeQL is independent of CI; never publish ahead of its checks.
    for attempt in range(30):
        checks = gh.api(f"commits/{head}/check-runs?per_page=100")["check_runs"]
        if successful_checks(checks):
            return head
        if any(c["name"] in CHECKS and c["status"] == "completed" and c["conclusion"] in {"failure", "cancelled", "timed_out"} for c in checks):
            raise ValueError("a required current-main check failed")
        time.sleep(20)
    raise ValueError("required checks did not finish in time")


def plan(gh, head, scheduled, force):
    releases = list(gh.pages("releases"))
    marker = run_marker()
    if marker and any(not r["draft"] and marker in (r["body"] or "") for r in releases):
        return None  # Retrying a job after publication must not allocate another version.
    drafts = [r for r in releases if r["draft"] and MARKER.format(head) in (r["body"] or "")]
    if drafts:
        if len(drafts) != 1:
            raise ValueError("ambiguous automatic release drafts")
        release = drafts[0]
        if not TAG.fullmatch(release["tag_name"]):
            raise ValueError("invalid automatic draft tag")
        # Refuse a moved or unrelated tag even when a draft has the right marker.
        commit = gh.api("commits/" + release["tag_name"])["sha"]
        if commit != head:
            raise ValueError("draft tag no longer matches the verified commit")
        if marker and marker not in release["body"]:
            release = gh.api(f"releases/{release['id']}", "PATCH", {"body": release["body"] + "\n" + marker})
        return release
    published = [r for r in releases if not r["draft"] and not r["prerelease"] and TAG.fullmatch(r["tag_name"])]
    if published:
        latest = max(published, key=lambda r: tuple(map(int, TAG.fullmatch(r["tag_name"]).groups())))
        previous = gh.api("commits/" + latest["tag_name"])["sha"]
        if not release_due(head, previous, latest["published_at"], scheduled, force, dt.datetime.now(dt.timezone.utc)):
            return None
    tags = [t["name"] for t in gh.pages("tags")]
    # A tag may already exist if the API call creating its draft failed. Only
    # reclaim annotated tags created by this controller, never a maintainer tag.
    release_tags = {r["tag_name"] for r in releases}
    for existing in sorted((t for t in tags if TAG.fullmatch(t)),
                           key=lambda t: tuple(map(int, TAG.fullmatch(t).groups())), reverse=True):
        if existing in release_tags:
            continue
        ref = gh.api("git/ref/tags/" + existing)["object"]
        if ref["type"] != "tag":
            continue
        annotation = gh.api("git/tags/" + ref["sha"])
        if (annotation["object"]["sha"] == head and annotation["object"]["type"] == "commit"
                and annotation["message"].strip() == existing + ": verified automatic maintenance release"):
            body = MARKER.format(head) + "\n" + marker + "\n\nRecovered automatic maintenance release from `" + head + "`."
            return gh.api("releases", "POST", {"tag_name": existing, "target_commitish": head,
                                               "name": existing + " — Automated maintenance", "body": body,
                                               "draft": True, "prerelease": False})
    tag = next_patch(tags)
    if gh.api("git/ref/heads/main")["object"]["sha"] != head:
        raise ValueError("main changed before release allocation")
    annotated = gh.api("git/tags", "POST", {"tag": tag, "message": tag + ": verified automatic maintenance release", "object": head, "type": "commit"})
    gh.api("git/refs", "POST", {"ref": "refs/tags/" + tag, "sha": annotated["sha"]})
    body = (MARKER.format(head) + "\n" + marker + f"\n\nMaintenance release from `{head}`.\n\n"
            "Dependency updates and/or refreshed operating-system packages. "
            "Publication is gated on CI, both image architectures, vulnerability scans, "
            "Cosign verification and Helm image-digest consistency.\n")
    return gh.api("releases", "POST", {"tag_name": tag, "target_commitish": head, "name": tag + " — Automated maintenance", "body": body, "draft": True, "prerelease": False})


def matching_runs(gh, workflow, tag, head):
    runs = gh.api(f"actions/workflows/{workflow}/runs?event=workflow_dispatch&branch={tag}&per_page=100")["workflow_runs"]
    return [r for r in runs if r["head_sha"] == head]


def dispatch_and_wait(gh, tag, head):
    pending = {}
    old_ids = {}
    for workflow in WORKFLOWS:
        runs = matching_runs(gh, workflow, tag, head)
        previous = runs[0] if runs else None
        if previous and previous["status"] == "completed" and previous["conclusion"] == "success":
            continue
        if previous and previous["status"] != "completed":
            pending[workflow] = previous["id"]
        else:
            # workflow_dispatch explicitly triggers runs even with GITHUB_TOKEN.
            gh.api(f"actions/workflows/{workflow}/dispatches", "POST", {"ref": tag, "inputs": {"image_tag": tag}})
            pending[workflow] = None
            old_ids[workflow] = {r["id"] for r in runs}
    deadline = time.monotonic() + 150 * 60
    evidence = {}
    while pending and time.monotonic() < deadline:
        for workflow, run_id in list(pending.items()):
            run = (gh.api(f"actions/runs/{run_id}") if run_id else
                   next((r for r in matching_runs(gh, workflow, tag, head)
                         if r["id"] not in old_ids[workflow]), None))
            if run is None:
                continue
            pending[workflow] = run["id"]
            if run["head_sha"] != head or run["head_branch"] != tag:
                raise ValueError("release workflow provenance mismatch")
            if run["status"] == "completed":
                if run["conclusion"] != "success":
                    raise ValueError(f"Release remains a draft: {run['html_url']} finished {run['conclusion']}")
                evidence[workflow] = {"id": run["id"], "url": run["html_url"], "sha": head}
                del pending[workflow]
        if pending:
            print("Waiting for: " + ", ".join(pending), flush=True)
            time.sleep(30)
    if pending:
        raise TimeoutError("Release workflows timed out; draft retained for retry")
    return evidence


def main():
    gh = GitHub()
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
    kind = os.environ["GITHUB_EVENT_NAME"]
    head = checked_main(gh, event, kind)
    if head is None:
        print("Skipping stale or untrusted CI run")
        return
    from automation_lib import command
    if command(["git", "rev-parse", "HEAD"]) != head:
        raise ValueError("trusted checkout no longer matches the checked main commit")
    scheduled = kind == "workflow_run" and event["workflow_run"]["event"] == "schedule"
    force = kind == "workflow_dispatch" and str(event.get("inputs", {}).get("force_rebuild", "false")).lower() == "true"
    release = plan(gh, head, scheduled, force)
    if release is None:
        print("This commit is already released; weekly rebuild is not due")
        return
    tag = release["tag_name"]
    runs = dispatch_and_wait(gh, tag, head)
    directory = Path(os.environ["RUNNER_TEMP"]) / "release-verification"
    verified = verify(tag, directory)
    verified.update({"sha": head, "workflows": runs})
    (directory / "verification.json").write_text(json.dumps(verified, indent=2) + "\n")
    # Prevent a newer successful release being replaced as Latest by an older retry.
    published = [r["tag_name"] for r in gh.pages("releases") if not r["draft"] and not r["prerelease"] and TAG.fullmatch(r["tag_name"])]
    key = lambda t: tuple(map(int, TAG.fullmatch(t).groups()))
    make_latest = "true" if not published or key(tag) >= max(map(key, published)) else "false"
    result = gh.api(f"releases/{release['id']}", "PATCH", {"draft": False, "make_latest": make_latest})
    print(result["html_url"])
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as output:
        output.write(f"Published [{tag}]({result['html_url']}) from `{head}`. All 13 image signatures and both platforms verified; all eight Helm digests match.\n")


if __name__ == "__main__":
    main()
