# Thin wrappers over the crossplane CLI (v2.5.0), go and the docs site.
# The Crossplane Helm chart version, WITHOUT a leading "v": `project run` caches the chart as crossplane-<chart version>.tgz but loads
# crossplane-<the value given>.tgz, so "v2.5.0" pulls the chart and then fails to find it.
CROSSPLANE_CHART_VERSION ?= 2.5.0
DOCS_DIR           ?= docs
EXTRA_RESOURCES    ?= --extra-resources=deploy/roles.yaml,deploy/crossplane.yaml,deploy/opentofu.yaml
# `project run` reuses the local registry container, which keeps serving the index it read first: a rerun's new package is never found.
# Stopping it first makes the CLI start it fresh.
REGISTRY_CONTAINER ?= crossplane-perauth-registry
# Kyverno — optional, only for XPolicy's kyverno engine. Reports are off: PerAuth reads nothing from them.
KYVERNO_CHART_VERSION ?= 3.9.2
# The Dex stack — only for the XDex* kinds: OpenBao (dev mode), External Secrets Operator, Reloader and the W'xOps dexidp chart.
OPENBAO_CHART_VERSION ?= 0.30.6
ESO_CHART_VERSION     ?= 1.2.1
RELOADER_CHART_VERSION ?= 2.2.7
DEXIDP_CHART_VERSION  ?= 0.1.1
# Dex's issuer. Unset, make dex keeps the issuer Dex already runs with, else the in-cluster Service (the e2e tests); the walkthrough sets
# http://dex.<its domain>.
DEX_ISSUER            ?=
DEX_DEFAULT_ISSUER    := http://dex.wxops-platform.svc:5556
# Production mode: cert-manager and a private CA (make tls), Pinniped's Supervisor and Concierge with the impersonation proxy (make pinniped).
CERT_MANAGER_CHART_VERSION ?= v1.19.2
PINNIPED_CHART_VERSION     ?= 0.2.0
# The walkthrough only: a LoadBalancer for kind (cloud-provider-kind, run in Docker beside the cluster) and Traefik on it.
CLOUD_PROVIDER_KIND_IMAGE ?= registry.k8s.io/cloud-provider-kind/cloud-controller-manager:v0.12.0
TRAEFIK_CHART_VERSION     ?= 43.0.0

# The Go checks, the same in CI and in the pre-commit hooks: go run fetches and caches them.
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOVULNCHECK   ?= go run golang.org/x/vuln/cmd/govulncheck@v1.10.0

FUNCTIONS   := $(wildcard functions/*/go.mod)
DEFINITIONS := $(wildcard apis/*/definition.yaml)
MODULES     := $(FUNCTIONS) $(wildcard tests/go.mod)
# A release: VERSION=vX.Y.Z[-pre] names the git tag, the Configuration package's tag and the changelog section alike.
VERSION     ?=
SEMVER      := ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$$

.PHONY: help build run stop kyverno dex lb traefik domain tls pinniped production test lint vuln coverage package-refs changelog release-notes release reference reference-check e2e crd-check docs-deps docs-build docs-serve

help: ## list the targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-11s %s\n", $$1, $$2}'

build: ## build the functions and the Configuration package into _output/, regenerating schemas/
	crossplane project build

run: ## build and run on a local kind control plane with Crossplane $(CROSSPLANE_CHART_VERSION)
	-@docker stop $(REGISTRY_CONTAINER) >/dev/null 2>&1
	crossplane project run --crossplane-version=$(CROSSPLANE_CHART_VERSION) $(EXTRA_RESOURCES)

stop: ## tear the local control plane down
	crossplane project stop

kyverno: ## install Kyverno $(KYVERNO_CHART_VERSION) on the current cluster (optional: XPolicy's kyverno engine)
	helm repo add kyverno https://kyverno.github.io/kyverno/ >/dev/null 2>&1 || true
	helm repo update kyverno
	helm upgrade --install kyverno kyverno/kyverno --namespace kyverno --create-namespace --version $(KYVERNO_CHART_VERSION) \
		--reuse-values --set reportsController.enabled=false --wait

