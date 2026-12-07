# Contributing Guidelines

## Executing the Generator

```sh
./build.sh
```

Run it with the Go minor version CI uses for the `go-discovery-kit-api` job (`go-version` in `.github/workflows/ci.yml`, currently 1.27). The generated code embeds the spec gzip-compressed, and another Go minor version compresses it to different bytes, which fails CI's check that the generated code is checked in. Without that Go version locally:

```sh
docker run --rm -v "$PWD/../..":/src -w /src/go/discovery_kit_api golang:1.27 ./build.sh
```

## Releasing

 1. Update `CHANGELOG.md`
 2. Set the tag: `git tag -a go/discovery_kit_api/v0.2.0 -m go/discovery_kit_api/v0.2.0`
 3. Push the tag: `git push origin go/discovery_kit_api/v0.2.0`