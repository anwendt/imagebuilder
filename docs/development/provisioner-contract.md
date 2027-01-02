# Current init-container provisioner contract

The architecture is recorded in [ADR-003](../adr/ADR-003-provisioners-as-init-containers.md).
The current wire types are
[`ProvisionerInput` and `ProvisionerOutput`](../../pkg/provisioner/interface.go).
Use those Go JSON tags when implementing an external provisioner; ADR-003's
older nested JSON example is not the implemented schema.

Restartable init containers start before the builder and wait for their own
`/workspace/provisioners/step-N/config.json`. The builder writes it only when
that step may execute, then waits for `status.json`. This preserves sequential
execution despite containers already running.

Example input for an SSH step (field names are case-sensitive):

```json
{
  "vmAddress": "192.0.2.10",
  "vmUser": "imagebuilder",
  "protocol": "ssh",
  "sshPort": 22,
  "sshKeyPath": "/workspace/guest/id_ed25519",
  "os": "linux",
  "step": 0,
  "userConfig": {
    "type": "custom",
    "args": ["--profile", "baseline"]
  }
}
```

The key path is an example: read the actual path supplied by the builder rather
than hard-coding it. The SSH port and credential paths likewise come from the
input. Windows/WinRM input can additionally contain `vmPasswordPath`,
`winRMHTTPS` and `winRMInsecureSkipVerify`. `os` is a string, not an object, and
`userConfig` is the VMImage provisioner specification.

Success output:

```json
{"success": true, "message": "provisioning completed"}
```

Failure output:

```json
{"success": false, "error": "ProvisioningFailed", "message": "step failed"}
```

There is no `artifacts` field in `ProvisionerOutput`; do not rely on the older
ADR example advertising one. Write status only after completing the step. The
container must remain alive after writing status or be idempotent if restarted;
Kubernetes terminates the restartable init containers when the main container
exits. Never put credential values into status messages.