dex: ## install the Dex stack on the current cluster: OpenBao (dev mode), ESO, Reloader, Dex (optional: the XDex* kinds)
	helm repo add openbao https://openbao.github.io/openbao-helm >/dev/null 2>&1 || true
	helm repo add external-secrets https://charts.external-secrets.io >/dev/null 2>&1 || true
	helm repo add stakater https://stakater.github.io/stakater-charts >/dev/null 2>&1 || true
	helm repo add wxops https://charts.wxops.cloud >/dev/null 2>&1 || true
	helm repo update openbao external-secrets stakater wxops
	helm upgrade --install openbao openbao/openbao --namespace openbao --create-namespace --version $(OPENBAO_CHART_VERSION) \
		--set server.dev.enabled=true --set server.dev.devRootToken=root --set injector.enabled=false --wait
	helm upgrade --install external-secrets external-secrets/external-secrets --namespace external-secrets --create-namespace \
		--version $(ESO_CHART_VERSION) --set installCRDs=true --wait
	helm upgrade --install reloader stakater/reloader --namespace kube-extensions --create-namespace --version $(RELOADER_CHART_VERSION) \
		--set fullnameOverride=reloader --wait
	kubectl wait -n openbao --for=condition=Ready pod/openbao-0 --timeout=3m
	deploy/dex/openbao.sh
	kubectl apply -f deploy/dex/secretstore.yaml
	@issuer="$(DEX_ISSUER)"; \
	if [ -z "$$issuer" ]; then \
		issuer=$$(helm get values dex -n wxops-platform -o json 2>/dev/null | jq -r '.dynamicConfig.base.issuer // empty'); \
		[ -n "$$issuer" ] && echo "Keeping Dex's issuer $$issuer — set DEX_ISSUER to change it"; \
	fi; \
	issuer=$${issuer:-$(DEX_DEFAULT_ISSUER)}; \
	echo "helm upgrade --install dex wxops/dexidp (issuer $$issuer)"; \
	helm upgrade --install dex wxops/dexidp --namespace wxops-platform --create-namespace --version $(DEXIDP_CHART_VERSION) \
		-f deploy/dex/values.yaml --set dynamicConfig.base.issuer=$$issuer --wait

lb: ## start cloud-provider-kind beside the kind cluster, so a LoadBalancer Service gets an IP (the walkthrough)
	@docker inspect cloud-provider-kind >/dev/null 2>&1 && docker start cloud-provider-kind >/dev/null || \
		docker run -d --name cloud-provider-kind --restart unless-stopped --network kind \
			-v /var/run/docker.sock:/var/run/docker.sock $(CLOUD_PROVIDER_KIND_IMAGE) >/dev/null
	@echo "cloud-provider-kind is running ($(CLOUD_PROVIDER_KIND_IMAGE))"

traefik: ## install Traefik $(TRAEFIK_CHART_VERSION) on a LoadBalancer IP and print the walkthrough's domain (needs make lb)
	helm repo add traefik https://traefik.github.io/charts >/dev/null 2>&1 || true
	helm repo update traefik
	helm upgrade --install traefik traefik/traefik --namespace traefik --create-namespace --version $(TRAEFIK_CHART_VERSION) --wait
	@$(MAKE) -s domain

tls: ## install cert-manager $(CERT_MANAGER_CHART_VERSION) and the private CA (ClusterIssuer wxops-idp-ca-issuer) for production mode
	helm repo add jetstack https://charts.jetstack.io >/dev/null 2>&1 || true
	helm repo update jetstack
	helm upgrade --install cert-manager jetstack/cert-manager --namespace cert-manager --create-namespace \
		--version $(CERT_MANAGER_CHART_VERSION) --set crds.enabled=true --wait
	kubectl apply -f deploy/tls/ca.yaml
	kubectl wait -n cert-manager --for=condition=Ready certificate/wxops-idp-ca --timeout=2m

pinniped: ## install Pinniped (wxops/pinniped $(PINNIPED_CHART_VERSION)): Supervisor, Concierge, impersonation proxy, Dex upstream (needs make tls, traefik)
	helm repo add wxops https://charts.wxops.cloud >/dev/null 2>&1 || true
	helm repo update wxops
	@DOMAIN=$${DOMAIN:-$$($(MAKE) -s domain)}; \
	DEX_CA=$$(kubectl get secret -n cert-manager wxops-idp-ca-secret -o jsonpath='{.data.ca\.crt}'); \
	echo "helm upgrade --install pinniped wxops/pinniped (domain $$DOMAIN)"; \
	DOMAIN=$$DOMAIN DEX_CA=$$DEX_CA envsubst '$${DOMAIN} $${DEX_CA}' < deploy/pinniped/values.yaml | \
		helm upgrade --install pinniped wxops/pinniped --namespace wxops-platform --create-namespace --version $(PINNIPED_CHART_VERSION) \
			-f - --wait

