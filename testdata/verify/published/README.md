# Published release snapshot

`internal/verify` `TestPublishedRelease` verifies a real signed release against
the real Sigstore public-good trusted root, with signed certificate timestamps
required. It skips until `checksums.txt` exists here, because no release snapshot is
committed yet. It is the retire-gate check (RIG-76): the TypeScript CLI is
retired only after this test passes against a real release.

The files are public release assets and the public-good trusted root. They hold
no secrets.

## Regenerate

From a main-line stable release of agent-config, signed by `release.yml` on
`main`, from the repository root (replace `<VERSION>`, for example `0.30.0`):

```sh
gh release download v<VERSION> -R elvisgastelum/agent-config -D testdata/verify/published -p checksums.txt -p checksums.txt.sigstore.json -p 'agent-config_<VERSION>_linux_amd64.tar.gz'
go run ./tools/verifyroot -out testdata/verify/published/trusted_root.json
go test ./internal/verify/ -run TestPublishedRelease -count=1 -v
```

One small archive is enough. Every `agent-config_*` archive in this directory is
checked against `checksums.txt`.
