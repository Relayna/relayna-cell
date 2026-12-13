# Install a Linux release bundle

A release archive provides the four Linux binaries and supporting files. The installer still needs the matching source checkout to configure gVisor, the engine, firewall and systemd. First prepare a dedicated machine using the [Linux requirements](linux-setup.md#supported-profiles-and-prerequisites).

## Verify the download

On the target Linux host, check `uname -m`. Download the matching pair from [Cell 0.2.0](https://github.com/Relayna/relayna-cell/releases/tag/cell-v0.2.0) into an empty directory.

| Architecture | Archive | SHA-256 file |
| --- | --- | --- |
| `x86_64` | `relayna-cell-linux-amd64.tar.gz` | `relayna-cell-linux-amd64.tar.gz.sha256` |
| `aarch64` | `relayna-cell-linux-arm64.tar.gz` | `relayna-cell-linux-arm64.tar.gz.sha256` |

In that directory, use the following for ARM64. For x86_64 set `bundle=relayna-cell-linux-amd64` instead.

```bash
bundle=relayna-cell-linux-arm64
sha256sum -c "$bundle.tar.gz.sha256"
```

Stop unless the archive reports `OK`. Then extract it and check the bundled version.

```bash
tar -xzf "$bundle.tar.gz"
cat "$bundle/VERSION"
binaries="$PWD/$bundle/bin"
```

Expect `0.2.0`. If the version or architecture differs, stop and download the matching files.

## Install from the matching checkout

Use the same shell so `binaries` points to the extracted directory. Clone alongside the bundle, or enter your existing 0.2.0 source checkout. This example uses Docker without inference.

```bash
git clone --branch cell-v0.2.0 https://github.com/Relayna/relayna-cell.git
cd relayna-cell
sudo bash scripts/setup-linux.sh --engine docker --inference none --bin-dir "$binaries" --check
```

If any checks fail, correct the host or bundle before continuing. After a clean preflight, install from the checkout root.

```bash
sudo bash scripts/setup-linux.sh --engine docker --inference none --bin-dir "$binaries"
```

Wait for `Relayna Cell is ready.` and confirm that the installed tools report 0.2.0 and the service returns `ok`.

```bash
/opt/relayna-cell/bin/cell --version
/opt/relayna-cell/bin/cell-server --version
/opt/relayna-cell/bin/cell-task --version
sudo /opt/relayna-cell/bin/cell health
```

## Local packages

From the root of a clean checkout, build the Linux binaries
and a checksum locally with Go 1.26.12 or later.

```sh
bash scripts/package-standalone.sh arm64 ./bin/standalone
# Use amd64 for an x86_64 Linux VM.
```

The archive includes `VERSION`, `CHANGELOG.md` and operator guides. It contains `cell-server`, `cell-init`, `cell`, `cell-task`, the
systemd unit, the gVisor trace configuration, and both SDK example images'
build inputs. Verify the archive with `sha256sum -c` or `shasum -a 256 -c`.
The VM still needs a configured rootful Docker or Podman runtime, gVisor, and
Cell's host network guard. Follow the matching [Linux setup guide](linux-setup.md)
and pass the extracted `bin` directory to `--bin-dir` as shown above. Run the server
on that dedicated host and use the operator socket for task launch.

## Optional launcher container

Build the workload image on the Cell server’s engine first using the [SDK example](https://github.com/Relayna/relayna-cell/blob/cell-v0.2.0/examples/relayna-sdk-task/README.md). Start from the checkout root on a trusted Docker host. The optional launcher container packages only the `cell-task` client. Build
it from the committed source to exclude local files from the Docker context.

```sh
git archive HEAD | sudo docker build -f deploy/standalone/Dockerfile -t relayna-cell/task-launcher:local -
```

Use the launcher only on a trusted host with an already running Cell server.
Mount the root-only operator socket where the launcher expects it. The
launcher can run with a read-only filesystem and networking disabled.

```sh
printf '%s\n' '{"task_id":"demo","attempt_id":"attempt-1","payload":{"value":"hello"}}' |
  sudo docker run --rm -i --network none --read-only \
    --mount type=bind,src=/run/relayna-cell/api.sock,dst=/run/relayna-cell/api.sock \
    relayna-cell/task-launcher:local --image relayna-cell/sdk-task:local
```

The daemon keeps any task inference configuration and credentials on the VM. The launcher container only needs the socket and its fixed arguments.

## Package previews

Use **Run workflow** on **Cell release** in the Actions tab to build a preview
from a branch. To rebuild an existing Cell tag, run
`gh workflow run standalone-packages.yaml --ref cell-v0.2.0`. Manual runs
produce Actions artifacts for both architectures. The artifact name includes
the commit SHA for branch runs or the tag for tagged runs. These artifacts
are retained for 30 days and contain an archive and its checksum.

## Publish a release as a maintainer

Set `Version` in `pkg/cell/version.go`, update the changelog and verify
`go run ./cmd/cell --version` before tagging. Use an annotated `cell-vMAJOR.MINOR.PATCH` tag matching the bundled version. Pushing this tag triggers publication.
For example, for a future version 1.2.3, run the following commands.

```sh
git tag -a cell-v1.2.3 -m 'Release Cell v1.2.3'
git push origin cell-v1.2.3
```

The **Cell release** workflow runs the same checks as pull request CI,
including the vulnerability scans. After the checks pass, it builds Linux
AMD64 and ARM64 bundles, verifies them, and publishes both archives and their
SHA-256 checksums in a GitHub Release with generated notes. If a job fails,
rerun the failed jobs from the Actions run for the tag.
