# pvc-resizer

Grows the PersistentVolumeClaims of StatefulSets during a Helm upgrade. Helm keeps owning the StatefulSets: a `pre-upgrade`/`pre-rollback` hook Job expands the PVCs, then orphan-deletes the StatefulSet so Helm recreates it with the new `volumeClaimTemplates`.

Tracking issue: https://github.com/StackVista/helm-charts-internal/issues/481

## Status

Proof of concept.

| Part | State |
|---|---|
| Target loading, live snapshot, planner, pre-flight, events | implemented |
| `resize --dry-run` | implemented; exits 1 when changes are planned |
| `resize` executor (Lease, expand, await, pod restart, orphan delete) | implemented |
| StorageClass expansion check | implemented (`allowVolumeExpansion`) |
| Offline resize, shrink policy, consume targets, no-progress timeout | implemented |
| `controller` | not implemented |

## Build and test

```sh
mise install
go vet ./...
golangci-lint run
go test -race ./...
goreleaser release --snapshot --clean --skip=publish
go run ./cmd/pvc-resizer version
```

## Images

CI pushes `quay.io/stackstate/pvc-resizer:sha-<shortsha>` (multi-arch) for every commit on main and for PRs from this repository, plus `main` on main. Releases publish `vX.Y.Z` and GitHub release binaries for linux amd64 and arm64.

## Run locally

```sh
NAMESPACE=my-ns RELEASE_REVISION=7 \
  go run ./cmd/pvc-resizer resize --mode=upgrade --dry-run --kubeconfig ~/.kube/config
```

In-cluster config is used when available; otherwise the standard kubeconfig rules apply (`--kubeconfig`, `KUBECONFIG`, `~/.kube/config`). Dry run only reads from the cluster and writes Events.

| Env | Flag | Meaning |
|---|---|---|
| `NAMESPACE` | `--namespace` | release namespace |
| `RELEASE_REVISION` | `--release-revision` | only target ConfigMaps with this revision label are used |
| `DRY_RUN` | `--dry-run` | plan only |
| `STORAGECLASS_CHECK` | `--storageclass-check` | fail pre-flight when a StorageClass of a PVC to expand has no `allowVolumeExpansion: true` or does not exist |
| `NO_PROGRESS_TIMEOUT` | `--no-progress-timeout` | seconds or Go duration, default 600s; fail a PVC wait whose status (capacity, conditions, allocated resource statuses) is unchanged that long while the request is above capacity; 0 disables |
| `OFFLINE_STORAGE_CLASSES` | `--offline-storage-classes` | comma-separated StorageClasses resized with the StatefulSet stopped, see Execution |
| `SHRINK_POLICY` | `--shrink-policy` | `fail` (default) or `template`: with `template`, a desired size below the live template is planned like rollback (recreate the template, never patch PVCs, warning `TemplateSmallerThanPVC`) |
| `CONSUME_TARGETS` | `--consume-targets` | delete the loaded target ConfigMaps when the run ends, success or failure |
| `FS_RESTART_AFTER` | `--fs-restart-after` | seconds (or a Go duration) before a pod with a pending filesystem resize is restarted |
| `POD_NAME` | | Lease holder identity; defaults to the hostname |
| `DEADLINE` | `--deadline` | seconds (or a Go duration); 30s is reserved as margin |

## Execution

`resize` first takes the Lease `pvc-resizer` (holder `POD_NAME`, falling back to the hostname), waits for it if another run holds it, and renews it while running. Losing the Lease cancels the run. Dry run takes it too.

Upgrade mode runs three phases across all StatefulSets, stopping at the first error:

1. **Expand.** Per StatefulSet: annotate it (`phase=Expanding`, `desired`, `run-id`; skipped if absent) and patch every PVC below the desired size.
2. **Settle.** Per StatefulSet: wait for each PVC (capacity reached and no pending resize condition, or a pod restart is needed, or no pod mounts it). Pods whose filesystem resize is still pending after `FS_RESTART_AFTER` are restarted, highest ordinal first, one at a time, each until Ready; before each restart the StatefulSet must have `readyReplicas == replicas`; the wait raises a `ReplicasNotReady` Warning and fails after `NO_PROGRESS_TIMEOUT`. A PVC status that does not change for `NO_PROGRESS_TIMEOUT` fails the run, naming the PVC, the last driver message and the likely causes.
3. **Recreate.** Offline StatefulSets first (see below), then orphan-delete every StatefulSet whose template changed, with UID and resourceVersion preconditions. The delete is refused when the UID or the `volumeClaimTemplates` differ from the snapshot; other edits (an operator bumping the generation) are tolerated. StatefulSets that were expanded but not recreated lose their `phase`, `desired` and `run-id` annotations.

