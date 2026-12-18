# KubeDB Manager — common tasks. Run `make help` for the list.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REGISTRY ?= ghcr.io/shjeon0708
API_IMAGE ?= $(REGISTRY)/kubedb-manager-api
WEB_IMAGE ?= $(REGISTRY)/kubedb-manager-web
CHART := deploy/helm/kubedb-manager
# CloudNativePG release used for local clusters. Check https://cloudnative-pg.io/releases/ for newer ones.
CNPG_BRANCH ?= release-1.25
CNPG_VERSION ?= 1.25.1
# Percona Operator for MySQL. backend/internal/database/percona.go is written for this release.
PS_OPERATOR_VERSION ?= 1.3.0
# Use deploy/examples/kind-single.yaml on hosts where the inotify limits cannot be raised.
KIND_CONFIG ?= deploy/examples/kind.yaml
# Always target the kind cluster, never whatever context happens to be current (it may be a real cluster).
KIND_CONTEXT := kind-kubedb

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

## ---- development ----
.PHONY: dev-api dev-web
dev-api: ## Run the API in demo mode on :8080 (no cluster needed; login admin / demo)
	cd backend && KDM_DEMO=true KDM_SECURE_COOKIE=false go run ./cmd/server

dev-web: ## Run the web console on :3000 against the API on :8080
	cd frontend && KDM_API_URL=http://localhost:8080 npm run dev

## ---- quality ----
.PHONY: test lint test-api test-web lint-api lint-web helm-lint
test: test-api test-web ## Run all unit tests
test-api:
	cd backend && go test -race ./...
test-web:
	cd frontend && npm test

lint: lint-api lint-web helm-lint ## Run all linters
lint-api:
	cd backend && go vet ./... && golangci-lint run ./...
lint-web:
	cd frontend && npm run lint && npm run typecheck
helm-lint:
	helm lint $(CHART)

## ---- build ----
.PHONY: build images
build: ## Build the API binary and the web bundle
	cd backend && CGO_ENABLED=0 go build -ldflags "-X main.version=$(VERSION)" -o bin/kubedb-manager-api ./cmd/server
	cd frontend && npm run build

images: ## Build both container images
	docker build -t $(API_IMAGE):$(VERSION) --build-arg VERSION=$(VERSION) backend
	docker build -t $(WEB_IMAGE):$(VERSION) frontend

## ---- local cluster (kind) ----
.PHONY: kind-check kind-up kind-operators kind-load kind-install kind-down
# Every kind node shares the host's per-user inotify limit. When it runs out, kubelet dies with
# "inotify_init: too many open files" and kind only reports a timeout after four minutes.
kind-check:
	@command -v kind >/dev/null || { echo "kind is not installed: https://kind.sigs.k8s.io/docs/user/quick-start/#installation"; exit 1; }
	@n=$$(cat /proc/sys/fs/inotify/max_user_instances 2>/dev/null || echo 512); \
	if [ "$$n" -lt 512 ] && grep -q 'role: worker' $(KIND_CONFIG); then \
	  echo "fs.inotify.max_user_instances is $$n; a multi-node kind cluster needs about 512. Either run"; \
	  echo "  sudo sysctl fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288"; \
	  echo "or use one node: make kind-up KIND_CONFIG=deploy/examples/kind-single.yaml"; \
	  exit 1; \
	fi

kind-up: kind-check ## Create a kind cluster with the database operators installed
	kind create cluster --name kubedb --config $(KIND_CONFIG)
	$(MAKE) kind-operators

kind-operators: ## Install or update the PostgreSQL and MySQL operators in kind
	kubectl --context $(KIND_CONTEXT) apply --server-side -f https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/$(CNPG_BRANCH)/releases/cnpg-$(CNPG_VERSION).yaml
	kubectl --context $(KIND_CONTEXT) -n cnpg-system rollout status deploy/cnpg-controller-manager --timeout=180s
	helm --kube-context $(KIND_CONTEXT) upgrade --install ps-operator ps-operator \
	  --repo https://percona.github.io/percona-helm-charts/ --version $(PS_OPERATOR_VERSION) \
	  -n percona-mysql --create-namespace --set watchAllNamespaces=true --set disableTelemetry=true --wait --timeout 5m

kind-load: images ## Load locally built images into kind
	kind load docker-image $(API_IMAGE):$(VERSION) $(WEB_IMAGE):$(VERSION) --name kubedb

kind-install: kind-load ## Install the chart into kind with the local images
	helm --kube-context $(KIND_CONTEXT) upgrade --install kubedb-manager $(CHART) -n kubedb-manager --create-namespace \
	  --set api.image.tag=$(VERSION) --set web.image.tag=$(VERSION) \
	  --set secureCookie=false --set 'managedNamespaces={databases}' --set mysqlOperator.namespace=percona-mysql \
	  --wait --timeout 5m
	# An uncommitted change keeps the same image tag, so restart the pods to pick up the new image.
	kubectl --context $(KIND_CONTEXT) -n kubedb-manager rollout restart deploy/kubedb-manager-api deploy/kubedb-manager-web
	kubectl --context $(KIND_CONTEXT) -n kubedb-manager rollout status deploy/kubedb-manager-api --timeout=180s
	kubectl --context $(KIND_CONTEXT) -n kubedb-manager rollout status deploy/kubedb-manager-web --timeout=180s

kind-down: ## Delete the kind cluster
	kind delete cluster --name kubedb
