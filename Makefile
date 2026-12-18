# Copyright 2026 Patryk Rostkowski.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

IMG ?= ovs-operator:dev
OVS_IMG ?= ovs-operator-ovs:dev
# primary or secondary
MODE ?= secondary
KIND_CLUSTER ?= $(if $(filter primary,$(MODE)),ovs-operator-primary,ovs-operator)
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
	kind create cluster --name $(KIND_CLUSTER) --config hack/kind-$(MODE).yaml

kind-load:
	kind load docker-image --name $(KIND_CLUSTER) $(IMG) $(OVS_IMG)

deploy:
	$(KUBECTL) apply -k config/$(MODE)

undeploy:
	KUBECTL="$(KUBECTL)" hack/uninstall.sh config/$(MODE)

kind-down:
	kind delete cluster --name $(KIND_CLUSTER)

.PHONY: e2e
e2e:
	KIND_CLUSTER=$(KIND_CLUSTER) test/e2e/mesh.sh
	KIND_CLUSTER=$(KIND_CLUSTER) OVS_IMG=$(OVS_IMG) test/e2e/$(MODE).sh

.PHONY: update-addons
update-addons:
	hack/update-addons.sh

# Restarts and reboots nodes of the primary mode cluster.
.PHONY: e2e-hardening
e2e-hardening:
	KIND_CLUSTER=ovs-operator-primary OVS_IMG=$(OVS_IMG) test/e2e/hardening.sh

CHART ?= charts/ovs-operator
HELM ?= helm --kube-context kind-$(KIND_CLUSTER) -n ovs-operator-system

.PHONY: helm-lint helm-deploy helm-undeploy
helm-lint:
	helm lint --strict $(CHART)
	helm lint --strict $(CHART) --set mode=primary,primary.clusterCIDR=10.244.0.0/16

helm-deploy:
	$(HELM) upgrade --install ovs-operator $(CHART) --create-namespace -f hack/values-$(MODE).yaml --wait

helm-undeploy:
	KUBECTL="$(KUBECTL)" hack/uninstall.sh
	$(HELM) uninstall ovs-operator
