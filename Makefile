IMG ?= ovs-operator:dev
OVS_IMG ?= ovs-operator-ovs:dev
KIND_CLUSTER ?= ovs-operator
KUBECTL ?= kubectl --context kind-$(KIND_CLUSTER)

.PHONY: build test lint images kind-up kind-load deploy undeploy kind-down

build:
	go build -o bin/ovs-operator .

test:
	go test ./...

lint:
	golangci-lint run ./...

images:
	docker build -t $(IMG) .
	docker build -t $(OVS_IMG) images/ovs

kind-up:
	kind create cluster --name $(KIND_CLUSTER) --config hack/kind.yaml

kind-load:
	kind load docker-image --name $(KIND_CLUSTER) $(IMG) $(OVS_IMG)

deploy:
	$(KUBECTL) apply -k config

undeploy:
	$(KUBECTL) delete -k config --ignore-not-found

kind-down:
	kind delete cluster --name $(KIND_CLUSTER)

.PHONY: e2e
e2e:
	KIND_CLUSTER=$(KIND_CLUSTER) test/e2e/mesh.sh
	KIND_CLUSTER=$(KIND_CLUSTER) OVS_IMG=$(OVS_IMG) test/e2e/secondary.sh

.PHONY: update-addons
update-addons:
	hack/update-addons.sh
