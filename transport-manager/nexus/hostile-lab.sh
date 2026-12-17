#!/bin/bash
# NEXUS Package 6: hostile-network lab. Runs as root on the Linux lab droplet.
# Compares NEXUS (new multi-session gateway, QUIC-first ladder) against WireGuard
# under identical tc/netem impairment. LAB ONLY. Cleans up after itself.
set -u
D=/opt/nexus-lab; C=/root/nexus-lab/certs-test-only; W=/tmp/nxhl
PORT=5443; POOL=198.18.0.0/24; GW=198.18.0.1; CIP=198.18.0.2; TUN=nexus0
PUB=178.128.41.48
OUT=${1:-/tmp/nxhl/results.txt}
mkdir -p $W; : > $OUT
log() { echo "$*" | tee -a $OUT; }

NSN=nxh; NV1=vhn1; NV2=vhn2; NIP_H=10.201.0.1; NIP_C=10.201.0.2
NSW=wgh; WV1=vhw1; WV2=vhw2; WIP_H=10.201.1.1; WIP_C=10.201.1.2
GWPID=""; CPID=""

cleanup() {
  [ -z "$CPID" ] || kill "$CPID" 2>/dev/null
  [ -z "$GWPID" ] || kill "$GWPID" 2>/dev/null
  ip netns del $NSN 2>/dev/null; ip netns del $NSW 2>/dev/null
  ip link del $NV2 2>/dev/null; ip link del $WV2 2>/dev/null; ip link del wg-hl 2>/dev/null
  ip link del $TUN 2>/dev/null
  iptables -t nat -D POSTROUTING -s $POOL -o eth0 -j MASQUERADE 2>/dev/null
  iptables -t nat -D POSTROUTING -s 10.202.0.0/24 -o eth0 -j MASQUERADE 2>/dev/null
  iptables -t nat -D POSTROUTING -s 10.201.0.0/16 -o eth0 -j MASQUERADE 2>/dev/null
  ufw delete allow $PORT/udp >/dev/null 2>&1; ufw delete allow $PORT/tcp >/dev/null 2>&1
  ufw delete allow 51821/udp >/dev/null 2>&1
  ufw route delete allow in on $TUN out on eth0 >/dev/null 2>&1
  ufw route delete allow in on eth0 out on $TUN >/dev/null 2>&1
  ufw route delete allow in on wg-hl out on eth0 >/dev/null 2>&1
  ufw route delete allow in on eth0 out on wg-hl >/dev/null 2>&1
  rm -rf /etc/netns/$NSN /etc/netns/$NSW
}
trap cleanup EXIT

# ---------- gateway (new multi-session binary, UDP+TCP on $PORT) ----------
sysctl -qw net.ipv4.ip_forward=1
openssl req -new -newkey ed25519 -nodes -keyout $W/dev.key -subj "/CN=nexus-hostile-lab" -out $W/dev.csr 2>/dev/null
printf "extendedKeyUsage=clientAuth\nsubjectAltName=IP:$CIP\n" > $W/ext
openssl x509 -req -in $W/dev.csr -CA $C/TEST-nexus-lab-ca.crt -CAkey $C/TEST-nexus-lab-ca.key -CAcreateserial -days 2 -extfile $W/ext -out $W/dev.crt 2>/dev/null
ufw allow $PORT/udp >/dev/null; ufw allow $PORT/tcp >/dev/null; ufw allow 51821/udp >/dev/null
ufw route allow in on $TUN out on eth0 >/dev/null; ufw route allow in on eth0 out on $TUN >/dev/null
ufw route allow in on wg-hl out on eth0 >/dev/null; ufw route allow in on eth0 out on wg-hl >/dev/null
iptables -t nat -A POSTROUTING -s $POOL -o eth0 -j MASQUERADE
iptables -t nat -A POSTROUTING -s 10.202.0.0/24 -o eth0 -j MASQUERADE
iptables -t nat -A POSTROUTING -s 10.201.0.0/16 -o eth0 -j MASQUERADE
$D/nexus-gateway-linux -listen :$PORT -tcp-listen :$PORT -tun $TUN -pool $POOL \
  -cert $C/TEST-nexus-gateway.crt -key $C/TEST-nexus-gateway.key -device-ca $C/TEST-nexus-lab-ca.crt \
  -status-addr 127.0.0.1:9484 > $W/gw.log 2>&1 &
