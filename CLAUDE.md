# CLAUDE.md — kube-image-keeper

## Project Overview

kube-image-keeper (kuik) is a Kubernetes operator that caches container images in a local registry. Built with kubebuilder/controller-runtime.

## Repository Structure

- `api/kuik/v1alpha1/` — CRD type definitions (`CachedImage`, `Repository`)
- `internal/controller/core/` — Core controllers (Pod reconciler)
- `internal/controller/kuik/` — Kuik controllers (CachedImage reconciler)
- `internal/proxy/` — Image proxy logic
- `internal/registry/` — Registry client utilities
- `internal/webhook/` — Admission webhooks
- `config/crd/bases/` — Generated CRD manifests
- `helm/` — Helm chart

## Setup After Fresh Clone

Code generation artifacts are **not checked into git**. You must run these before building or testing:

```sh
make generate   # generates zz_generated.deepcopy.go (DeepCopy/DeepCopyInto/DeepCopyObject methods)
make manifests  # generates CRD YAMLs in config/crd/bases/ and helm/kube-image-keeper/crds/
make envtest    # downloads etcd + kube-apiserver binaries for integration tests into bin/
```

Or simply use `make test` which runs all three plus `fmt` and `vet` before executing tests.

## Running Tests

### Quick: use the Makefile

```sh
make test
```

This handles code generation, envtest setup, and runs all tests. However, the `internal/controller/kuik` tests require Docker (see below).

### Manual: run go test directly

After running the setup commands above:

```sh
KUBEBUILDER_ASSETS="$(bin/setup-envtest use 1.31.0 --bin-dir bin -p path)" go test ./...
```

### Docker Requirement

The `internal/controller/kuik` test suite spins up a real Docker registry container for integration testing. It requires a Docker-compatible daemon.

**Rancher Desktop** users need two extra environment variables:

```sh
export DOCKER_HOST="unix://$HOME/.rd/docker.sock"
export DOCKER_CLIENT_API_VERSION="1.47"
```

The API version cap (`1.47`) matches Rancher Desktop's moby daemon. Without it, the Go Docker client negotiates a version that is too new and gets rejected.

### Running all tests with Rancher Desktop

```sh
DOCKER_HOST="unix://$HOME/.rd/docker.sock" \
DOCKER_CLIENT_API_VERSION="1.47" \
make test
```

## Common Issues

| Symptom | Cause | Fix |
|---|---|---|
| `*CachedImage does not implement runtime.Object (missing method DeepCopyObject)` | Generated code missing | `make generate` |
| `no matches for kind "CachedImage"` in tests | CRD manifests missing from `config/crd/bases/` | `make manifests` |
| `fork/exec .../bin/k8s/.../etcd: no such file or directory` | envtest binaries not downloaded | `make envtest` |
| `Cannot connect to the Docker daemon at unix:///var/run/docker.sock` | Docker socket not at default path (e.g. Rancher Desktop) | Set `DOCKER_HOST` env var |
| `client version X is too new. Maximum supported API version is Y` | Docker client API version mismatch | Set `DOCKER_CLIENT_API_VERSION` to the max supported version |

## Docker Image Build

The image defaults to `controller:latest` (override with `IMG=myregistry/myimage:tag`). The container tool defaults to `docker` (override with `CONTAINER_TOOL=podman`).

```sh
make docker-build                              # build image locally
make docker-build IMG=myregistry/kuik:v1.0.0   # build with custom tag
make docker-push  IMG=myregistry/kuik:v1.0.0   # push to registry
```

For cross-platform builds (requires Docker BuildKit and buildx):

```sh
make docker-buildx IMG=myregistry/kuik:v1.0.0
```

This builds and pushes for `linux/arm64`, `linux/amd64`, `linux/s390x`, and `linux/ppc64le`.

## Key Make Targets

- `make generate` — Run controller-gen to generate DeepCopy methods
- `make manifests` — Generate CRD and RBAC manifests
- `make test` — Full test suite (generates code, downloads tools, runs tests)
- `make build` — Build the manager binary
- `make envtest` — Download envtest binaries only
- `make fmt` / `make vet` — Format and vet Go code
- `make docker-build` — Build container image (set `IMG` to customize tag)
- `make docker-push` — Push container image
- `make docker-buildx` — Cross-platform build and push
