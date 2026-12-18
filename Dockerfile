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

FROM golang:1.26 AS build
WORKDIR /src
# CNI plugins for nodes that lack them, used in primary mode.
RUN CGO_ENABLED=0 GOBIN=/cni-plugins go install -trimpath -ldflags="-s -w" \
    github.com/containernetworking/plugins/plugins/ipam/host-local@v1.10.0 \
    github.com/containernetworking/plugins/plugins/main/loopback@v1.10.0
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ovs-operator .

FROM gcr.io/distroless/static:nonroot
COPY --from=build /ovs-operator /ovs-operator
COPY --from=build /cni-plugins /cni-plugins
ENTRYPOINT ["/ovs-operator"]