GWPID=$!
for i in $(seq 1 50); do ip link show $TUN >/dev/null 2>&1 && break; sleep 0.1; done
ip addr add $GW/24 dev $TUN; ip link set $TUN mtu 1280 up

# ---------- namespaces ----------
mkns() { # ns v1 v2 hostip clientip
  ip netns add $1; ip link add $2 type veth peer name $3
  ip link set $2 netns $1; ip -n $1 link set lo up
  ip -n $1 addr add $5/30 dev $2; ip -n $1 link set $2 up
  ip addr add $4/30 dev $3; ip link set $3 up
  ip -n $1 route add default via $4
  mkdir -p /etc/netns/$1; echo "nameserver 1.1.1.1" > /etc/netns/$1/resolv.conf
}
mkns $NSN $NV1 $NV2 $NIP_H $NIP_C
mkns $NSW $WV1 $WV2 $WIP_H $WIP_C

# WireGuard server + client (baseline)
wg genkey | tee $W/ws.key | wg pubkey > $W/ws.pub; wg genkey | tee $W/wc.key | wg pubkey > $W/wc.pub
ip link add wg-hl type wireguard; ip addr add 10.202.0.1/24 dev wg-hl
wg set wg-hl listen-port 51821 private-key $W/ws.key peer "$(cat $W/wc.pub)" allowed-ips 10.202.0.2/32
ip link set wg-hl mtu 1280 up
ip link add wg-cl type wireguard; ip link set wg-cl netns $NSW
ip -n $NSW addr add 10.202.0.2/32 dev wg-cl
ip netns exec $NSW wg set wg-cl private-key $W/wc.key peer "$(cat $W/ws.pub)" endpoint $PUB:51821 allowed-ips 0.0.0.0/0
ip -n $NSW link set wg-cl mtu 1280 up
ip -n $NSW route add $PUB/32 via $WIP_H dev $WV1
ip -n $NSW route replace default dev wg-cl

netem() { # args... ; applies to both directions of both namespaces
  for p in "$NV2:$NSN:$NV1" "$WV2:$NSW:$WV1"; do
    IFS=: read h n c <<< "$p"
    if [ "$*" = "clear" ]; then
      tc qdisc del dev $h root 2>/dev/null; ip netns exec $n tc qdisc del dev $c root 2>/dev/null
    else
      tc qdisc replace dev $h root netem "$@"; ip netns exec $n tc qdisc replace dev $c root netem "$@"
    fi
  done
}

nexus_up() { # $1 = ladder flag or empty ; sets CPID, returns 0 if connected
  : > $W/client.log
  ip netns exec $NSN $D/nexus-lab-client-linux -gateway $PUB:$PORT -tun nxc -cert $W/dev.crt -key $W/dev.key \
    -gateway-ca $C/TEST-nexus-gateway.crt -addresses $CIP/32 $1 > $W/client.log 2>&1 &
  CPID=$!
  for i in $(seq 1 150); do
    ip -n $NSN link show nxc >/dev/null 2>&1 && break
    kill -0 $CPID 2>/dev/null || break
    sleep 0.1
  done
  if ! ip -n $NSN link show nxc >/dev/null 2>&1; then return 1; fi
  ip -n $NSN link set nxc mtu 1280 up; ip -n $NSN addr add $CIP/32 dev nxc
  ip -n $NSN route add $PUB/32 via $NIP_H dev $NV1 2>/dev/null
  ip -n $NSN route replace default dev nxc
  return 0
}
nexus_down() { [ -z "$CPID" ] || kill "$CPID" 2>/dev/null; wait "$CPID" 2>/dev/null; CPID=""; ip -n $NSN link del nxc 2>/dev/null; sleep 1; }

