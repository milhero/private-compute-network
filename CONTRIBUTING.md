# Contributing

Bug reports and ideas are welcome as issues. For a larger change, open an issue first, so that nobody
builds something that does not fit.

## Building

Go is all it takes for the three programs:

```sh
make build     # dist/<os>-<arch>/pcn, pcn-agent and pcn-hub
make test
make vet
```

The tests need no Docker and no network. Those of the browser pages run in Node.js and are left out
without it.

`pcn demo` starts a made-up network, which is the quickest way to see a change in `pcn ui`.

The Mac app needs macOS 26 and Xcode (`apps/macos/build.sh`), the Windows app .NET 10
(`apps/windows/build.ps1`). Tests for the Home Assistant integration are in `tests/homeassistant`.

## Changes

- One change per pull request, with a test that fails without it.
- `gofmt` and `go vet` have nothing to say.
- What users notice is in `docs/` too.
- Texts of the apps are in `apps/macos/Resources/Localizable.xcstrings`, in English and German. `make texts`
  brings them to the pages of `pcn ui`. Colors and sizes are in `apps/design/tokens.json`, `make tokens`
  brings them to all three.
- A new key in `.pcn.yml` also goes into `schema/pcn.schema.json`, and an older device must turn such a
  job down instead of ignoring the key.

How a release is made is in [docs/releasing.md](docs/releasing.md).

Contributions are under the [Apache License 2.0](LICENSE), like the rest.