No StatefulSet is deleted before every online resize has settled, so a failure in phase 2 leaves all of them in place. Rollback mode only does phase 3 and never patches PVCs.

**Offline strategy** (`OFFLINE_STORAGE_CLASSES`). A StatefulSet with a PVC to expand whose StorageClass is listed is annotated in phase 1, but its PVCs are not patched and phase 2 skips it. In phase 3, before any online StatefulSet is deleted, it is orphan-deleted, its pods are deleted, its PVCs are patched, and the run waits until each controller resize is done (capacity reached, `FileSystemResizePending` or `NodeResizePending`); Helm then recreates it. This is downtime for that component. A failure here leaves the online StatefulSets in place. Unlisted classes always resize online; a driver that only expands detached volumes then fails on the no-progress timeout with a hint to list its class.

With `CONSUME_TARGETS` the target ConfigMaps are deleted on exit (not in dry run). The Lease is deleted on release.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | done, or nothing to do |
| 1 | pre-flight failure (including a StorageClass without volume expansion), no resize progress, dry run with planned changes, resize failure, infeasible resize (`ControllerResizeInfeasible` or `NodeResizeInfeasible`, with the driver message), interruption by SIGTERM or deadline ("interrupted; re-run helm upgrade to resume"), Lease lost |
| 2 | invalid configuration |

### Events

Buffered and written to `events.k8s.io/v1` after each step of each phase and on exit, also when interrupted.

| Reason | Type | On |
|---|---|---|
| `VolumeResized` | Normal | PVC, old to new size |
| `PodRestartedForResize` | Normal | Pod |
| `StatefulSetOrphaned` | Normal | StatefulSet |
| `VolumeResizeFailed` | Warning | PVC or StatefulSet |
| `VolumeResizeRetrying` | Warning | PVC, driver message while Kubernetes retries |
| `VolumeResizeInfeasible` | Warning | PVC |
| `VolumeResizePlanned`, `PreflightFailed` and planner findings | Normal / Warning | dry run and pre-flight |

A one-line summary per StatefulSet goes to stdout: `statefulset/<name> expanded=<n> restarted=<n> recreated=<bool> offline=<bool>`.

## Target contract

The chart renders one hook ConfigMap per StatefulSet that has volume claim templates:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: suse-observability-kafka-volume-resizer-target
  labels:
    observability.suse.com/volume-resizer-target: "true"
    observability.suse.com/release-revision: "7"
data:
  statefulset: suse-observability-kafka
  volumeClaimTemplates: |
    - name: data
      storageClassName: gp3
      accessModes: [ReadWriteOnce]
      storage: 60Gi
```

`storageClassName` is optional. ConfigMaps whose revision label differs from `RELEASE_REVISION` are ignored.

## Planner rules

- Desired size below the live StatefulSet template: failure (shrink), unless `SHRINK_POLICY=template`.
- Change of storage class or access modes, or a missing template: failure.
- Desired above the template: expand PVCs below it, then recreate the StatefulSet.
- PVC already larger than desired: warning `VolumeLargerThanDesired`, PVC untouched.
- StatefulSet absent: only PVCs below the desired size are expanded.
- Rollback mode never patches PVCs; it only recreates a StatefulSet whose template differs, with warning `TemplateSmallerThanPVC`.

State annotations use the prefix `volume-resizer.observability.suse.com/`.

## RBAC

Namespaced Role: `statefulsets` get, patch, delete; `persistentvolumeclaims` get, list, patch; `pods` get, list, delete; `configmaps` list (and delete with `CONSUME_TARGETS`); `leases` get, create, update, delete; `events.k8s.io` `events` create. ClusterRole: `storageclasses` get (StorageClass check). The resizer no longer reads PersistentVolumes.
