# ovs-operator

Runs Open vSwitch on your Kubernetes nodes and gives pods a flat network across them.

Use it as your cluster's only CNI, or next to the one you already have as a secondary network.

## Install

```sh
helm install ovs-operator charts/ovs-operator -n ovs-operator-system --create-namespace
kubectl label node <node> ovs-operator.dev/enabled=true
```

To use it as the only CNI, add `--set mode=primary --set primary.clusterCIDR=10.244.0.0/16`.

See the [chart README](charts/ovs-operator/README.md) for all options.

## Uninstall

```sh
hack/uninstall.sh
helm uninstall ovs-operator -n ovs-operator-system
```

## License

Apache 2.0, see [LICENSE](LICENSE).
