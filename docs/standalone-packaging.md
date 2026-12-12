# Build Relayna Cell for a standalone Linux VM

## GitHub Releases

Set `Version` in `pkg/cell/version.go`, update the changelog and verify
`go run ./cmd/cell --version` before tagging. The release workflow requires
the annotated `cell-vMAJOR.MINOR.PATCH` tag to match the bundled version.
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

Download the archive and its matching checksum from the release assets.
Use AMD64 for `x86_64` and ARM64 for `aarch64`. On ARM64 Linux, verify the
checksum before extracting the archive.

```sh
sha256sum -c relayna-cell-linux-arm64.tar.gz.sha256
tar -xzf relayna-cell-linux-arm64.tar.gz
```

For a fresh VM, check out the same tag or commit as the bundle and prepare
the host by following the [Linux setup guide](linux-setup.md). Run the setup
scripts from that checkout with the extracted binaries. Setup installs all
four binaries, including the SDK task launcher, under `/opt/relayna-cell/bin`.

```sh
sudo bash scripts/setup-linux.sh --engine docker --inference none \
  --bin-dir /absolute/path/to/relayna-cell-linux-arm64/bin
cat relayna-cell-linux-arm64/VERSION
/opt/relayna-cell/bin/cell --version
/opt/relayna-cell/bin/cell-server --version
/opt/relayna-cell/bin/cell-task --version
sudo /opt/relayna-cell/bin/cell health
```

## Package previews

Use **Run workflow** on **Cell release** in the Actions tab to build a preview
from a branch. To rebuild an existing Cell tag, run
`gh workflow run standalone-packages.yaml --ref cell-v1.2.3`. Manual runs
produce Actions artifacts for both architectures. The artifact name includes
the commit SHA for branch runs or the tag for tagged runs. These artifacts
are retained for 30 days and contain an archive and its checksum.

## Local packages

Use a clean checkout of the revision you want to test. Build the Linux binaries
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

The optional launcher container packages only the `cell-task` client. Build
it from the committed source to exclude local files from the Docker context.

```sh
git archive HEAD | docker build -f deploy/standalone/Dockerfile -t relayna-cell/task-launcher:local -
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

Build the workload image on the Cell server's engine using the
[SDK example](../examples/relayna-sdk-task/README.md). The daemon
keeps the task inference configuration and credentials on the VM. The launcher
container only needs the socket and its fixed arguments.
