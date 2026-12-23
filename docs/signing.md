# Signed results

Builds that go into production may run on the PC or the Mac. The VPS still only ships what the hub
vouches for.

## What the hub signs

When an agent reports a finished job with a result, the hub opens the result archive itself and
signs a statement with:

- job, project, job name and part
- the commit the snapshot was taken from, and whether the working tree had uncommitted changes
- the device that ran it and the toolbox version the hub handed out (`local` if the device used its
  own image), or the public image and its digest as the device reported it
- the outcome (state, exit code)
- the SHA-256 of the archive and of every file in it, and the declared artifact paths
- the time of signing
- for a job with `reuse` ([project-file.md](project-file.md#files-that-already-passed)): a checksum of the
  snapshot's files and one of the job, the architecture of the device, and the digests of all images. A
  result that was reused names the job that produced it; device and toolbox are those of that job

The key lives only in the hub's memory. The hub's CA issues it a certificate that is good for
signing and nothing else (no device certificate can sign, and the signing certificate cannot log
in). A new key is made at every start and before the old one runs out; older signatures stay
valid, because they are checked against the time they were made.

`GET /v1/jobs/{id}/attestation` returns the signed statement (roles `client` and `submit`).

## What the CLI does with it

`pcn run --wait` fetches the statement before the outputs and checks it against the CA the device
enrolled with. It writes outputs only if the signature is valid, belongs to this job and the
archive it downloaded has exactly the signed checksum. A good build replaces its artifact paths as
a whole, so no file of an older build stays behind. If the outputs of a successful job with
artifacts cannot be accepted, `pcn run` exits with 125, the same code as "hub unreachable", so a
deploy script falls back to building on the VPS.

The statement is kept outside the working tree, in `<data>/attest/<project>/<job>.json`, so it never
shows up in git or in the next snapshot.

## pcn verify

Run it right before shipping:

```sh
pcn verify build --commit HEAD --allow-local
```

It checks, for each named job (all jobs with a result if none are named):

- the signature, against the CA of this device
- the job succeeded
- it was built from the given commit (`--commit`, any revision git understands) and without
  uncommitted changes (`--allow-dirty` lifts that)
- every file under the artifact paths is unchanged and complete, and nothing was added

When `pcn run` fell back to running locally, there is no signature: the device built it itself.
pcn then records the files it produced in `<data>/attest/<project>/<job>.local`. `--allow-local`
accepts such a result, after the same checks except the signature. On the VPS that is the right
choice; on a machine that only ships what others built, leave it off.

Exit codes: 0 all checks passed, 1 a check failed (each failure is printed with its reason).
`--json` prints the checked statements.
