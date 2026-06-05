.PHONY: help test test-tags test-alert test-all fmt vet deps clean

# Optional parameters
SKIP_CLEANUP ?= false
TAGS ?=

help: ## Display this help
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
	@echo "\nOptional Parameters:"
	@echo "  SKIP_CLEANUP=true    Skip cleanup after tests (default: false)"
	@echo "  TAGS=<tags>          Run tests matching tag expression (e.g., @alert, @edge-case&&~@skip)"
	@echo "\nExamples:"
	@echo "  make test"
	@echo "  make test-tags TAGS=@alert"
	@echo "  make test-tags TAGS='@edge-case&&~@wip' SKIP_CLEANUP=true"
	@echo "  make test-feature FEATURE=features/file.feature"

##@ Dependencies

deps: ## Download dependencies
	go mod download
	go mod tidy

##@ Testing

test: ## Run all BDD tests
	SKIP_CLEANUP=$(SKIP_CLEANUP) go test -v --godog.format=pretty

test-tags: ## Run tests matching TAGS (usage: make test-tags TAGS=@alert)
	@if [ -z "$(TAGS)" ]; then \
		echo "Error: TAGS not specified"; \
		echo "Usage: make test-tags TAGS=@alert"; \
		echo "Examples:"; \
		echo "  make test-tags TAGS=@alert"; \
		echo "  make test-tags TAGS='@edge-case&&~@wip'"; \
		exit 1; \
	fi
	SKIP_CLEANUP=$(SKIP_CLEANUP) GODOG_TAGS="$(TAGS)" go test -v

test-all: ## Run all tests with verbose output and multiple formats
	SKIP_CLEANUP=$(SKIP_CLEANUP) go test -v --godog.format=pretty --godog.format=junit:junit-report.xml --godog.format=cucumber:cucumber.json

test-feature: ## Run a specific feature file (usage: make test-feature FEATURE=features/path/to/file.feature)
	SKIP_CLEANUP=$(SKIP_CLEANUP) go test -v --godog.format=pretty --godog.paths=$(FEATURE)

##@ Code Quality

fmt: ## Format Go code
	go fmt ./...

vet: ## Run go vet
	go vet ./...

lint: ## Run golangci-lint (requires golangci-lint installed)
	golangci-lint run

##@ Build

build: deps fmt vet ## Build test binary
	go build -o bin/log-collection-bdd

##@ Reports

report-junit: ## Generate JUnit XML report
	go test -v --godog.format=junit > junit-report.xml
	@echo "JUnit report generated: junit-report.xml"

report-cucumber: ## Generate Cucumber JSON report
	go test -v --godog.format=cucumber > cucumber.json
	@echo "Cucumber JSON report generated: cucumber.json"

report-html: report-cucumber ## Generate HTML report (requires cucumber-html-reporter npm package)
	@if command -v cucumber-html-reporter >/dev/null 2>&1; then \
		cucumber-html-reporter -i cucumber.json -o report.html; \
		echo "HTML report generated: report.html"; \
	else \
		echo "Error: cucumber-html-reporter not found. Install with: npm install -g cucumber-html-reporter"; \
		exit 1; \
	fi

##@ Container

container-build: ## Build container image
	podman build -t log-collection-bdd:latest .

container-push: ## Push container image (usage: make container-push REGISTRY=quay.io/org)
	podman tag log-collection-bdd:latest $(REGISTRY)/log-collection-bdd:latest
	podman push $(REGISTRY)/log-collection-bdd:latest

##@ Cluster Testing

test-on-cluster: ## Run tests on cluster (requires logged in to OpenShift)
	@echo "Checking cluster access..."
	@oc whoami > /dev/null 2>&1 || (echo "Error: Not logged into OpenShift cluster" && exit 1)
	@echo "Verifying cluster-logging-operator is deployed..."
	@oc get deployment cluster-logging-operator -n openshift-logging > /dev/null 2>&1 || (echo "Error: cluster-logging-operator not found" && exit 1)
	@echo "Running BDD tests..."
	SKIP_CLEANUP=$(SKIP_CLEANUP) go test -v --godog.format=pretty

##@ Cleanup

clean: ## Clean up generated files
	rm -f junit-report.xml cucumber.json report.html
	rm -rf bin/
	go clean -testcache

clean-all: clean ## Deep clean including dependencies
	go clean -modcache

clean-resources: ## Clean up test resources left on cluster (ClusterLogForwarders, Deployments, etc.)
	@echo "Cleaning up BDD test resources in all namespaces..."
	@echo "  Deleting cluster-scoped resources..."
	@kubectl delete clusterlogforwarders --all-namespaces -l managed=bdd-tests --ignore-not-found=true 2>/dev/null || true
	@kubectl delete clusterrolebinding -l managed=bdd-tests --ignore-not-found=true 2>/dev/null || true
	@echo "  Cleaning up resources in openshift-logging namespace..."
	@kubectl delete deployment,service,configmap,secret,serviceaccount,pod -n openshift-logging -l managed=bdd-tests --ignore-not-found=true 2>/dev/null || true
	@echo "  Deleting BDD test namespaces (excluding openshift-logging)..."
	@kubectl delete namespace -l managed=bdd-tests --ignore-not-found=true 2>/dev/null || true
	@echo "Cleanup complete"

##@ Development

watch: ## Watch for changes and run tests (requires entr)
	@if command -v entr >/dev/null 2>&1; then \
		find . -name "*.go" -o -name "*.feature" | entr -c make test; \
	else \
		echo "Error: entr not found. Install with your package manager."; \
		exit 1; \
	fi

list-features: ## List all feature files
	@find features -name "*.feature" -type f

list-tags: ## List all tags used in feature files
	@grep -h "^@" features/**/*.feature | sort -u

list-pending: ## List pending step implementations
	@grep -r "godog.ErrPending" internal/steps/ | cut -d: -f1-2 | sort -u
