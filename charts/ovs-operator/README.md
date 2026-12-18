# ovs-operator

Deploys Open vSwitch to the nodes of a Kubernetes cluster and connects them with Geneve or VXLAN tunnels.

## Install

Next to an existing CNI (secondary mode):

```sh
helm install ovs-operator charts/ovs-operator -n ovs-operator-system --create-namespace
kubectl label node <node> ovs-operator.dev/enabled=true
kubectl label namespace <namespace> ovs-operator.dev/enabled=true
```

Pods join with the annotation `k8s.v1.cni.cncf.io/networks: ovs-net`.

As the only CNI (primary mode):

```sh
helm install ovs-operator charts/ovs-operator -n ovs-operator-system --create-namespace \
  --set mode=primary --set primary.clusterCIDR=10.244.0.0/16
kubectl label node --all ovs-operator.dev/enabled=true
```

The operator runs privileged pods. If your cluster enforces Pod Security Standards, allow them first:

```sh
kubectl create namespace ovs-operator-system
kubectl label namespace ovs-operator-system pod-security.kubernetes.io/enforce=privileged
```

## Values

| Value | Default | Description |
|---|---|---|
| `mode` | `secondary` | `secondary` or `primary` |
| `primary.clusterCIDR` | `""` | IPv4 pod network, required in primary mode |
| `secondary.range` | `192.168.100.0/24` | IP range of the secondary network |
| `network.bridge` | `br-ovs` | OVS bridge |
| `network.mtu` | `1450` | node MTU minus 50 |
| `network.tunnel.type` | `geneve` | `geneve` or `vxlan` |
| `network.tunnel.port` | `0` | `0` means 6081 for Geneve and 4789 for VXLAN |
| `network.tunnel.key` | `100` | tunnel key (VNI) |
| `addons.ovsCNI.install` | `true` | `false` if the cluster already has ovs-cni |
| `addons.multus.install` | `true` | same for Multus, secondary mode only |
| `addons.whereabouts.install` | `true` | same for whereabouts, secondary mode only |
| `images.operator`, `images.ovs` | see `values.yaml` | `repository` and `tag`, which defaults to the chart's appVersion |
| `imagePullSecrets` | `[]` | used by the controller manager and the ovs pods |
| `controllerManager.*` | see `values.yaml` | resources, scheduling, health port and extra flags |

Do not change `mode` or `network.bridge` on a running cluster. Uninstall first.

## Uninstall

Clean the nodes first, otherwise the bridge and the Multus config stay behind and new pods can fail to start. In primary mode the cluster has no pod network afterwards.

```sh
hack/uninstall.sh
helm -n ovs-operator-system uninstall ovs-operator
```

Unlabeling a single node also removes its bridge, so drain the node first. Pods that were already running there, or that survived an uninstall in primary mode, have to be restarted to get a network again.

Set `NAMESPACE` for the script if you installed into another namespace.

## License

Apache 2.0, see [LICENSE](../../LICENSE).
