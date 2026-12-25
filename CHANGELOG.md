# Changelog

## [Unreleased]

### Changed
- The Go checks (`go-ci`, `integration`) run on every pull request to `main`, so that they can be required checks.
- The external order API has four routes: checkout, list, read and cancel. `POST /api/orders` and
  `PATCH /api/orders/{orderId}/status` are removed; checkout places orders and sets their status inside the service.
  Cancel is scoped to the customer of the order, and the `order.cancelled` event names that customer.

### Fixed
- **Dependabot auto-merges now build an image.** Auto-merge was enabled with `GITHUB_TOKEN`, so the merge
  was made as `github-actions`, and GitHub starts no workflow for that push: dependency and base-image fixes
  reached `main` but no image. Auto-merge is now enabled with a GitHub App installation token
  (`AUTOMERGE_APP_CLIENT_ID` / `AUTOMERGE_APP_PRIVATE_KEY`), whose merge push runs the normal build.

### Security
- `golang.org/x/net` 0.60.0 to 0.64.0 (with `x/crypto`, `x/sync`, `x/sys` and `x/text`), and the image upgrades its Alpine packages when it is built.
- Removed the `order-service-nodeport` Service (security).
- Scope order reads to the authenticated customer and enforce token audience (Stripe checkout pre-enablement hardening; Copilot findings #2, #4): `GetOrder` now returns `404 NOT_FOUND` when the requested order's `CustomerID` does not match the JWT subject (fixes an IDOR — any authenticated caller could read any order by id), and `ListOrdersByCustomer` derives the customer from the authenticated subject instead of trusting the client-supplied `customerId` query parameter. `JWTValidator` gains configurable audience/authorized-party enforcement via a new `OAUTH2_EXPECTED_AUDIENCE` (default empty = enforcement off with a startup warning, so it lands without breaking the current flow; switched on with a verified value at the enablement flip). Adds two negative access-control tests. Spec: `docs/bugs/2026-08-02-stripe-checkout-order-access-control-hardening.md` (k3d-manager).
- Bump the order service's indirect Go modules past their HIGH CVEs: `golang.org/x/net` v0.60.0
  (CVE-2026-46600, CVE-2026-78669), which itself requires `golang.org/x/crypto` v0.57.0 (CVE-2026-56854,
  fixed in v0.55.0) and `golang.org/x/text` v0.42.0 (CVE-2026-56852, fixed in v0.39.0). They are
  `// indirect`, so Dependabot never proposed them. `x/net` v0.60.0
  needs Go 1.26, so the builder image moves to `golang:1.27-alpine` in the same change, which also clears
  three Go `stdlib` CVEs (CVE-2026-78667, -78669, -97031). Spec:
  `docs/bugs/2026-10-06-shopping-cart-order-go-dependabot-coverage-gap.md` (k3d-manager).

### Added
- Keycloak JWT validation and authentication middleware for the order service (Stripe checkout Phase A): validates Bearer tokens against the Keycloak realm and gates the protected order endpoints, laying the auth foundation the checkout orchestrator (Phase C) builds on. Spec: `docs/plans/` Phase A order service Keycloak JWT auth.
- Payment-aware checkout orchestrator in the order service (Stripe checkout Phase C): orchestrates basket → order → payment with server-side amount authority, an idempotency key derived from the order id, and cart clearing only after the order reaches PAID. Forwards `X-User-ID` to the basket and payment services for mock-auth parity, and includes test hardening asserting the server-computed amount and configured gateway reach the payment request. Depends on Phase A auth. Specs: `docs/plans/` Phase C order checkout orchestrator (+ test-hardening and identity-propagation fixes).
- `.github/workflows/dependabot-automerge.yml`: auto-merge Dependabot minor/patch version updates and all security updates (any semver, via `alert-lookup`) with `gh pr merge --auto --squash` once required CI checks pass; **non-security** major bumps stay open for review (`dependabot/fetch-metadata` pinned to v2.3.0; `pull_request_target` scoped to `main`, job-level least-privilege permissions, gated on the PR author, no PR-head checkout)
- `.github/dependabot.yml`: Dependabot scheduled version updates for Maven dependencies, Docker base images, and GitHub Actions (weekly; minor/patch grouped, majors separate). Repository-level Dependabot security updates (immediate advisory-triggered PRs) are enabled separately as a repo setting — together they close the first-mile CVE gap so a flagged app dependency opens an update PR that CI builds into a clean image
- Go rewrite PR1 for `shopping-cart-order`: add the functional Go core under `go/` (HTTP, Postgres, RabbitMQ events, status machine, actuator endpoints, rate limiting, and side-by-side Java/Go CI)
- `docs/guides/configuration.md` — full env var reference, actuator endpoints, Spring Cloud Bus config auto-refresh how-to, and three broker-free alternatives (ConfigMap mount, Spring Cloud Kubernetes, Kafka)
- `docs/issues/2026-03-25-rabbitmq-connection-refused.md` — root cause analysis for RabbitMQ CrashLoopBackOff (fixed in shopping-cart-infra PR #22)
- `docs/issues/2026-04-11-copilot-pr25-review-findings.md` — stale status date in activeContext.md, inaccurate CHANGELOG entry for README Issue Logs
- README: update Issue Logs to 5 most recent entries — Copilot PR #25 findings, Copilot PR #24 findings, RabbitMQ connection refused, Rate limiting distributed state, Multi-arch workflow pin

### Fixed
- `go/Dockerfile`: bump builder base image from `golang:1.21-alpine` to `golang:1.25-alpine` to match `go.mod` (`go 1.25.0`) — under `GOTOOLCHAIN=local` the 1.21 toolchain failed `go mod download` with `go.mod requires go >= 1.25.0`, breaking the Go CI Docker-build step on main (and every open Go PR)
- `src/main/java/.../SecurityConfig.java`: add dedicated `@Order(0)` SecurityFilterChain for `/actuator/**` to prevent Spring Security 6.2.0 ExceptionTranslationFilter NPE on liveness/readiness probes (root cause of CrashLoopBackOff)
- `pom.xml`: add Lombok annotation processor to `maven-compiler-plugin` annotationProcessorPaths so `@Slf4j` fields compile correctly (was missing in inherited parent POM)
- `.githooks/pre-push`: add main-guard hook to prevent accidental direct pushes to main (activation: `git config core.hooksPath .githooks`)
- `k8s/base/configmap.yaml`: OAUTH2_ISSUER_URI and OAUTH2_JWK_SET_URI changed from `keycloak.identity.svc.cluster.local` to `keycloak.shopping-cart.local` to match actual JWT iss claim; allows ubuntu-k3s pods to reach Keycloak via cross-cluster DNS resolution
- `k8s/base/service.yaml`: set ClusterIP `port` to 8081 to match frontend nginx upstream config at `/api/orders → order-service.shopping-cart-apps.svc.cluster.local:8081`; port was 80, causing kube-proxy to drop requests and produce 504 on every API call
- `src/main/java/.../SecurityConfig.java`: add `/actuator/health/**` to `permitAll` requestMatchers — probes hitting `/actuator/health/readiness` and `/actuator/health/liveness` were getting `401 Unauthorized`, keeping pods at `0/1 Ready`
- `k8s/base/namespace.yaml` (deleted), `k8s/base/kustomization.yaml`: remove duplicate `Namespace/shopping-cart-apps` definition — namespace is now owned by the dedicated `shopping-cart-namespace` ArgoCD Application in k3d-manager; resolves `SharedResourceWarning` that kept this app `OutOfSync`
- CI: bump pinned `build-push-deploy.yml` SHA in `publish` job from `999f8d70` (`trivy-action@0.30.0`, invalid) to `39c3072` (`trivy-action@v0.35.0`) — `Build, Scan & Push` was failing on every main push since the Trivy action version didn't exist
- `k8s/base/configmap.yaml`: add `SPRING_RABBITMQ_HOST`, `SPRING_RABBITMQ_PORT`, `SPRING_RABBITMQ_VIRTUAL_HOST` — Spring AMQP auto-configured `CachingConnectionFactory` was defaulting to `localhost:5672`, causing `RabbitHealthIndicator` to return DOWN and the startup probe to fail with 503; custom `ConnectionManager` connected correctly but Spring's health indicator used the auto-configured factory
- CI: switch `lint` and `build` jobs from `PACKAGES_TOKEN` to `GITHUB_TOKEN` in `.github/maven-settings.xml` and `.github/workflows/ci.yml` — resolves 401 when resolving `rabbitmq-client-java` from GitHub Packages; `GITHUB_TOKEN` is automatic and scoped to `packages: read` via workflow permissions
- Align k8s manifests with data-layer: correct DB_PASSWORD, RABBITMQ_PASSWORD, add SPRING_CLOUD_VAULT_ENABLED=false (Vault unreachable from app cluster), reduce resource requests cpu 200m→100m / memory 512Mi→256Mi for t3.medium headroom
- CI workflow: bump the `build-push-deploy.yml` reusable workflow from `af4b053d` to `98b10f05` (shopping-cart-infra #107). The old promote step fell back to `git pull --rebase` when the image-tag commit-back raced another promotion; two promotions always rewrite the same `newTag:` line, so the rebase conflicted every time and a rerun could never recover. The new step re-fetches the tip, resets onto it and reapplies the tag in a bounded retry loop, and skips when the pinned tag already belongs to a newer commit, so an older build can never move `newTag` backwards. First live run: shopping-cart-payment #83 (main run 37088705440 promoted on attempt 1)

### Changed
- Reduce deployment replicas from 2 to 1 for dev/test environment; delete HPA (`minReplicas: 2` was scaling pods back up on single-node cluster); will reintroduce in v1.1.0 EKS
- Bump `rabbitmq-client` dependency from `1.0.0-SNAPSHOT` to `1.0.1`; remove the
  `RabbitHealthConfig` workaround — NPE in `ConnectionManager.getStats()` is fixed
  at source in `1.0.1`, eliminating the `CrashLoopBackOff` on pod startup
- `k8s/base/deployment.yaml`: set rolling update to `maxSurge: 0` / `maxUnavailable: 1` (recreate-style) so rollouts complete on the single-node hostinger cluster instead of wedging with an unschedulable surge pod

## [0.1.0] - 2026-03-14

### Added
- Order lifecycle management: PENDING→PAID→PROCESSING→SHIPPED→COMPLETED/CANCELLED
- RabbitMQ event publishing for all 5 order lifecycle transitions
- JWT authentication via Keycloak OAuth2 Resource Server
- Rate limiting (Bucket4j + Caffeine) and input sanitization
- Security headers middleware
- Testcontainers-based integration test infrastructure
- Dockerfile (multi-stage, JRE Alpine, non-root user)
- Kubernetes manifests (Deployment, Service, ConfigMap)
- GitHub Actions CI: Checkstyle + OWASP dependency-check gate + build/test + ghcr.io push
- Branch protection (1 required review + CI status check)