production: ## production mode in one go (the guide's steps 0–2): CA, Dex on HTTPS, the Supervisor's Dex client, Pinniped (needs make lb traefik)
	$(MAKE) tls
	@DOMAIN=$${DOMAIN:-$$($(MAKE) -s domain)}; set -e; \
	$(MAKE) dex DEX_ISSUER=https://dex.$$DOMAIN; \
	for f in 01-dex-tls.yaml 02-dex.yaml; do DOMAIN=$$DOMAIN envsubst '$${DOMAIN}' < examples/production/$$f | kubectl apply -f -; done; \
	DOMAIN=$$DOMAIN $(MAKE) pinniped
	kubectl wait --for=jsonpath='{.status.ready}'=true xdexclient/pinniped-supervisor --timeout=5m
	kubectl wait -n pinniped-supervisor --for=jsonpath='{.status.phase}'=Ready oidcidentityprovider/dex --timeout=5m
	kubectl wait --for=jsonpath='{.status.phase}'=Ready jwtauthenticator/dex-jwt-authenticator --timeout=5m

domain: ## print the walkthrough's nip.io domain, from Traefik's LoadBalancer IP
	@until ip=$$(kubectl get svc -n traefik traefik -o jsonpath='{.status.loadBalancer.ingress[0].ip}') && [ -n "$$ip" ]; do sleep 3; done; \
		echo "wxops.$$(echo $$ip | tr . -).nip.io"

# -count=1: Go would reuse a cached result after a change to deploy/ or apis/, which the tests read from outside their module.
test: ## unit tests of every function
	@for m in $(FUNCTIONS); do (cd $$(dirname $$m) && go test -count=1 ./...) || exit 1; done

lint: ## golangci-lint on every Go module (.golangci.yml)
	@fail=0; for m in $(MODULES); do echo "$$(dirname $$m)"; (cd $$(dirname $$m) && $(GOLANGCI_LINT) run ./...) || fail=1; done; exit $$fail

vuln: ## govulncheck on every Go module: known vulnerabilities in the code paths actually called
	@fail=0; for m in $(MODULES); do echo "$$(dirname $$m)"; (cd $$(dirname $$m) && $(GOVULNCHECK) -tags e2e ./...) || fail=1; done; exit $$fail

