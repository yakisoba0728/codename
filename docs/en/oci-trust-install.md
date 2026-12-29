# Register the OCI approval public key

Use this procedure on the installation host after the first administrator has finished registration. The installer checks the running installation record and delegates to the installed `codename-server install oci-trust` command. No CI private key, administrator password or management session is needed.

1. Receive the public `trust.json` from the [CI signing job](oci-approval.md). Independently verify the CI signing identity, the SHA-256 of the entire file including its trailing newline (`trustFileSha256`), and the fingerprint of the 32-byte public key (`publicKeySha256`).
2. Verify the organization, registry ID, repository and current generation against `codename first-run status -o json` or `codename registry show`. The local install command does not query the registry or database.
3. Keep the input outside `/etc/codename`. Use a root-owned `0600` regular file without links. Put the trusted installer at `/root/install.py`. Avoid concurrent installation, upgrades, removal and rollout changes.

```bash
trust_dir=$(sudo mktemp -d /root/codename-oci.XXXXXXXX) || exit 1
sudo install -o root -g root -m 0600 -- ./trust.json "$trust_dir/trust.json" || exit 1
read -r -p 'Independently verified trustFileSha256 (64 lowercase hex digits) ' trust_sha
review_key() {
  sudo /usr/bin/python3 -I /root/install.py trust \
    --trust-file "$trust_dir/trust.json" --sha256 "$trust_sha" "$@"
}
review_key
```

Check the installation UUID, organization, registry, generation and public key fingerprint in the plan. `dry-run` means the new binding can be added. `unchanged` means the same binding is on disk. A conflicting key for the same binding is refused.

Pause image submissions. To publish and load the reviewed key, run the following and type `trust` only after comparing every value.

```bash
review_key --apply --restart
```

The installer rechecks the plan under the installation lock, writes the binding and reads it back. With `--restart` it restarts and checks the worker, then the API, and checks local administrator setup readiness. Omit `--restart` to defer service restarts to a maintenance window. A repeat with `--restart` still restarts both services, including when the files were already installed.

If publication or readback fails, do not restart the services. Check the protected files and available storage, address the error and rerun with the same verified inputs. If a restart was interrupted, keep submissions paused, check the relevant unit and journal, and repeat the reviewed restart. Return to [deployment](quickstart.md#deploy-and-verify-v1) only after the services are healthy. Approval verification takes place during artifact submission.

## Individual commands

For an installation managed directly with the server binary, use the installation UUID recorded during installation. Use the same trusted input path and independently verified hash. Add `--apply` only after reviewing the output.

```bash
read -r -p 'Original installation UUID ' installation_id
server_key() {
  sudo /usr/local/bin/codename-server install oci-trust \
    --installation "$installation_id" --trust-file "$trust_dir/trust.json" \
    --sha256 "$trust_sha" "$@"
}
server_key
```

After review, run `server_key --apply && server_key` and require `unchanged` before proceeding. If the binding is new or a prior restart was interrupted, pause submissions and use the following sequence.

```bash
sudo systemctl restart codename-server@worker.service &&
  sudo systemctl is-active codename-server@worker.service &&
  sudo systemctl restart codename-server@api.service &&
  sudo systemctl is-active codename-server@api.service &&
  sudo /usr/local/bin/codename setup --status -o json
```