measure() { # $1 ns, $2 label
  local ns=$1 label=$2
  local eg dl pg
  eg=$(ip netns exec $ns curl -s --max-time 20 https://api.otsi.cc/v1/egress | sed -n 's/.*"ip":"\([^"]*\)".*/\1/p')
  dl=$(ip netns exec $ns curl -s -o /dev/null -w "%{speed_download} %{time_total} %{http_code}" --max-time 45 "https://speed.cloudflare.com/__down?bytes=5000000")
  pg=$(ip netns exec $ns ping -c 20 -i 0.2 -W 2 -q 1.1.1.1 2>&1 | grep -E "packet loss|rtt" | tr '\n' ' ')
  log "RESULT | $label | egress=${eg:-NONE} | dl(Bps,sec,http)=${dl:-NONE} | ping: $pg"
}

scenario() { # label, netem args...
  local label=$1; shift
  if [ "$label" = "clean" ]; then netem clear; else netem "$@"; fi
  log "--- scenario: $label  (netem: $*)"
  if nexus_up "-ladder"; then
    log "NEXUS connect: $(grep -o 'CARRIER=.*' $W/client.log | tail -1)"
    measure $NSN "NEXUS/$label"
  else
    log "NEXUS connect FAILED: $(tail -1 $W/client.log)"
  fi
  nexus_down
  measure $NSW "WireGuard/$label"
}

log "=== NEXUS hostile-network lab  $(date -u +%FT%TZ)  host=$PUB  1 vCPU / 1 GB, kernel $(uname -r)"
log "NEXUS: nexus-gateway (multi-session) UDP+TCP :$PORT, MTU 1280; WireGuard MTU 1280 on same droplet"
scenario clean
scenario "loss2_delay50" loss 2% delay 50ms 20ms
scenario "loss5" loss 5%
scenario "loss10" loss 10%
scenario "delay300_jitter100" delay 300ms 100ms
scenario "rate2mbit_delay100" delay 100ms rate 2mbit

# --- UDP blocked: expect the ladder to fall back to HTTP/2 over TCP ---
netem clear
log "--- scenario: udp_blocked (iptables DROP udp/$PORT in client namespace)"
ip netns exec $NSN iptables -I OUTPUT -p udp --dport $PORT -j DROP
if nexus_up "-ladder"; then
  log "NEXUS connect: $(grep -o 'CARRIER=.*' $W/client.log | tail -1)"
  measure $NSN "NEXUS/udp_blocked"
else
  log "NEXUS connect FAILED: $(tail -2 $W/client.log | tr '\n' ' ')"
fi
nexus_down
log "--- control: HTTP/3-only client with UDP blocked (expected to fail)"
if nexus_up ""; then log "h3-only connected unexpectedly"; else log "h3-only FAILED as expected: $(tail -1 $W/client.log)"; fi
nexus_down
ip netns exec $NSN iptables -D OUTPUT -p udp --dport $PORT -j DROP

# --- outage recovery on an established h3 session ---
netem clear
for OUTAGE in 3 12; do
  log "--- scenario: outage_${OUTAGE}s (100% loss both directions after 4s, then restored)"
  if nexus_up ""; then
    ( sleep 4; netem loss 100%; sleep $OUTAGE; netem clear ) &
    NP=$(ip netns exec $NSN ping -c 40 -i 0.5 -W 1 -q 1.1.1.1 2>&1 | grep -E "packet loss|rtt" | tr '\n' ' ')
    wait
    ALIVE=no; kill -0 $CPID 2>/dev/null && ALIVE=yes
    AFTER=$(ip netns exec $NSN curl -s --max-time 15 https://api.otsi.cc/v1/egress | sed -n 's/.*"ip":"\([^"]*\)".*/\1/p')
    log "RESULT | NEXUS/outage_${OUTAGE}s | client_process_alive=$ALIVE | egress_after=${AFTER:-NONE} | ping(20s window incl. outage): $NP"
    log "client log tail: $(tail -2 $W/client.log | tr '\n' ' ')"
  else
    log "NEXUS connect FAILED"
  fi
  nexus_down
done
log "=== gateway log tail"; tail -5 $W/gw.log | tee -a $OUT
log "=== done"
