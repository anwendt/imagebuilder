"""Small, dependency-free helpers shared by trusted automation entry points."""
import json
import os
import re
import subprocess

REPOSITORY = "anwendt/imagebuilder"
SHA = re.compile(r"[0-9a-f]{40}")
TAG = re.compile(r"v(\d+)\.(\d+)\.(\d+)")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
CHECKS = {"Required CI Gate", "Analyze (go)", "Analyze (python)", "Analyze (actions)"}


def command(args, **kwargs):
    result = subprocess.run(args, text=True, capture_output=True, check=True, **kwargs)
    return result.stdout.strip()


class GitHub:
    def __init__(self):
        if os.environ.get("GITHUB_REPOSITORY", REPOSITORY) != REPOSITORY:
            raise ValueError("automation is restricted to " + REPOSITORY)

    def api(self, path, method="GET", data=None):
        args = ["gh", "api", "--method", method, f"repos/{REPOSITORY}/{path}"]
        if data is not None:
            args += ["--input", "-"]
        output = command(args, input=json.dumps(data) if data is not None else None)
        return json.loads(output) if output else None

    def pages(self, path):
        for page in range(1, 101):
            sep = "&" if "?" in path else "?"
            data = self.api(f"{path}{sep}per_page=100&page={page}")
            if not isinstance(data, list):
                raise ValueError("expected a paginated list")
            yield from data
            if len(data) < 100:
                return
        raise ValueError("pagination limit reached; refusing an incomplete read")


def trusted_dependabot(pr):
    return (pr["user"]["login"] == "dependabot[bot]"
            and pr["head"]["repo"] is not None
            and pr["head"]["repo"]["full_name"] == REPOSITORY
            and pr["base"]["ref"] == "main"
            and pr["head"]["ref"].startswith("dependabot/")
            and pr["state"] == "open" and not pr.get("draft", False))


def next_patch(tags):
    versions = [tuple(map(int, m.groups())) for t in tags if (m := TAG.fullmatch(t))]
    if not versions:
        raise ValueError("no stable version tag exists")
    major, minor, patch = max(versions)
    return f"v{major}.{minor}.{patch + 1}"


def successful_checks(checks):
    # GitHub returns newest check runs first. An old success must not hide a
    # newer failed, cancelled or pending attempt with the same name.
    latest = {}
    for check in checks:
        if check.get("app", {}).get("id") == 15368:
            latest.setdefault(check["name"], check)
    return all(name in latest and latest[name]["status"] == "completed"
               and latest[name]["conclusion"] == "success" for name in CHECKS)