coverage: ## unit tests with coverage, per function and in total; writes _output/coverage/ and a shields.io badge (coverage.json)
	@mkdir -p _output/coverage
	@for m in $(FUNCTIONS); do d=$$(dirname $$m); \
		(cd $$d && go test -count=1 -coverprofile=$(CURDIR)/_output/coverage/$$(basename $$d).out ./... >/dev/null) || exit 1; done
	@awk 'FNR == 1 { next } { n = FILENAME; sub(/.*\//, "", n); sub(/\.out$$/, "", n); s[n] += $$2; t += $$2; if ($$3 > 0) { c[n] += $$2; d += $$2 } } \
		END { for (n in s) printf "%-12s %5.1f%%\n", n, 100 * c[n] / s[n]; pct = 100 * d / t; printf "%-12s %5.1f%%\n", "total", pct; \
		color = pct >= 80 ? "brightgreen" : pct >= 60 ? "yellow" : "red"; \
		printf "{\"schemaVersion\":1,\"label\":\"coverage\",\"message\":\"%.0f%%\",\"color\":\"%s\"}\n", pct, color > "_output/coverage/coverage.json" }' \
		_output/coverage/*.out | sort

package-refs: ## each function image of the built package, by the digest the Configuration pins (the release signs them)
	@layer=""; for l in $$(tar -xOf _output/perauth.xpkg manifest.json | jq -r '.[] | select(any(.RepoTags[]; endswith(":configuration"))) | .Layers[]'); do \
		tar -xOf _output/perauth.xpkg $$l | tar -tz 2>/dev/null | grep -qx package.yaml && layer=$$l; done; \
	tar -xOf _output/perauth.xpkg $$layer | tar -xzO package.yaml | \
		awk '/kind: Function/ { f = 1; next } f && /package:/ { p = $$2 } f && /version:/ { print p "@" $$2; f = 0 }'

changelog: ## CHANGELOG.md from the git history (git-cliff, cliff.toml); with VERSION=vX.Y.Z, unreleased commits go under that version
	git-cliff $(if $(VERSION),--tag $(VERSION)) -o CHANGELOG.md

release-notes: ## preview release VERSION=vX.Y.Z as its GitHub release will show it: release-notes/VERSION.md, then the changelog
	@echo "$(VERSION)" | grep -Eq '$(SEMVER)' || { echo "VERSION must look like v1.2.3 or v1.2.3-rc.1, not '$(VERSION)'"; exit 1; }
	@notes=$$(git-cliff --unreleased --tag $(VERSION) --strip all 2>/dev/null); \
	echo "$$notes" | grep -q '^### ' || { echo "no Conventional Commit since the last release: $(VERSION) would have empty notes"; exit 1; }; \
	if echo "$$notes" | grep -q '^### Breaking changes' && [ ! -f release-notes/$(VERSION).md ]; then \
		echo "breaking changes since the last release: write release-notes/$(VERSION).md first (copy release-notes/TEMPLATE.md)"; exit 1; fi; \
	if [ -f release-notes/$(VERSION).md ]; then cat release-notes/$(VERSION).md; fi; \
	echo "$$notes"

# Paths make release may find changed and commits with the release; anything else must be committed first.
RELEASE_PATHS := CHANGELOG.md docs release-notes development-docs

release: ## prepare release VERSION=vX.Y.Z on main: unit tests, CHANGELOG.md, a chore(release) commit (with RELEASE_PATHS) and the tag. Pushing is yours
	@echo "$(VERSION)" | grep -Eq '$(SEMVER)' || { echo "VERSION must look like v1.2.3 or v1.2.3-rc.1, not '$(VERSION)'"; exit 1; }
	@[ "$$(git rev-parse --abbrev-ref HEAD)" = main ] || { echo "release from main, not $$(git rev-parse --abbrev-ref HEAD)"; exit 1; }
	@out=$$(git status --porcelain -- . $(foreach p,$(RELEASE_PATHS),':(exclude)$(p)')); [ -z "$$out" ] || \
		{ echo "changes outside $(RELEASE_PATHS): commit or stash them first"; echo "$$out"; exit 1; }
	@! git rev-parse -q --verify "refs/tags/$(VERSION)" >/dev/null || { echo "tag $(VERSION) exists already"; exit 1; }
	@! git ls-remote --exit-code --tags origin "refs/tags/$(VERSION)" >/dev/null 2>&1 || { echo "tag $(VERSION) exists on origin"; exit 1; }
	@$(MAKE) -s release-notes >/dev/null
	$(MAKE) test
	git-cliff --tag $(VERSION) -o CHANGELOG.md
	git add -A -- $(RELEASE_PATHS)
	git commit -m "chore(release): $(VERSION)"
	git tag -a $(VERSION) -m "PerAuth $(VERSION)"
	@echo; echo "Ready. Check the commit and the tag, then: git push origin main $(VERSION)"
	@echo "The Release workflow tests the tag, pushes ghcr.io/wxops-idp/perauth:$(VERSION), signs it and publishes the notes."

crd-check: ## validate each API's CRD (CEL cost included) against the current cluster, installing nothing
	@for d in $(DEFINITIONS); do \
		out=$$(crossplane xrd convert $$d | sed '/^  ownerReferences:/,/^    uid:/d' | kubectl apply --dry-run=server -f - 2>&1) \
			|| { echo "$$d: $$out"; exit 1; }; \
		echo "$$d: valid"; done

e2e: ## end-to-end tests against the running local control plane
	@if [ -f tests/go.mod ]; then cd tests && go test -count=1 -tags e2e -timeout 40m ./...; else echo "no end-to-end tests yet"; fi

reference: ## fill the reference pages' example, field and status tables from apis/*/definition.yaml and examples/
	python3 docs/scripts/reference.py

reference-check: ## fail on an XRD field without a description, or a reference page out of date (the pre-commit hook and CI)
	python3 docs/scripts/reference.py --check

docs-deps: ## install the docs site's gems (once)
	cd $(DOCS_DIR) && bundle install

docs-build: ## build the docs site, as the Pages workflow does
	cd $(DOCS_DIR) && bundle exec jekyll build

docs-serve: ## serve the docs with live reload at http://127.0.0.1:4000/PerAuth/
	cd $(DOCS_DIR) && bundle exec jekyll serve --livereload
