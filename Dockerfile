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
