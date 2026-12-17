FROM ubuntu:24.04

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates \
        iproute2 \
        iputils-ping \
        kmod \
        openvswitch-common \
        openvswitch-switch \
        procps \
    && rm -rf /var/lib/apt/lists/*

COPY --chmod=0755 check-host-ovs start-ovs wait-for-agent /usr/local/bin/

CMD ["/usr/local/bin/start-ovs"]
