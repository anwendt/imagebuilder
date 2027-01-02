#!/usr/bin/env python3
"""Keep every vulnerability and policy field; omit duplicated explanatory text.

Adapted from the existing Ubuntu evidence workflow for the 900 KiB outbox bound.
Full package inventory remains in the SBOM. No findings or severities are filtered.
"""
import json
from pathlib import Path
import sys

report_path = Path(sys.argv[1])
keep = {"VulnerabilityID", "PkgID", "PkgName", "InstalledVersion", "FixedVersion",
        "Status", "Severity", "SeveritySource", "PrimaryURL", "PublishedDate", "LastModifiedDate"}
report = json.loads(report_path.read_text())
for result in report.get("Results") or []:
    result["Vulnerabilities"] = [
        {key: value for key, value in vulnerability.items() if key in keep}
        for vulnerability in result.get("Vulnerabilities") or []
    ]
report_path.write_text(json.dumps(report, separators=(",", ":")))
