# Automatic dependency maintenance and releases

Dependabot checks Go modules and Docker references daily and GitHub Actions
weekly. Grouped patch/minor updates can merge automatically after normalization,
the Required CI Gate and all three CodeQL analyses pass. Major updates and changes
outside the dependency file/line allow-list remain ordinary reviewable PRs.

## One-time GitHub configuration

Enable dependency graph, Dependabot alerts, Dependabot security updates and
repository auto-merge. Protect `main` with strict required checks:

- `Required CI Gate`
- `Analyze (go)`
- `Analyze (python)`
- `Analyze (actions)`

Require PRs, disallow force pushes and deletion, and enforce the checks for
administrators too. No review approval count is required for the selected
automatic patch/minor policy. The App has no branch-protection bypass.

For this public repository, an Actions execution policy must explicitly allow
`pull_request_target`. Scope it only to
`.github/workflows/dependency-maintenance.yml`, allow only that event, and restrict
actors to the repository owner, `dependabot[bot]` and the maintenance App
**bot account** (`anwendt-imagebuilder-maintenance[bot]`). GitHub reports App
installation events with that bot actor ID; an App registration ID is not a
substitute for the bot actor in this policy.
The repository policy `Allow trusted Dependabot maintenance` provides this scope.
Other workflows retain GitHub's default event protection.

### Maintenance GitHub App

Create a private GitHub App owned by the repository owner, with webhooks disabled.
Install it **only on `anwendt/imagebuilder`**. Repository permissions:

- Contents: read/write.
- Pull requests: read/write.
- Workflows: read/write (needed for merging GitHub Actions dependency updates).
- Metadata: read (implicit).

The App needs no administration, secrets-management or package-publishing
permission. Releases use their own job-scoped GitHub tokens and OIDC signatures.

Add the App ID as the repository Actions variable `MAINTENANCE_APP_ID` and its
generated PEM private key as the Actions secret `MAINTENANCE_APP_PRIVATE_KEY`.
Do not commit the key or paste it into a PR or chat. For example, from a trusted
local terminal after generating the key in GitHub App settings:

```sh
gh variable set MAINTENANCE_APP_ID --repo anwendt/imagebuilder --body APP_ID
gh secret set MAINTENANCE_APP_PRIVATE_KEY --repo anwendt/imagebuilder < /path/to/app.private-key.pem
gh workflow run refresh-dependabot.yml --repo anwendt/imagebuilder --ref main
```

Until these credentials exist, Dependabot still creates PRs and CI still checks
them; automatic normalization/merging is deliberately inactive. No personal
access token is copied into the repository. App installation tokens expire and
are revoked at the end of their jobs.

## Trust boundaries

`Prepare Dependabot Updates` uses `pull_request_target`, but its write-capable job
never checks out or executes PR code. A separate contents-read-only job runs the
trusted base's normalizer against the PR checkout. No release secrets or App key
are passed to that job. It aligns Go versions/checksums and regenerates NOTICE
using the trusted base Makefile.

The publisher treats the normalization artifact as untrusted data. It validates
the PR author, origin repository, head SHA, file allow-list, Go module identity
and Docker FROM-only changes, then creates a commit with the checked SHA as its
parent. A concurrent branch update fails instead of being force-pushed. Workflow
files and executable source cannot be written through this artifact.

The App's commit triggers fresh PR CI and CodeQL runs. Auto-merge is enabled only
after normalization is already current and the independently checked update is
patch/minor. An enabled auto-merge request never bypasses required checks.

`Refresh Dependabot Branches` updates stale Dependabot branches when main changes
and retriggers preparation for up-to-date branches. It can also be dispatched
manually after the one-time setup.

## Release lifecycle

1. The existing CI runs after a main push and daily on schedule. All 13 image
   roles build/scan in a matrix; failed, skipped or cancelled dependencies make
   the final CI gate fail. SARIF is uploaded only on main.
