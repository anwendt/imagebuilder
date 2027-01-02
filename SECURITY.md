# Security policy

## Reporting a vulnerability

Use [GitHub private vulnerability reporting](https://github.com/anwendt/imagebuilder/security/advisories/new)
to report suspected vulnerabilities privately. Include the affected version,
configuration, prerequisites, impact and a minimal reproduction using synthetic
data. Do not include production credentials, private keys or customer images.

Avoid public issues containing an unpatched exploit or sensitive data. Maintainers
can coordinate a fix, regression tests and disclosure through the private report.

## Security boundaries

VMImage authors may deliberately execute provisioning code in a guest. This must
not let a guest script or downloaded source execute commands in the operator or
builder process, read unrelated credentials, or bypass source destination policy.
Provider and provisioner container images are executable trusted components;
installing them requires appropriate RBAC and supply-chain policy.

See the [threat model](docs/architecture/THREAT-MODEL.md),
[security guide](docs/security/security.md) and
[OWASP implementation review](docs/security/owasp-review.md).

## Versions

Use the latest published release and review its security fixes. This project does
not currently declare long-term support branches or automatic backports to older
versions. A passing CI scan is not evidence that a deployment is vulnerability-free.
