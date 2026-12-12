# platform-exporter

Prometheus exporter that watches Crossplane platform XRs, managed resources, and pods, and emits readiness and timing metrics - how long each kind takes to go from created to ready, which Apis are bound to which platform resources, and how long pod init containers take. It also lists every package in every scanned image, from Trivy's SBOM reports.

## Metrics

| Metric | Type | Labels | Description |
|---|---|---|---|
| `platform_xr_time_to_ready_seconds` | Histogram | `kind`, `backend` | Seconds from XR creation to `Ready=True`, aggregated by kind |
| `platform_xr_time_to_ready_seconds_instance` | Gauge | `kind`, `name`, `namespace`, `backend` | Seconds from XR creation to `Ready=True`, per instance |
| `platform_xr_ready` | Gauge | `kind`, `name`, `namespace`, `backend` | `1` if Ready and not `Synced=False`, `0` if not |
| `platform_xr_binding` | Gauge | `consumer_kind`, `consumer_name`, `binding_type`, `provider_name` | `1` when an Api has an active binding to a named platform resource |
| `platform_managed_time_to_ready_seconds` | Histogram | `kind` | Seconds from managed resource creation to `Ready=True`, aggregated by kind |
| `platform_managed_time_to_ready_seconds_instance` | Gauge | `kind`, `name`, `namespace` | Seconds from managed resource creation to `Ready=True`, per instance |
| `platform_managed_ready` | Gauge | `kind`, `name`, `namespace` | `1` if the managed resource is Ready and not `Synced=False`, `0` if not |
| `platform_pod_init_container_seconds` | Histogram | `init_container`, `namespace` | Seconds from pod creation to each init container completing, aggregated by namespace |
| `platform_pod_init_container_seconds_instance` | Gauge | `init_container`, `namespace`, `pod` | Seconds from pod creation to each init container completing, per pod |
| `platform_pod_time_to_ready_seconds` | Histogram | `namespace` | Seconds from pod creation to `Ready=True`, aggregated by namespace |
| `platform_pod_time_to_ready_seconds_instance` | Gauge | `namespace`, `pod` | Seconds from pod creation to `Ready=True`, per pod |
| `platform_image_package_info` | Gauge | `namespace`, `resource_kind`, `resource_name`, `container_name`, `image_repository`, `image_tag`, `image_digest`, `package`, `version`, `type` | `1` for each package in a workload container's image. Served on `/metrics/sbom`. |

### Watched resources

**XRs** (all `platform.local.lab/v1alpha1`): `Api`, `Spa`, `Sql`, `NoSql`, `ObjectStorage`, `Cache`, `Topic`, `Subscription`, `ManagedSecret`, `Wordpress`, `GraphApi`, `FederatedGraph`, `WorkflowSpace`

**Managed resources**:

| Kind | API |
|---|---|
| `DynamoDBTable` | `dynamodb.aws.upbound.io/v1beta1` |
| `ElastiCacheReplicationGroup` | `elasticache.aws.upbound.io/v1beta2` |
| `ElastiCacheUser` | `elasticache.aws.upbound.io/v1beta1` |
| `ElastiCacheUserGroup` | `elasticache.aws.upbound.io/v1beta1` |
| `IAMRole` | `iam.aws.upbound.io/v1beta1` |
| `NATSConsumer` | `jetstream.nats.io/v1beta2` |
| `NATSStream` | `jetstream.nats.io/v1beta2` |
| `RDSInstance` | `rds.aws.upbound.io/v1beta3` |
| `RolesAnywhereProfile` | `rolesanywhere.aws.upbound.io/v1beta1` |
| `S3Bucket` | `s3.aws.upbound.io/v1beta2` |
| `TemporalNamespace` | `temporal.local.lab/v1alpha1` |

**Pods**: pods labelled `app in (api, spa)` - init container durations and pod ready time

**SBOM reports** (`aquasecurity.github.io/v1alpha1`): one per container of each scanned workload - its image's packages

### Api binding types

`platform_xr_binding` tracks refs from an Api's spec to other platform resources:

| `binding_type` | Spec field |
|---|---|
| `sql` | `spec.parameters.sqlRef.name` |
| `nosql` | `spec.parameters.nosqlRef.name` |
| `topic` | `spec.parameters.topicRef.name` |
| `subscription` | `spec.parameters.subscriptionRef.name` |
| `workflow` | `spec.parameters.workflowSpaceRef.name` |
| `object-storage` | `spec.parameters.objectStorageRefs[].name` |

## Commands

| Command | What it does |
|---|---|
| `just ci` | Lint + test + build (run before pushing) |
| `just run` | Start locally on port 8080 (requires `KUBECONFIG`) |
| `just test` | Run tests with race detector |
| `just lint` | `go mod tidy -diff` + golangci-lint |

## Environment variables

| Variable | Required | Default | Description |
|---|---|---|---|
| `PORT` | no | `8080` | Port to serve `/metrics` and `/healthz` on |
| `KUBECONFIG` | no | - | Path to kubeconfig for local dev. Uses in-cluster config when unset. |

## Endpoints

| Method | Path | Description |
|---|---|---|
| `GET` | `/metrics` | Prometheus metrics |
| `GET` | `/metrics/sbom` | Package metrics, about 35k series. They change only when a workload does, so they get a slower scrape. |
| `GET` | `/healthz` | Liveness probe |

## Deployment

Runs on the homelab cluster as a cluster-scoped service (not an Api - needs a ClusterRole to watch XRs across all namespaces). Manifests live in [`homelab/cluster/platform-exporter/`](https://github.com/cujarrett/homelab/tree/main/cluster/platform-exporter). Image: `ghcr.io/cujarrett/platform-exporter`. ARM64.

### Rotating `HOMELAB_APP_KEY`

This repo deploys to `homelab` itself, with a key shared with `secret-mirror-controller` and `temporal-controller`. [GitHub Tokens → Rotating an App key](https://github.com/cujarrett/homelab/blob/main/docs/github-tokens.md#rotating-an-app-key) sets the new one on all of them in one paste.