2. `Automatic Maintenance Release` reacts to successful current-main CI. It
   checks the run provenance, main SHA and all required CodeQL/CI checks. Stale
   runs and PR runs cannot allocate a release.
3. Each new validated main commit gets the next free stable patch version.
   Unchanged source gets a fresh package rebuild only after seven days, or when
   explicitly dispatched with `force_rebuild=true`.
4. An annotated immutable tag and draft release are created. The controller
   explicitly dispatches the existing six release entry points at that tag.
   This avoids relying on push events created by GITHUB_TOKEN, which do not
   start another workflow automatically.
5. Core builds run in parallel. Every core/provider release scans AMD64 and
   ARM64 before signing the immutable image index. The `runtime` build stage is
   not cached, so apt-installed packages are refreshed on every release while
   the native Go build cache remains reusable. The pre-existing HIGH/CRITICAL,
   fix-available vulnerability gate is preserved.
6. Only a complete successful core matrix can package the chart. The final
   controller verifies all 13 index signatures, exact signing identities, both
   platforms, chart/app version and all eight core-image digest pins. Only then
   does it publish the GitHub release. An older retry cannot replace a newer
   published version as Latest.

The classic Cosign v2 signature format remains compatible with Kyverno 1.16.
The controller dispatches each release workflow **at the version tag**, so the
existing `.../workflow.yml@refs/tags/v...` signing identities are preserved.

## Failures and retries

A failed CI does not start a release. A failed image build, vulnerability gate,
signature check or chart check leaves the release draft unpublished. GitHub
Actions' normal workflow failure notifications and job summaries show the cause.
There is no automatic dismissal or scanner suppression.

### Reviewed upstream example keys

The image secret scanner also scans bundled vendor source. Cinc 18.1.0 includes
seven public example/dummy keys, reported at twelve locations in Chef 18.1.0
and Chef Zero 15.0.11. `trivy-secret.yaml` recognizes a specific 64-character
key-material fragment for each known public key. It excludes no paths or scanner
rules: an unknown key in the same file still fails the scan. These are manually
reviewed false positives, not product credentials or vulnerability exceptions.

The sources are Chef's [EC resource documentation example](https://github.com/chef/chef/blob/v18.1.0/lib/chef/resource/openssl_ec_public_key.rb),
[SSL fixtures](https://github.com/chef/chef/tree/v18.1.0/spec/data/ssl),
[client specs](https://github.com/chef/chef/tree/v18.1.0/spec/integration/client),
[server API specs](https://github.com/chef/chef/blob/v18.1.0/spec/unit/server_api_spec.rb),
Chef Zero's [dummy constants](https://github.com/chef/chef-zero/blob/v15.0.11/lib/chef_zero.rb)
and [spec fixtures](https://github.com/chef/chef-zero/tree/v15.0.11/spec/support).
Chef Zero explicitly provides an in-memory service without authentication; these
constants are not private credentials for an authenticated product service.
New vendor key material requires a new review; it is never automatically added.

Salt 3008.6 also embeds a deliberately shortened RSA example in the
[`file.managed` documentation](https://github.com/saltstack/salt/blob/v3008.6/salt/states/file.py)
and its compiled Python docstring. A specific key-material fragment recognizes
that incomplete public example too; the module and its bytecode remain scanned.
CI checks the exception policy with an existing public key plus a newly generated
private key in the same file: exactly the new key must still be detected.

### Resuming a release

After fixing the cause, dispatch `automatic-release.yml` on main. A draft for
the same checked commit is resumed: successful child workflows are retained,
failed child workflows are dispatched again, and existing tags never move.
An annotated controller-created orphan tag can be recovered after an interrupted
draft-creation API request; a manually created tag is never reclaimed.

For new code fixes, major migrations or unavailable upstream fixes, the PR stays
open and requires ordinary engineering work. Live cloud E2E tests remain opt-in;
this automation publishes software and does not upgrade running clusters.
